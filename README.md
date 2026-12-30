# shelp

Quick, copyable examples for command-line tools, right in your terminal.

![shelp du](assets/demo.png)

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/rdingram/shelp/main/install.sh | sh
shelp --setup
```

Works on Linux, WSL, macOS and BSD. You need an
[OpenRouter API key](https://openrouter.ai/settings/keys) or another
OpenAI-compatible service. A lookup usually costs well under a cent.

You can also [install it by hand](docs/reference.md#installing-by-hand).

## Use

```sh
shelp du                         # common examples
shelp du biggest folders here    # something specific
shelp show my ip address         # when you don't know the command
shelp --web gron                 # a tool you don't have installed
```

## How it works

shelp reads the manual or `--help` of the version you have installed and asks a
language model for examples based on it. Each answer tells you its source and flags
options it couldn't find there.

Your question and the tool's documentation are sent to the AI service. Use
`--no-docs` for private tools. AI can be wrong, so read a command before you run it.

See the [reference](docs/reference.md) for all options and settings.

## Licence

[MIT](LICENSE)
