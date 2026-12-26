// internal/repo/templates/embed.go

// Package templates holds the scaffold files built into the binary.
package templates

import "embed"

// FS contains every built-in template, addressed as "readme/template.readme".
//
//go:embed changelog gitignore licenses readme
var FS embed.FS
