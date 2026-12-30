# shelp reference

- [Options](#options)
- [Where examples come from](#where-examples-come-from)
- [Settings](#settings)
- [Installing by hand](#installing-by-hand)
- [Building](#building)

## Options

Options go before the command. Anything after it is part of the question, so
`shelp tar -xzf` asks about `tar -xzf`.

If it isn't clear whether the first word is a command, `shelp` asks the model, which
takes a moment longer. Put the question in quotes to say it isn't one.

| Option | |
| --- | --- |
| `-i` | ask what you want to do |
| `-n 4` | how many examples to show (default 4) |
| `-m MODEL` | use another model |
| `--fresh` | skip the cached answer |
| `--web` | look it up online, for tools you don't have |
| `--no-docs` | don't read the installed documentation |
| `--setup` | set the API key, model and endpoint |
| `--version` | show the version |

## Where examples come from

A language model writes the examples, working from the documentation installed on
your computer so that they match your version of the tool. `shelp` reads the
manual page or, if there isn't one, runs the tool with `--help`. Scripts are only
run this way if they clearly support `--help`.

For tools with subcommands, such as `cargo` or `gh`, it reads the help of the
subcommands too, but only if the tool is built with a library known to handle
`--help` safely everywhere. Otherwise it reads only the ones you name. Examples
that use a subcommand missing from the tool's help are left out or, if that help
says it is incomplete, marked as coming from memory.

Every answer ends with where the commands in it are installed, or that they aren't,
and what the examples are based on. `shelp` checks each option of the tool against the
documentation and names any it can't find:

```
Based on the du(1) manual on this system
Based on the foo(1) manual on this system, except --bar (from memory)
Based on the gron(1) manual at manpages.debian.org
Based on a web search of docs.fly.io and fly.io
From the model's memory, not checked
```

For a question that doesn't name a command, such as `shelp show my ip address`,
the model first suggests commands and `shelp` picks the best one that is installed
and has a manual page. This takes a little longer. If none fits, the answer comes
from memory.

With `--web`, `shelp` reads the manual page from manpages.debian.org or
man.archlinux.org, which is free. If neither has one, it searches the web through
OpenRouter, which costs about $0.002 and takes 3 to 5 seconds. Online documentation
may describe a different version from the one you install.

An option being real doesn't guarantee the command does what you want. Read it
before you run it, especially if it deletes things.

## Settings

Settings are saved in `~/.config/shelp/config.json` (on macOS,
`~/Library/Application Support/shelp`), readable only by you. Environment
variables take priority:

| Variable | |
| --- | --- |
| `OPENROUTER_API_KEY` | key, used only with OpenRouter |
| `SHELP_API_KEY` | key for whichever endpoint is set |
| `SHELP_MODEL` | default `anthropic/claude-haiku-5.5` |
| `SHELP_BASE_URL` | default `https://openrouter.ai/api/v1`; any OpenAI-compatible endpoint works |

Each lookup sends the command name, your question, your operating system type and
the tool's documentation. Use `--no-docs` for private tools whose help text
shouldn't leave your computer. `--web` also sends the command name to the manual
sites and, if it has to search, your question to a search service.

Answers are cached for 30 days. Set `NO_COLOR=1` to turn colours off.

## Installing by hand

Download the archive for your system from the
[latest release](https://github.com/rdingram/shelp/releases/latest). It holds one
self-contained program.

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

```sh
tar -xzf shelp_*_linux_amd64.tar.gz
mkdir -p ~/.local/bin
cp shelp_*_linux_amd64/shelp ~/.local/bin/
```

If the shell can't find `shelp`, add `~/.local/bin` to your `PATH`. The macOS
builds aren't notarized, so if macOS blocks one you downloaded in a browser, run
`xattr -d com.apple.quarantine ~/.local/bin/shelp`.

The install script does the same. It picks the archive, checks it against
`checksums.txt` and copies the program to `~/.local/bin`. Set `SHELP_INSTALL_DIR` to
use another folder. To update, run it again.

## Building

With [Go](https://go.dev/dl/) 1.27 or newer:

```sh
go install github.com/rdingram/shelp@latest    # or, in a clone:
go build .
go test ./...
```

`scripts/release.sh 1.2.3` builds every archive and `checksums.txt` into `dist/`.
