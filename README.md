<p align="center"><img src="assets/forge-icon.svg" width="160" alt="Forge logo"></p>

<h1 align="center">Forge</h1>

Forge is a developer CLI that scaffolds repositories and manages environment files — so you spend less time on setup and more time building.

> Forge is developed on Linux and also works on Windows. macOS builds but has not been tested yet.<br/>

## Commands

### `forge config`
Groups all `.forge.toml` management subcommands.
```bash
forge config   # prints help and available subcommands
```

#### `forge config new`
Generates a `.forge.toml` configuration scaffold in the current or specified directory. Prompts before overwriting an existing file.
```bash
forge config new              # generate .forge.toml in current directory
forge config new path/to/dir  # generate .forge.toml in specified directory
```

#### `forge config validate`
Checks `.forge.toml` for syntax errors, unknown keys (with "did you mean" suggestions), wrong types, invalid values, out-of-range numbers, bad glob patterns, and contradictory settings (e.g. a key that is both required and ignored). Uses the same upward lookup as every other command. Read-only; exits `1` when issues are found.
```bash
forge config validate                  # validate the discovered .forge.toml
forge config validate path/.forge.toml # validate a specific file
forge config validate -e               # errors only
```

#### `forge config global`
Opens your personal settings in your editor, creating them on first use, and checks them when you close it. They hold your name, GitHub username, default license, editor, and the templates to add to every new repository. They apply to you on this machine; project rules stay in `.forge.toml`.
```bash
forge config global         # edit your personal settings
forge config global --path  # print where the file is
forge config global -e nano # use another editor this time
```
```toml
[user]
author = "Jane Doe"
github = "janedoe"
license = "mit"
editor = "code"             # empty: your code editor if one is installed

[repo.init]
templates = ["PLAN.md"]   # added by forge repo init
```

---

### `forge env`
Groups all `.env` management subcommands — generate, validate, and populate your env files.
```bash
forge env   # prints help and available subcommands
```

#### `forge env check`
Validates a `.env` file against key naming rules, reporting errors and warnings with line numbers.
```bash
forge env check            # validate .env, show errors and warnings
forge env check -e         # show errors only
forge env check .env.prod  # validate a specific file
```

#### `forge env scan`
Scans Python, Go, JS/TS and docker compose files for environment variable references (`os.getenv`, `os.environ`, `os.Getenv`, `process.env`, `import.meta.env`, `${VAR}`, ...) and cross-checks them against `.env` and `.env.example`. Respects `.gitignore` inside a git repo. Read-only; exits `1` when issues are found.

Reports keys that are used but missing from `.env` (error), used but commented out in `.env` (error), used but missing from `.env.example` (warn), and defined in `.env` but never referenced (warn). A key whose every usage has a fallback in code (`getenv("X", "d")`, `X || "d"`, `${X:-d}`, `os.LookupEnv`) is downgraded to a warning.
```bash
forge env scan                  # scan current directory against .env
forge env scan services/api     # scan a subdirectory
forge env scan -v               # list every code location per key
forge env scan -e               # errors only
forge env scan -f .env.example  # compare against another file (CI)
forge env scan -x tests         # skip a directory (repeatable; adds to env.scan.exclude)
forge env scan -x "*_test.go"   # skip by glob; quote it so the shell does not expand it
```

#### `forge env add`
Appends predefined variable sets (presets) to your .env file. It skips existing keys and adds section headers for organization.
```bash
forge env add --db --redis     # add Database and Redis boilerplate
forge env add --ai --web       # add AI and Web framework presets
```

#### `forge env example`
Generates a `.env.example` from the current `.env` file, stripping values and preserving comments.
```bash
forge env example      # generate .env.example, prompt if it already exists
forge env example -y   # overwrite existing .env.example without prompt
```

> `forge env example` is currently in beta — review your `.env.example` before committing.
---

### `forge template`
Keeps your standard files in one place and copies them into any repository. Forge ships templates for `README.md`, `CHANGELOG.md`, `LICENSE` and `.gitignore`. Your own version of a file always takes priority over the built-in one. Asks before overwriting an existing file.
```bash
forge template README.md          # copy the README template here
forge template .gitignore go      # versions: generic, go, python
forge template LICENSE apache     # versions: mit, apache, gpl, agpl, bsd
forge template PLAN.md --to docs  # copy into another folder
```

Manage the templates:
```bash
forge template ls                           # list forge's templates and yours
forge template new PLAN.md                  # write your own in your editor
forge template new PLAN.md --from ./PLAN.md # save a file you already have
forge template new .gitignore rust          # add a version to an existing template
forge template edit README.md               # change it; built-in ones become your own copy
forge template edit README.md -e nano       # use another editor this time
forge template reset README.md              # bring back forge's original
forge template rm PLAN.md                   # delete one of your own
forge template path                         # print where yours are stored
```

