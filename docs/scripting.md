# Scripts, output and AI agents

[← gowec](../README.md) · [Docs](README.md)

Output formats, errors and exit codes, using gowec in scripts and CI, and the skill for AI agents.

## Output, errors and exit codes

| Flag | Output |
|---|---|
| `-o table` (default) | Tables and detail views for people |
| `-o json`, `-o yaml` | The API's own objects, unchanged |
| `-q` | Ids only, one per line |

- **Colours** are off when output is piped or `NO_COLOR` is set.
- **Spinners and the banner** only appear on a terminal.

**Errors** show the API's message and code, then any names to choose from, then a hint for the next step. Last comes the request id to quote to support:

```
✗ No size is called 'huge' (unknown_size)
  available: wa-gnp-1.1c-0.5gb, wa-gnp-1.1c-1gb, …
  request 1d9c3372-… · quote it to support
```

| Exit code | Meaning |
|---|---|
| 0 | It worked |
| 1 | The API refused, a job failed, or you answered no |
| 2 | The command was wrong (unknown command or flag, missing argument), or it needs `--yes` |
| 130 | Interrupted |

## Scripts and CI

```bash
export GOWEC_TOKEN=wec_live_…            # no config file needed
gowec vm list --status running -q | while read id; do
  gowec vm reboot "$id" -d
done

gowec vm create --name ci-runner --zone princeton --template "Ubuntu 24.04 LTS" \
  --size wa-gnp-1.1c-1gb --disk 20 --network Default-Subnet --max-price 7 -o json
```

- **Retries:** gowec retries rate limits (respecting `Retry-After`) and brief outages.
- **Request cost:** use `-o json` in loops. The `vm list` table makes four API calls (VMs, plans, volumes, usage), while JSON makes one.

## AI agents

`gowec skill` prints a skill for AI agents: a `SKILL.md` that says what gowec does, how to read and price things,
when to ask before spending or deleting, and what the exit codes mean. Any agent harness can load it.

```bash
gowec skill                              # print it
gowec skill > SKILL.md                   # save it wherever your harness reads instructions
gowec skill install                      # ~/.agents/skills/gowec/SKILL.md, linked from ~/.claude/skills/gowec
gowec skill install --dir ~/.codex/skills  # only <dir>/gowec/SKILL.md
```

- **Where it goes:** `~/.agents/skills` is the folder Codex, Gemini CLI, GitHub Copilot, Cursor and OpenCode read.
  Claude Code reads only `~/.claude/skills`, so the install links `~/.claude/skills/gowec` to the same copy.

- **Updating:** run `gowec skill install` again after updating gowec. It replaces a skill it wrote before.
- **Your own copy:** a skill named gowec that gowec didn't write is left alone, unless you pass `--force`.
  `--force` replaces another skill named gowec; it never deletes a folder holding other files.
- **Windows:** where links need admin rights or Developer Mode, `~/.claude/skills/gowec` gets a copy of the skill
  instead of a link.
- **The key:** the skill tells the agent never to ask for the API key, print it or put it on a command line.
  Log in yourself with `gowec auth login`, or give the agent a key that can only read.
