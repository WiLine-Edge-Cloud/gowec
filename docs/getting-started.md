# Getting started

[← gowec](../README.md) · [Docs](README.md)

Install gowec, log in with an API key, and use the interactive console.

## Install

On macOS or Linux:

```bash
curl -fsSL https://github.com/WiLine-Edge-Cloud/gowec/releases/latest/download/install.sh | sh
```

The script downloads the latest build for your system, checks it against the release's checksums, and installs it without asking anything:

- **Updating:** it replaces the `gowec` already on your `PATH`, wherever it is.
- **First install:** it goes to `/usr/local/bin` when you can write there, else to `~/.local/bin`. On most Macs that's `~/.local/bin`, which isn't on the `PATH` yet; the script prints the line that adds it:

  ```bash
  echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc
  ```

  With bash, use `~/.bashrc` instead of `~/.zshrc`.

It never uses `sudo`. Then check it runs with `gowec version`.

- **A specific version:** `curl -fsSL …/install.sh | GOWEC_VERSION=v0.1.0 sh`
- **Another folder:** `curl -fsSL …/install.sh | GOWEC_INSTALL_DIR=~/bin sh`
- **Windows:** download [gowec_windows_amd64.zip](https://github.com/WiLine-Edge-Cloud/gowec/releases/latest/download/gowec_windows_amd64.zip) and put `gowec.exe` on your `PATH`.
- **From source,** with Go 1.27 or newer: `make build`, then put `bin/gowec` on your `PATH`.

**Updating.** Run the same `curl … | sh` line again: it replaces `gowec` with the latest release. Your contexts and keys in `~/.config/gowec/` are kept. `gowec version` shows what you have, and the [releases page](https://github.com/WiLine-Edge-Cloud/gowec/releases) lists what changed in each version. On Windows, download the new zip and replace `gowec.exe`.

For shell completion outside the console, add the script for your shell:

```bash
gowec completion zsh > "${fpath[1]}/_gowec"      # bash, fish and powershell work too
```

## Log in

1. **Open API keys** in the WEC portal: **Settings → API access**, then **Create key**.

   <img src="images/api-keys.png" alt="The API keys page in the WEC portal, with the Create key button at the top right" width="760">

2. **Choose what the key can do.**
   - **Name:** something you'll recognise later, such as "gowec on my laptop".
   - **What it can do:** **Read only** lets gowec look but not change anything. To start, stop or create things, set **Manage** on those areas, or pick **Full access**.
   - **Money and deletes:** turn on **Can spend from the wallet** for commands that charge, such as `vm create`, `plan upgrade` and `plan addon add`. Turn on **Can delete resources** for `delete` and `release` commands. Both need **Manage** on at least one area.
   - **Expires:** 30 days, 90 days, 1 year or a date. Create a new key before it runs out.

   <img src="images/create-api-key.png" alt="The Create an API key dialog: name, what it can do per area, money and deletes, and expiry" width="420">

   The key acts as you and can never do more than you can. It stops working if you leave the team.

3. **Copy the key.** It's shown once, and it starts with `wec_`.
4. **Save it in gowec.** gowec checks the key against the API before saving it.

```bash
gowec auth login                                   # asks for the key (hidden); context "default"
gowec auth login --context work                    # a second account, saved separately
echo "$WEC_KEY" | gowec auth login --token-stdin   # no prompt
gowec auth status                                  # account, permissions, guards, expiry
gowec auth logout                                  # forget the saved key (it stays valid)
```

**Contexts.** Each key is saved under a *context*: an API host plus a key.
- Contexts live in `~/.config/gowec/config.yaml`, readable by you only (mode 0600).
- `gowec context list` lists them, and `gowec context use <name>` switches.
- The default host is the prepaid deployment, `https://prepaid-cloudapi.wiline.com`.

| Environment variable | What it does |
|---|---|
| `GOWEC_TOKEN` | Uses this key instead of the saved one, with no config file |
| `GOWEC_API_URL` | Uses this API host |
| `GOWEC_CONTEXT` | Picks a context (same as `--context`) |
| `GOWEC_CONFIG` | Keeps the config somewhere else |
| `NO_COLOR` | Turns colours off |

`auth status` warns in red when the key expires within a week.

## The console

Run `gowec` with no arguments on a terminal.

1. It shows the name, the version, and a status line: the context, account, key and its expiry.
2. Then a prompt appears:

```
 gowec local › vm list
```

**Inside the console**
- Type any command without the `gowec` prefix. If you type it out of habit (or paste a line from these docs), it is ignored.
- Help, examples and hints inside the console drop the prefix too, so what they show is what you type. Outside it they keep `gowec`.
- **Tab** completes commands, flags and names: VMs, volumes, networks, VPCs, addresses, ACLs, security groups, tickets, plans.
- History is kept in `~/.config/gowec/history`.
- **Ctrl-C** stops the running command or wait, and keeps the console open.
- **Ctrl-D**, `exit` or `quit` leaves.
- `clear` clears the screen, and `help` lists the commands.
- Logging in or switching context updates the prompt.
