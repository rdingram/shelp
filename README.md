# shelp

CLI command syntax lookup in your terminal.

![Running "shelp du" lists common du commands, each with a one-line description](assets/demo.png)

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

**Look up a command.** `shelp du`, shown above, lists its most common uses.

**Ask for something specific.** Add what you want to do after the command.

![Running "shelp git undo last commit but keep changes" shows two git reset commands](assets/specific.png)

**Describe the task** if you don't know which command to use.

![Running "shelp show my ip address" suggests the ip command with three examples](assets/question.png)

**Look up a tool you don't have.** `--web` reads its manual online.

![Running "shelp --web gron" shows examples from the online manual and notes that gron isn't installed](assets/web.png)

**Get prompted.** `-i` asks what you want to do.

![Running "shelp -i tar" asks "What do you want to do with tar?"](assets/prompt.png)

### For network engineers

**Find the switch port you're plugged into.**

![Running "shelp tcpdump show lldp or cdp neighbor of this port" shows three tcpdump captures for LLDP and CDP](assets/tcpdump.png)

**Trace a path over a TCP port**, for when a firewall drops ping.

![Running "shelp mtr trace path to 8.8.8.8 over tcp 443" shows three mtr commands](assets/mtr.png)

**Find the path MTU.**

![Running "shelp find the path mtu to a host" suggests tracepath with three examples](assets/pmtu.png)

**Find live hosts in a subnet.**

![Running "shelp --web nmap find live hosts in a subnet" shows three nmap ping scans](assets/nmap.png)

**List a switch's interfaces over SNMP.**

![Running "shelp --web snmpwalk list interface names on a switch" shows three snmpwalk commands](assets/snmpwalk.png)

**Test UDP throughput.**

![Running "shelp --web iperf3 test udp throughput" shows the server command and three client tests](assets/iperf3.png)

## How it works

shelp reads the manual or `--help` of the version you have installed and asks a
language model for examples based on it. Each answer tells you its source and flags
options it couldn't find there.

Your question and the tool's documentation are sent to the AI service. Use
`--no-docs` for private tools. AI can be wrong, so read a command before you run it.

See the [reference](docs/reference.md) for all options and settings.

## Licence

[MIT](LICENSE)
