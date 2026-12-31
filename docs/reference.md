# shelp reference

- [Options](#options)
- [How lookups work](#how-lookups-work)
- [Configuration & caching](#configuration--caching)
- [Privacy & safety](#privacy--safety)
- [Installing by hand](#installing-by-hand)
- [Building from source](#building-from-source)

## Options

Pass `shelp` options **before** the command name. Anything after the first non-flag argument is treated as part of your query, so `shelp tar -xzf` asks about `tar -xzf`.

| Option | Description |
| --- | --- |
| `-i` | Prompt interactively for what you want to do (run bare `shelp` to prompt for the command too) |
| `-n N` | Number of examples to show (default `4`, max `20`) |
| `-m MODEL` | Model to use for this lookup, overriding config and environment variables |
| `--fresh` | Bypass the 30-day cache and fetch a fresh answer |
| `--web` | Look up documentation online instead of locally, for tools you don't have installed |
| `--no-docs` | Skip reading local documentation and answer from model memory |
| `--setup` | Interactively configure the API key, model, and base URL |
| `--version` | Print the installed version |
| `-h`, `--help` | Show usage help |

`--web` and `--no-docs` cannot be used together.

### Commands vs. plain-English questions

When you run `shelp` with multiple words, it decides whether the first word is a command name or the start of a question:

- If the first word isn't an installed command (or shell builtin), or is followed by a common English sentence word (as in `shelp make a folder`), `shelp` asks the model to disambiguate it. This adds one quick classification step.
- To skip disambiguation and force a plain-English lookup, put the question in quotes (for example, `shelp "find large files"`).

## How lookups work

### Local documentation (default)

To keep examples accurate for the exact version installed on your machine, `shelp` gathers local documentation before asking the model:

1. **Subcommand manual pages:** If your query starts with a subcommand word (such as `shelp git rebase ...`), `shelp` first looks for a dedicated manual page like `git-rebase(1)`.
2. **Command manual pages:** Looks up the tool's `man` page in executable sections (`1`, `6`, and `8`, skipping system call and library pages).
3. **`--help` output:** If no manual page exists, or if the tool has subcommands and is built with a CLI library known to handle `--help` safely, `shelp` reads `--help` directly:
   - Compiled binaries using `cobra`, `urfave/cli`, `kong`, `kingpin`, or `clap` support full subcommand tree discovery (reading top-level and relevant nested subcommands).
   - Other binaries and standard script wrappers (Python `argparse`, pip launchers, npm packages) only inspect `--help` for subcommands you explicitly mention, and only when the parent help indicates subcommand `--help` support.
   - Plain scripts that visibly reference `--help` are only invoked at the top level.
   - Arbitrary scripts without clear `--help` support are never executed.

Long documentation is trimmed to a ~40 KB budget, keeping the `NAME`, `SYNOPSIS`, and `EXAMPLES` sections, paragraphs matching words in your query, and the opening lines of remaining entries so option names stay visible.

`shelp` also passes your OS/userland type (`Linux (GNU tools)`, `Alpine Linux (BusyBox tools)`, `macOS (BSD tools)`, or the Go OS name) so the model avoids incompatible flags.

### Plain-English questions

When no command is named (such as `shelp show my ip address`), the model first suggests up to six suitable commands, preferring preinstalled ones:

- **Local mode:** `shelp` picks the first suggested tool that is installed in your `PATH` and has a `man` page. Model-suggested commands are never executed with `--help`. If none matches, the answer comes from model memory.
- **Web mode (`--web`):** The suggested tool doesn't need to be installed; `shelp` looks up the top match online.

### Online documentation (`--web`)

With `--web`, `shelp` looks for documentation in this order:

1. **Online manual repositories (free):** Checks `manpages.debian.org` first, then `man.archlinux.org`, following subcommand manual pages (like `restic-backup(1)`) when relevant.
2. **Web search fallback:** If neither manual site has a page, `shelp` searches the web via OpenRouter (`openrouter:web_search`). This requires OpenRouter as the configured endpoint, costs roughly $0.002, and typically takes 3–5 seconds.

Online documentation may describe a different version from the one you install locally.

### Flag verification and source attribution

`shelp` does not take the model's output on faith. Before printing an answer:

- **Subcommand checking:** For `--help`-documented tools, examples that invoke a subcommand missing from the tool's help are dropped (and retried once if none remain), unless the help output notes that its command list is incomplete (such as plugins, extensions, or aliases), in which case they are marked as coming from memory.
- **Flag checking:** Every flag in every example (including combined short flags like `-xzf`, `--no-*` forms, and subcommand man pages) is checked against the documentation. Any flag not found is explicitly listed.
- **Install status:** Each command used in the examples is checked live against your `PATH` and shell builtins (never cached), showing where it is installed or noting that it isn't.

Every answer ends with an attribution line describing what it was checked against:

```text
Based on the du(1) manual on this system
Based on the foo(1) manual on this system, except --bar (from memory)
Based on the git(1) manual on this system, options checked in the git-reset(1) manual
Based on the gron(1) manual at manpages.debian.org
Based on a web search of docs.fly.io and fly.io
From the model's memory, not checked
```

## Configuration & caching

### Config file and environment variables

`shelp --setup` saves your settings to a user-only file (`0600` inside a `0700` directory):

- **Linux / BSD:** `~/.config/shelp/config.json` (respects `XDG_CONFIG_HOME`)
- **macOS:** `~/Library/Application Support/shelp/config.json`

Precedence is `-m` flag > environment variables > `config.json` > built-in defaults.

| Variable | Default / behavior |
| --- | --- |
| `OPENROUTER_API_KEY` | API key, used only when the endpoint is `openrouter.ai` |
| `SHELP_API_KEY` | API key for whichever endpoint is active (takes precedence over `OPENROUTER_API_KEY`) |
| `SHELP_MODEL` | `anthropic/claude-haiku-5.5` |
| `SHELP_BASE_URL` | `https://openrouter.ai/api/v1` (any OpenAI-compatible `/chat/completions` endpoint works) |
| `NO_COLOR` | Disable ANSI colors when set |
| `SHELP_INSTALL_DIR` | Target directory for `install.sh` (default `~/.local/bin`) |

A saved API key is only ever sent to the `base_url` it was configured for. Non-OpenRouter endpoints (such as local servers like Ollama, llama.cpp, or vLLM) do not require an API key, and `shelp` automatically falls back to plain chat completions if a server or model rejects structured JSON schema parameters.

### Caching

Answers are cached locally for 30 days in your user cache directory (`~/.cache/shelp/` on Linux/BSD, `~/Library/Caches/shelp/` on macOS).

Cache keys include the endpoint, model, query, documentation source, and the installed binary's path, size, and modification time, so upgrading a tool automatically invalidates stale entries. Pass `--fresh` to skip the cache for a single lookup.

## Privacy & safety

- **Network traffic:** Each lookup sends the command name, your question, your OS type, and the tool's documentation to your configured API endpoint. Use `--no-docs` for private or internal tools whose help text should not leave your computer. With `--web`, the command name is also sent to the manual sites and, if falling back to search, your query is sent to OpenRouter's web search.
- **Isolated local execution:** When running `man` or `--help`, `shelp` executes the process from `/`, in its own process group with a strict timeout, with `LC_ALL=C` and `NO_COLOR=1`, and with `DISPLAY`, `WAYLAND_DISPLAY`, `SHELP_API_KEY`, and `OPENROUTER_API_KEY` removed from the environment.
- **Command safety:** `shelp` instructs the model not to include confirmation-skipping flags (`-f`, `--yes`, `--noconfirm`) unless requested and to note when a command deletes data. Even verified flags can do something unintended, so always read a command before running it.

## Installing by hand

Download the archive for your platform from the [latest release](https://github.com/rdingram/shelp/releases/latest). Each archive contains a single self-contained binary.

| System | `uname -m` | Archive |
| --- | --- | --- |
| Linux, WSL | `x86_64` | `linux_amd64` |
| Linux, WSL | `aarch64` | `linux_arm64` |
| Linux (Raspberry Pi, 32-bit) | `armv6l`, `armv7l` | `linux_armv6` |
| Linux (32-bit PC) | `i686` | `linux_386` |
| Linux | `riscv64` | `linux_riscv64` |
| macOS 13+ (Apple silicon) | `arm64` | `darwin_arm64` |
| macOS 13+ (Intel) | `x86_64` | `darwin_amd64` |
| FreeBSD | `amd64`, `arm64` | `freebsd_amd64`, `freebsd_arm64` |
| OpenBSD, NetBSD | `amd64` | `openbsd_amd64`, `netbsd_amd64` |

Extract and copy `shelp` into a directory on your `PATH`:

```sh
tar -xzf shelp_*_linux_amd64.tar.gz
mkdir -p ~/.local/bin
cp shelp_*_linux_amd64/shelp ~/.local/bin/
```

If your shell can't find `shelp`, add `~/.local/bin` to your `PATH`.

On macOS, release binaries are not notarized. If Gatekeeper blocks a binary downloaded through a browser, remove the quarantine attribute:

```sh
xattr -d com.apple.quarantine ~/.local/bin/shelp
```

The install script (`install.sh`) automates these steps: it detects your OS and architecture, verifies the archive's SHA-256 checksum against `checksums.txt`, and atomically installs `shelp` into `~/.local/bin` (or `SHELP_INSTALL_DIR`). Re-run it anytime to update.

## Building from source

Requires [Go](https://go.dev/dl/) 1.27 or newer:

```sh
go install github.com/rdingram/shelp@latest
```

Or from a local clone:

```sh
go build .
go test ./...
```

To build all release archives and `checksums.txt` into `dist/`:

```sh
scripts/release.sh 1.2.3
```
