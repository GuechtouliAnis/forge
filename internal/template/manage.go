// internal/template/manage.go

package template

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/GuechtouliAnis/forge/internal/global"
)

// New saves a template the user does not have yet, from an existing file or,
// when from is empty, written in the editor. editor overrides the usual one.
func New(r Ref, from, editor string) error {
	if r.IsBuiltin() {
		return fmt.Errorf("%s is built into forge, use `forge template edit` to make your own version", r)
	}
	if HasUserCopy(r) {
		return fmt.Errorf("%s already exists, use `forge template edit`", r)
	}
	if from != "" {
		return saveFrom(r, from)
	}
	content, err := editText(r.Name, nil, editor)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(content)) == 0 {
		fmt.Println("[template]: the file was empty, nothing saved")
		return nil
	}
	if err := saveEdited(r, content, 0o644); err != nil {
		return err
	}
	fmt.Printf("[template]: saved %s\n", r)
	return nil
}

// Edit changes a template. Editing a built-in one saves the user's own copy.
// editor overrides the usual one.
func Edit(r Ref, from, editor string) error {
	old, mode, err := load(r)
	if err != nil {
		return err
	}
	if from != "" {
		return saveFrom(r, from)
	}
	content, err := editText(r.Name, old, editor)
	if err != nil {
		return err
	}
	if bytes.Equal(content, old) {
		fmt.Printf("[template]: no changes to %s\n", r)
		return nil
	}
	first := r.IsBuiltin() && !HasUserCopy(r)
	if err := saveEdited(r, content, mode); err != nil {
		return err
	}
	if first {
		fmt.Printf("[template]: saved your own %s, `forge template reset` brings back the original\n", r)
	} else {
		fmt.Printf("[template]: saved %s\n", r)
	}
	return nil
}

// saveEdited saves text typed in the editor. If that fails, the text is kept
// in a temporary file so the work is not lost.
func saveEdited(r Ref, content []byte, mode fs.FileMode) error {
	err := save(r, content, mode)
	if err == nil {
		return nil
	}
	f, tmpErr := os.CreateTemp("", "forge-unsaved-*")
	if tmpErr != nil {
		return err
	}
	if _, tmpErr = f.Write(content); errors.Join(tmpErr, f.Close()) != nil {
		return err
	}
	return fmt.Errorf("%w (your text is kept in %s)", err, f.Name())
}

