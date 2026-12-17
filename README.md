<p align="center">
  <img src="docs/images/logo.svg" alt="gowec" width="112">
</p>

<h1 align="center">gowec</h1>

<p align="center">
  The WEC cloud from your terminal.<br>
  <br>
  <a href="https://github.com/WiLine-Edge-Cloud/gowec/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/WiLine-Edge-Cloud/gowec/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/WiLine-Edge-Cloud/gowec/actions/workflows/release.yml"><img src="https://github.com/WiLine-Edge-Cloud/gowec/actions/workflows/release.yml/badge.svg" alt="Release build"></a>
  <a href="https://github.com/WiLine-Edge-Cloud/gowec/releases/latest"><img src="https://img.shields.io/github/v/release/WiLine-Edge-Cloud/gowec?label=release&color=2563eb" alt="Latest release"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/WiLine-Edge-Cloud/gowec?color=2563eb" alt="Go version"></a>
  <a href="https://pkg.go.dev/github.com/WiLine-Edge-Cloud/gowec/pkg/wec"><img src="https://pkg.go.dev/badge/github.com/WiLine-Edge-Cloud/gowec/pkg/wec.svg" alt="Go reference for the SDK"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-2563eb" alt="MIT license"></a>
</p>

`gowec` manages your WEC VMs, storage, networks, plans and support tickets
with an account API key. Run `gowec` alone for an interactive console with tab
completion, or give it a command for scripts and CI.

> gowec works with prepaid WEC accounts, through the public API at
> `https://prepaid-cloudapi.wiline.com`.

## Install

On macOS or Linux:

```bash
curl -fsSL https://github.com/WiLine-Edge-Cloud/gowec/releases/latest/download/install.sh | sh
```

Run the same line again to update. On Windows, download
[gowec_windows_amd64.zip](https://github.com/WiLine-Edge-Cloud/gowec/releases/latest/download/gowec_windows_amd64.zip)
and put `gowec.exe` on your `PATH`. [More install options →](docs/getting-started.md#install)

## Log in

Create an API key in the WEC portal under **Settings → API access**, then:

```bash
gowec auth login      # paste the key; gowec checks it before saving
gowec auth status     # who you are, what the key can do, when it expires
```

[Choosing the key's permissions, and several accounts →](docs/getting-started.md#log-in)

## Use it

Commands read `gowec <resource> <action> [target] [flags]`, and targets can be names:

```bash
gowec vm list                  # your VMs, their usage, price and renewal
gowec vm start web-1           # waits until it's done; -d to just print the job id
gowec vm get web-1 -o json     # the API's own object, for scripts
gowec wallet show
gowec ticket create --title "Need more backups" --message "…"
gowec                          # the interactive console
```

| Area | Resources |
|---|---|
| Compute | `vm`, `plan`, `snapshot`, `backup` |
| Storage | `volume` |
| Networking | `vpc`, `network`, `address`, `firewall`, `lb`, `vpn` |
| Account | `wallet`, `ssh-key`, `ticket` |
| Catalog | `zone`, `size`, `template`, `disk`, `price`, `bundle` |

`gowec --help` lists everything, and `gowec <resource> --help` shows each
command with examples. [All commands →](docs/commands.md)

## Safe with money

- **Paid commands quote first** and ask before charging the wallet.
- **Deletes ask first.** Without a terminal, both need `--yes`, or `--max-price` for paid commands.
- **Nothing is charged twice.** Retries reuse the same idempotency key, and a changed price is never accepted for you.

[How spending and deleting work →](docs/spending.md)

## For scripts and AI agents

- `-o json`, `-o yaml` and `-q` (ids only) for scripts; `GOWEC_TOKEN` instead of a saved login.
- Clear exit codes: `0` worked, `1` refused or failed, `2` wrong command or needs `--yes`.
- `gowec skill install` gives Claude Code, Codex, Cursor and other agents the instructions to use gowec safely.

[Scripts, output and AI agents →](docs/scripting.md)

## Documentation

- [Getting started](docs/getting-started.md): install, API keys, contexts, the console
- [Commands](docs/commands.md): every command with examples
- [Spending and deleting](docs/spending.md)
- [Scripts, output and AI agents](docs/scripting.md)
- [Development](docs/development.md): building, testing, releasing

## License

[MIT](LICENSE)