These placeholders are filled in on copy: `{project-name}`, `{author}`, `{author-link}`, `{date}` and `{year}`. Any other text in braces is left alone.

| System | Your templates and settings |
|---|---|
| Linux | `~/.config/forge/` |
| macOS | `~/Library/Application Support/forge/` |
| Windows | `%AppData%\forge\` |

Set `FORGE_CONFIG_DIR` to use another folder, for example one you keep in git.

---

### `forge repo`
Creates new repositories.
```bash
forge repo   # prints help and available subcommands
```

> `forge repo readme`, `license`, `gitignore` and `changelog` still work, but will be removed in 2.0.0. Use `forge template` instead.

#### `forge repo init`
Initializes a new git repository with forge scaffolding — generates a `.gitignore`, `README.md`, `LICENSE`, and `CHANGELOG.md` in one shot, using your own versions if you have any, plus the templates listed in your personal settings. Defaults to the generic gitignore and to your default license, or MIT.
```bash
forge repo init                                         # initialize current directory
forge repo init my-project                              # create and initialize a new directory
forge repo init my-project --lang go                    # initialize with Go gitignore
forge repo init my-project --license apache             # initialize with Apache license
forge repo init my-project --lang go --license apache   # Go gitignore, Apache license
```

---

### `forge report`
Prints a one-screen health summary of the current repository, with the command that shows the details for each problem. It covers `.forge.toml` validity, `env check` and `env scan` results, required files, uncommitted and unpushed work, stale branches, env files or private keys tracked by git, and whether the changelog matches the latest tag. Read-only and offline. Exits `1` on errors only; warnings alone exit `0`.
```bash
forge report      # full report
forge report -e   # errors only
```

Configure it in `.forge.toml`:
```toml
[report]
check_level = "warn"                    # "error" is the same as always passing -e
skip = ["release"]                      # config, env, files, git, safety, release
required_files = ["README", "PLAN.md"]  # files that must exist at the repo root
```

---

### `forge git`
Opinionated git helpers — not a git replacement. Forge handles commit structure and convention enforcement; for everything else, use git directly.
```bash
forge git   # prints help and available subcommands
```

#### `forge git add`
Stages files after checking them. `.env` files are always rejected, files matching `git.add.blocklist_patterns` are blocked, and files over `git.add.max_file_size_mb` are handled according to `git.add.on_file_size_violation`.
```bash
forge git add main.go cmd/   # stage files or directories
forge git add . --dry-run    # preview what would be staged or blocked
```

#### `forge git commit`
Validates the message against the domains and format defined in `.forge.toml`, then commits the staged changes. Falls back to defaults if no config file exists.
```bash
forge git commit -m "[FEAT] add config loader"            # validate and commit
forge git commit -m "[FEAT] add config loader" --dry-run  # run the checks without committing
forge git commit --amend                                  # amend, reusing the previous message
```

#### `forge git clean`
Scans local branches and flags ones that are stale by age or commits behind the base branch. Dry-run by default — `--remove` shows what will be deleted and prompts for confirmation, `--force` skips the prompt. `main`, `master`, and the default branch are always protected.
```bash
forge git clean                             # dry-run, show stale branches
forge git clean --days 30                   # flag branches older than 30 days
forge git clean --behind 10                 # flag branches 10+ commits behind
forge git clean --days 30 --remove          # show deletions and prompt
forge git clean --days 30 --remove --force  # delete without prompt
```

#### `forge git restore`
Recovers a deleted or modified file from git history using fuzzy path matching. Deletion commits are filtered from the picker. Restored file is left unstaged for review.
```bash
forge git restore config.go                  # fuzzy match, interactive commit picker
forge git restore config.go --latest         # skip menu, restore from most recent non-deletion commit
forge git restore config.go --commit <hash>  # restore from a specific commit
forge git restore config.go --dry-run        # preview match and target commit, no changes
```

---

## Installation

**Using Go:**
```bash
go install github.com/GuechtouliAnis/forge@v1.11.0
```
> Ensure `$(go env GOPATH)/bin` is in your `PATH`. On most systems this is `~/go/bin`. On NixOS with Home Manager, add `home.sessionPath = [ "$HOME/go/bin" ];`.

**Build from source:**
```bash
git clone git@github.com:GuechtouliAnis/forge.git
cd forge
go mod tidy
go build -o forge .
sudo mv forge /usr/local/bin/
```

## Author

[Guechtouli Anis](https://github.com/GuechtouliAnis)

*In the heat of creation, Forge shapes raw repositories into living projects — one command, one strike at a time.*
<p align="center"><sub>Where data sparks the light of revelation. ✨</sub></p>