// saveFrom stores an existing file as a template, exactly as it is.
func saveFrom(r Ref, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", path)
	}
	if info.Size() > maxSize {
		return fmt.Errorf("%s is larger than 1 MB, too large for a template", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info.Mode()&0o111 != 0 {
		mode = 0o755
	}
	if err := save(r, content, mode); err != nil {
		return err
	}
	fmt.Printf("[template]: saved %s from %s\n", r, path)
	return nil
}

// Reset deletes the user's copy of a built-in template, which brings back
// forge's original.
func Reset(r Ref, yes bool) error {
	if !r.IsBuiltin() {
		if HasUserCopy(r) {
			return fmt.Errorf("%s is your own template and has no original, use `forge template rm` to delete it", r)
		}
		return notFound(r)
	}
	if !HasUserCopy(r) {
		fmt.Printf("[template]: %s is already forge's original\n", r)
		return nil
	}
	if !yes && !confirm(fmt.Sprintf("Discard your version of %s?", r)) {
		fmt.Printf("Kept %s\n", r)
		return nil
	}
	if err := remove(r); err != nil {
		return err
	}
	fmt.Printf("[template]: %s is back to forge's original\n", r)
	return nil
}

// Remove deletes one of the user's own templates.
func Remove(r Ref, yes bool) error {
	if r.IsBuiltin() {
		return fmt.Errorf("%s is built into forge and cannot be deleted, use `forge template reset` to undo your changes", r)
	}
	if !HasUserCopy(r) {
		return notFound(r)
	}
	if !yes && !confirm(fmt.Sprintf("Delete %s?", r)) {
		fmt.Printf("Kept %s\n", r)
		return nil
	}
	if err := remove(r); err != nil {
		return err
	}
	fmt.Printf("[template]: deleted %s\n", r)
	return nil
}

// editText opens content in the user's editor and returns the result. It works
// on a temporary file with the real name, so the editor highlights it properly
// and an aborted edit changes nothing.
func editText(name string, content []byte, editor string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "forge-template-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return nil, err
	}
	if err := OpenEditor(path, editor); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// OpenEditor opens a file in the user's editor and waits for it to close.
// override names the editor to use instead, "" for the usual one.
func OpenEditor(path, override string) error {
	configured := ""
	if cfg, err := global.Load(); err == nil { // a broken config must stay editable
		configured = cfg.User.Editor
	}
	args, err := chooseEditor(override, configured)
	if err != nil {
		return err
	}
	if slices.Contains(codeEditors, editorName(args[0])) {
		fmt.Printf("Opening %s in %s, close the file when you are done\n", filepath.Base(path), editorName(args[0]))
	}
	cmd := exec.Command(args[0], append(args[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editor %q failed: %w (try another one with --editor nano)", strings.Join(args, " "), err)
	}
	return nil
}

// chooseEditor applies --editor, which must exist. A configured editor that is
// not installed is skipped with a warning, so a typo in the personal config
// never prevents opening that same config to fix it.
func chooseEditor(override, configured string) ([]string, error) {
	if args := splitCommand(override); len(args) > 0 {
		if _, err := lookPath(args[0]); err != nil {
			return nil, fmt.Errorf("editor %q not found", args[0])
		}
		return addWait(args), nil
	}
	if args := splitCommand(configured); len(args) > 0 {
		if _, err := lookPath(args[0]); err != nil {
			fmt.Fprintf(os.Stderr, "[warn] editor %q from your personal config was not found, using another one\n", args[0])
			configured = ""
		}
	}
	return editorCommand(configured)
}

// codeEditors are graphical editors, in the order they are looked for. They
// return at once unless told to wait, and the edit would be lost.
var codeEditors = []string{"codium", "vscodium", "code", "code-insiders", "cursor", "windsurf", "zed", "zeditor", "subl"}

// lookPath is replaced in tests.
var lookPath = exec.LookPath

// editorCommand picks the editor: the personal config, $VISUAL, $EDITOR, an
// installed code editor, then a basic one. nano in $EDITOR does not count as a
// choice, since several systems set it for everyone.
func editorCommand(configured string) ([]string, error) {
	for _, s := range []string{configured, os.Getenv("VISUAL")} {
		if args := splitCommand(s); len(args) > 0 {
			return addWait(args), nil
		}
	}
	fromEnv := splitCommand(os.Getenv("EDITOR"))
	if len(fromEnv) > 0 && editorName(fromEnv[0]) != "nano" {
		return addWait(fromEnv), nil
	}
	if hasDesktop() {
		for _, c := range codeEditors {
			if _, err := lookPath(c); err == nil {
				return addWait([]string{c}), nil
			}
		}
	}
	if len(fromEnv) > 0 {
		return fromEnv, nil
	}

	candidates := []string{"nano", "vim", "vi"}
	if runtime.GOOS == "windows" {
		candidates = []string{"notepad"}
	}
	for _, c := range candidates {
		if _, err := lookPath(c); err == nil {
			return []string{c}, nil
		}
	}
	return nil, errors.New("no editor found: set user.editor in your personal config, or $EDITOR")
}

// hasDesktop reports whether a graphical editor could open a window here,
// which it cannot on a server or over SSH.
func hasDesktop() bool {
	if os.Getenv("SSH_CONNECTION") != "" {
		return false
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return true
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

// editorName reduces a command such as C:\VS\Code.exe to "code".
func editorName(command string) string {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(command, `\`, "/")))
	return strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".cmd")
}

// addWait makes code editors block until the file is closed.
func addWait(args []string) []string {
	if slices.Contains(codeEditors, editorName(args[0])) && !slices.Contains(args, "--wait") && !slices.Contains(args, "-w") {
		return append(args, "--wait")
	}
	return args
}

// splitCommand splits a command line on spaces, keeping quoted parts together.
func splitCommand(s string) []string {
	var args []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, c := range s {
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(c)
		case c == '"' || c == '\'':
			quote, started = c, true
		case c == ' ' || c == '\t':
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(c)
			started = true
		}
	}
	if started {
		args = append(args, cur.String())
	}
	return args
}
