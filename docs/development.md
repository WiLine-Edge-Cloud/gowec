# Development

[← gowec](../README.md) · [Docs](README.md)

The code layout, building and testing, adding a command, and releasing a new version.

## Layout and building

| Path | What's in it |
|---|---|
| `pkg/wec/` | The SDK: client, retries, errors, paging, waiting, one file per resource. It has no CLI code, so a future Terraform provider can use it. |
| `internal/cli/` | The commands: one file per resource; `root.go` registers them; `help.go` draws the help. |
| `internal/shell/` | The interactive console: line editing, completion, history. |
| `internal/ui/` | Colours, the banner, tables, the spinner and prompts. |
| `internal/config/` | The contexts file and the `GOWEC_*` variables. |
| `cmd/gowec/` | `main`. The version is set at build time with `-X main.version`. |

```bash
make build    # bin/gowec
make test     # go test ./...
make vet
make lint     # gofmt, go mod tidy and staticcheck, as CI runs them
make test-integration   # the binary against a fake API, one test per fixed issue
make smoke    # read-only commands against a real API (GOWEC_SMOKE_CONTEXT=<context>)
make dist     # a release build of every platform in dist/ (needs goreleaser); uploads nothing
```

**Adding a command:**
1. Add the call to `pkg/wec`.
2. Add a command under its resource in `internal/cli`, using the shared helpers:
   - `r.show` for output;
   - `r.confirm` before spending or deleting;
   - `r.waitJob` for jobs;
   - `r.idempotencyKey` for paid calls;
   - `r.completeNames` for tab completion;
   - `ui.Table`, `ui.RowTable` and `ui.Pairs` for tables and detail views.
3. Follow the rules in [Spending and deleting](spending.md) for anything that spends or destroys.
4. Try it on a test account before anything that costs money.

gowec uses only the public API. A feature that needs something the API doesn't offer starts with a new API endpoint.

## Tests

There are three levels. None of them spends money or changes a real account.

| Level | Command | What it checks |
|---|---|---|
| Unit | `make test` | Only what can spend or cut something by mistake: idempotent retries, the error shape and confirmations, plus a few command rules. |
| Integration | `make test-integration` | The built `gowec` binary against a fake API (`test/integration`): one test per GitHub issue gowec fixed, written from the issue's own report, and the rules for commands that cost money. On Linux some run on a pseudo-terminal, to see the questions gowec asks. |
| Smoke | `GOWEC_SMOKE_CONTEXT=<context> make smoke` | Read-only commands against a real API through one of your saved contexts: every list in table, JSON and YAML, a get of each kind by id and name, and refusals. |

**Testing another binary.** `GOWEC_BIN` points the integration and smoke tests at any build, such as the release you installed:

```bash
GOWEC_BIN="$(command -v gowec)" make test-integration
```

Against an older release, the tests for the issues it still has fail.

The fake API never lets gowec reach a real host: every other host goes to a dead proxy.

**Open issues.** A check for something an open issue still asks is skipped, so the suite stays green while the issue is tracked. `make test-open-issues` runs those checks too, and they fail until the issue is fixed. CI lists them in its summary.

**Adding an issue test.** Put it in `test/integration`, named `TestIssue<N>_…`. Start the fake API with `newAPI(t)`, register only the routes the command calls with `a.on(...)`, and check the exit code, the output and the calls made (`a.called`, `a.writes`). A route nobody registered answers 404, and `a.unrouted()` lists those calls.

**Adding a command that costs money.** Give it a row in `TestSpend_OtherPaidCommands` (`spend_test.go`): nothing is sent without a yes, and one call with an `Idempotency-Key` is sent with it.

**By hand.** `--api-url` points a context at another API host, such as a local server:

```bash
gowec auth login --context dev --api-url http://localhost:5050
```

Some commands cost real money, so run them deliberately.


## Continuous integration

Every push to `main` and every pull request runs `.github/workflows/ci.yml`. A pull request needs all of it green:

| Job | What it checks |
|---|---|
| `lint` | `gofmt`, `go mod tidy`, `go vet` (the tests also for macOS) and `staticcheck`. `make lint` runs the same locally. |
| `test` | `go test -race` on Linux, macOS and Windows. The Linux run puts the coverage in the run's summary. |
| `integration` | `make test-integration` on Linux, where the tests have a terminal. It also lists the open-issue checks in the run's summary, without failing on them. |
| `vulncheck` | `govulncheck`: known vulnerabilities in the code gowec calls, including the Go standard library. |
| `build` | Every release platform builds, the GoReleaser config is valid, and `install.sh` passes `shellcheck`. |

A new push to a pull request cancels that pull request's older run. Runs on `main` never wait for or cancel each other, so every merged commit gets its own result.

The CI badge in the README shows the state of `main`.

## Releasing a new version

A pushed tag that starts with `v` publishes a release. The release workflow (`.github/workflows/release.yml`) runs vet and the tests, builds macOS, Linux and Windows with GoReleaser (`.goreleaser.yaml`), and publishes a GitHub Release with the archives, `checksums.txt`, `install.sh` and notes from the commits.

1. **Land the changes on `main`** and wait for its `ci` run to pass.

   ```bash
   git push origin main
   ```

2. **Pick the version.** Versions follow [semantic versioning](https://semver.org): `vMAJOR.MINOR.PATCH`.
   - **Patch** (`v0.1.1`): fixes only.
   - **Minor** (`v0.2.0`): new commands or flags.
   - **Major** (`v1.0.0`): something that breaks existing scripts, such as a renamed command or flag, or a changed `-o json` shape. While gowec is `0.x`, a minor version may also break things; say so in the release notes.

   See the last one with `git describe --tags --abbrev=0`.

3. **Optional: try it as a pre-release.** A tag with a suffix is published as a pre-release and never becomes the one `install.sh` installs by default:

   ```bash
   git tag v0.2.0-rc1 && git push origin v0.2.0-rc1
   curl -fsSL https://github.com/WiLine-Edge-Cloud/gowec/releases/download/v0.2.0-rc1/install.sh | GOWEC_VERSION=v0.2.0-rc1 sh
   ```

4. **Tag the commit on `main` and push the tag:**

   ```bash
   git checkout main && git pull
   git tag v0.2.0
   git push origin v0.2.0
   ```

5. **Watch it publish.** In the repo's **Actions** tab, the `release` run takes about two minutes. The [Releases page](https://github.com/WiLine-Edge-Cloud/gowec/releases) then shows `gowec v0.2.0` with seven files: five archives, `checksums.txt` and `install.sh`. Edit the generated notes there if they need a sentence for people.

6. **Check the install** on a Mac or Linux machine:

   ```bash
   curl -fsSL https://github.com/WiLine-Edge-Cloud/gowec/releases/latest/download/install.sh | sh
   gowec version
   ```

   A `504` right after publishing is GitHub still settling the new files; it clears within a few minutes.

**If a release is broken,** don't move or re-push its tag: people may already have installed it. Fix the problem on `main` and release the next patch version. To stop new installs of the broken one in the meantime, delete its GitHub Release (keep the tag); `latest` then points back to the previous release.

**Only maintainers can push `v*` tags** (a tag ruleset on the repo), because each one publishes a release that anyone can install.

To try a release build without publishing anything, run `make dist` and look in `dist/`.
