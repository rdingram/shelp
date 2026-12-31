# shelp

Fast, copy-ready command examples in your terminal, grounded in the documentation installed on your machine.

`shelp` reads the `man` page or `--help` output of the exact version you have installed, asks an LLM for concise examples, and checks every flag and subcommand against those docs before printing the result.

![Running "shelp du" lists common du commands, each with a one-line description](assets/demo.png)

## Why shelp?

- **Grounded in your version:** Reads local `man` pages (including subcommand pages like `git-reset(1)`) or safely inspects `--help` trees, and accounts for GNU, BSD, and BusyBox differences.
- **Verified output:** Checks every option in the generated commands against the documentation, drops invented subcommands, and explicitly labels any flag that came from model memory instead of the docs.
- **Ask in plain English:** Describe what you want to do without remembering the tool name (`shelp show my ip address`), and `shelp` picks the best installed command for the job.
- **Works for tools you don't have:** Pass `--web` to pull manuals from `manpages.debian.org` or `man.archlinux.org` (or fall back to web search).
- **Made for copying and pasting:** Realistic example values instead of `<placeholders>`, syntax highlighting that adapts to light and dark terminals, and no leading `$` to trim.
- **Fast and self-contained:** Single static Go binary with a 30-day local cache that automatically invalidates when a tool is upgraded.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/rdingram/shelp/main/install.sh | sh
shelp --setup
```

Runs on Linux, WSL, macOS, FreeBSD, OpenBSD, and NetBSD. You'll need an [OpenRouter API key](https://openrouter.ai/settings/keys) or any OpenAI-compatible endpoint (including local servers). With the default model, a lookup typically costs well under a cent.

You can also install with Go (`go install github.com/rdingram/shelp@latest`) or [install a release archive by hand](docs/reference.md#installing-by-hand).

## Usage

```sh
shelp du                                         # common examples for a command
shelp git undo last commit but keep changes      # ask for something specific
shelp show my ip address                         # describe a task without naming a tool
shelp --web gron                                 # look up a tool you don't have installed
shelp -i tar                                     # interactive prompt for the task
shelp                                            # interactive prompt for command and task
```

### Ask for a specific task

Put the command first and describe what you want to do. Every answer ends with where the command is installed and which documentation `shelp` verified the flags against.

![Running "shelp git undo last commit but keep changes" shows two git reset commands](assets/specific.png)

### Describe the task without naming a command

If you don't know which tool to use, just ask (no quotes required). `shelp` distinguishes plain-English questions from command names and picks the best matching tool installed on your system.

![Running "shelp show my ip address" suggests the ip command with three examples](assets/question.png)

### Look up tools you don't have installed

Add `--web` to fetch documentation from online manual repositories (`manpages.debian.org`, `man.archlinux.org`) or search the web when no manual page exists.

![Running "shelp --web gron" shows examples from the online manual and notes that gron isn't installed](assets/web.png)

### Interactive mode

Run `shelp` with no arguments, or `shelp -i <command>`, to be prompted interactively.

![Running "shelp -i tar" asks "What do you want to do with tar?"](assets/prompt.png)

<details>
<summary>More examples: networking &amp; troubleshooting (tcpdump, mtr, tracepath, nmap, snmpwalk, iperf3)</summary>

<br>

**Find the switch port you're plugged into (LLDP/CDP)**

![Running "shelp tcpdump show lldp or cdp neighbor of this port" shows three tcpdump captures for LLDP and CDP](assets/tcpdump.png)

**Trace a path over a TCP port when ICMP is blocked**

![Running "shelp mtr trace path to 8.8.8.8 over tcp 443" shows three mtr commands](assets/mtr.png)

**Find the path MTU to a host**

![Running "shelp find the path mtu to a host" suggests tracepath with three examples](assets/pmtu.png)

**Find live hosts in a subnet**

![Running "shelp --web nmap find live hosts in a subnet" shows three nmap ping scans](assets/nmap.png)

**List switch interfaces over SNMP**

![Running "shelp --web snmpwalk list interface names on a switch" shows three snmpwalk commands](assets/snmpwalk.png)

**Test UDP throughput**

![Running "shelp --web iperf3 test udp throughput" shows the server command and three client tests](assets/iperf3.png)

</details>

## Options

Pass `shelp` flags **before** the command name; anything after it is treated as part of your query (so `shelp tar -xzf` explains `tar -xzf`).

| Option | Description |
| --- | --- |
| `-i` | Prompt interactively for what you want to do |
| `-n N` | Number of examples to show (default `4`, max `20`) |
| `-m MODEL` | Override the configured model for this lookup |
| `--fresh` | Bypass the 30-day local cache |
| `--web` | Look up documentation online for tools not installed locally |
| `--no-docs` | Skip reading local documentation (useful for private/internal tools) |
| `--setup` | Configure API key, model, and base URL |
| `--version` | Show version |

Configuration is stored in `~/.config/shelp/config.json` (macOS: `~/Library/Application Support/shelp/config.json`) and can be overridden with `OPENROUTER_API_KEY`, `SHELP_API_KEY`, `SHELP_MODEL`, `SHELP_BASE_URL`, and `NO_COLOR`.

See the [full reference](docs/reference.md) for details on documentation matching, subcommand discovery, environment variables, manual installation, and building from source.

## Privacy & safety

- **What gets sent:** Each lookup sends the command name, your question, your OS type (e.g. Linux GNU, Alpine BusyBox, macOS BSD), and the relevant documentation to your configured API endpoint. Use `--no-docs` if a tool's help text shouldn't leave your machine.
- **Safe local inspection:** `shelp` never executes arbitrary scripts just to read `--help`. It checks whether a binary or script safely supports `--help` first, and runs it isolated from your terminal, display, current working directory, and API keys.
- **Verify before running:** `shelp` avoids adding confirmation-skipping flags (`-f`, `--yes`, `--noconfirm`) unless asked and calls out destructive actions, but models can still make mistakes. Always read a command before running it.

## License

[MIT](LICENSE)
