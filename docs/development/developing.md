# Develop Moneyflow

Use this page to set up the pinned toolchain, build `bin/moneyflow`, test changes against
synthetic data with live reload, and run the checks required before committing.

## Set up the toolchain

Install [mise](https://mise.jdx.dev/getting-started.html) and `make`, then run from the
repository root:

```bash
mise trust
mise install
mise exec -- make web-install build
```

`mise.toml` pins Go, Bun, Node, `golangci-lint`, `prek`, PowerShell, `uv`, and the `air`
live-reload tool. It sets `GOTOOLCHAIN=local` so Go uses the mise-selected compiler instead of
a toolchain inherited from your shell; do not set a Go version in your shell configuration.
Keep the Go pin aligned with `go.mod` and the Bun pin aligned with `web/package.json` and CI.

Prefix the commands below with `mise exec --`, or
[activate mise in your shell](https://mise.jdx.dev/cli/activate.html) to run them directly.
`make` is the build and test entry point, and `make help` lists the main targets. The `prek`
hooks in `prek.toml` run through mise too: before a commit they check formatting and run
`make test-go-quick`, and before a push they run `make vet` and `make lint`. Run
`make install-hooks` to install them.

The Moneyflow application has no Python or CGO requirement. Python and `uv` are needed only
for building the
[documentation website](https://github.com/wesm/moneyflow/blob/main/docs/README.md).

## Set a private temporary directory on Unix

On Linux and macOS, set an owner-private temporary directory and file-creation permissions
before running tests or demos. Go creates test subdirectories using the shell's umask, and
Moneyflow rejects profile paths beneath group- or world-writable ancestors such as `/tmp`,
even when the leaf directory itself is private:

```bash
umask 077
export TMPDIR="$(mktemp -d "$HOME/moneyflow-dev.XXXXXX")"
```

Keep this setting in your current shell. Never change permissions on `/tmp` or disable profile
path checks. Tests clean up their fixtures; after all commands finish, remove the directory
with `rmdir "$TMPDIR"` if it is empty, then run `unset TMPDIR`.

## Build and try a change

```bash
make web-install
make build
make web-demo
```

`make build` embeds the frontend and builds `bin/moneyflow` (`bin/moneyflow.exe` on Windows).
`make web-demo` serves the browser app on a free loopback port against a temporary synthetic
profile and prints its URL.

## Live development

`make dev` runs the browser application with live reload against a synthetic profile:

```bash
make dev
```

It starts two servers on `127.0.0.1` and stops both when you press Ctrl-C:

- **Vite** (port `5173`) serves the frontend and forwards `/api/`, `/openapi.json`,
  `/openapi.yaml`, and `/demo/` to Go.
- **[air](https://github.com/air-verse/air)** (port `8081`) builds and runs the Go backend.

`make dev` refuses to start if either port is in use. If either server exits, `make dev` stops
the other and exits with an error. `air` itself keeps running when the Go process crashes and
rebuilds on the next file change. `scripts/dev.sh` runs both servers; `make dev-backend` and
`make dev-web` run one each. Output logs go to `tmp/logs/backend.log` and `tmp/logs/web.log`.

Open the `Moneyflow web:` URL printed by the Go server, such as
`http://127.0.0.1:5173/p/profile_…/`. Opening `http://127.0.0.1:5173/` shows the profile
selector.

Changes reload as follows:

- **Svelte and TypeScript:** Vite updates the open page in place, usually in under 0.2
  seconds, while preserving page state and pending edits.
- **Go and `profile.sql`:** `air` rebuilds and restarts the backend in about 1 second. The
  open page keeps working: its next mutation receives `token_expired`, fetches a fresh token,
  and succeeds.

The first run seeds a synthetic offline profile named `Local` in `tmp/dev-home`. Seeding
writes into a staging directory and renames it only when seeding succeeds, so a failed or
interrupted run leaves nothing behind and the next run tries again. Edits persist across
restarts. Stop `make dev` and run `make dev-reset` to delete `tmp/dev-home` so the next
`make dev` seeds a fresh profile. Run `make dev-reset` after changing `profile.sql` because
the dev profile keeps the schema it was created with. If `tmp/dev-home` holds no profile named
`Local`, run `make dev-reset`.

Without `PROFILE`, `make dev` never opens `~/.moneyflow`. To work against one of your own
profiles (such as a Monarch profile), pass `PROFILE` on the Make command line:

```bash
make dev PROFILE=Monarch
```

This opens the named profile from `MONEYFLOW_HOME` if set, or from `~/.moneyflow` otherwise,
without seeding `tmp/dev-home`. Before starting, `make dev` warns that edits save to that real
profile and committing provider edits writes them to the provider. If no profile matches that
name, the Go server lists the existing profiles and exits without creating one; stop
`make dev` and rerun with one of the listed names.

To run several worktrees at once, assign distinct ports to each:

```bash
make dev DEV_WEB_PORT=5174 DEV_BACKEND_PORT=8082
```

The two ports must differ; `make dev` refuses to start if they match.

The Go backend runs with `--external-url` set to the Vite URL so mutation origin checks accept
Vite as the canonical origin, and Vite forwards the browser's `Origin` header unchanged. Only
the Vite dev server fills `index.html` placeholders; production builds keep placeholders for
the Go server, and `make web-embed` rejects any build missing them. Because Vite dev pages
carry no Content Security Policy (CSP), check CSP-sensitive changes with `make web-demo`.

Limits of `make dev`:

- Only the root base path `/` works. See `web/tests/base-path.spec.ts` for custom base paths.
- Because `tmp/dev-home` already holds the seeded `Local` profile, empty-home first-run
  onboarding does not appear. Adding a profile from the selector still works and saves into
  `tmp/dev-home`.
- The Windows configuration in `.air.toml` is untested.

## Verify behavior

Write a failing behavior test before changing application code, using synthetic fixtures only.
Installer tests use the PowerShell version pinned by `mise.toml`.

| Command | When to run | What it checks |
| --- | --- | --- |
| `make verify-go` | Before every commit | Go formatting, tests, MCP, storage and provider gates, `vet`, and `lint` |
| `make test-race` | Before every commit | All Go tests under the race detector |
| `git diff --check` | Before every commit | Whitespace errors and conflict markers |
| `make verify-web` | Browser, API, embedded-asset, or cross-interface changes | Generated API client, types, formatting, lint, unit tests, dependency audit, embedded assets, and Playwright E2E suite |
| `make docs-check` | Documentation changes | Markdown lint, arrow-list check, website build, and built-site checks; see [Maintaining the documentation](https://github.com/wesm/moneyflow/blob/main/docs/README.md) |

See [Test the browser UI](ui-testing.md) for the Playwright browser suite, the UI harness that
probes synthetic editing workflows and fuzzes service histories, and chart contracts.

Install the pinned Playwright browsers once before running browser tests:

```bash
bun run --cwd web playwright install --with-deps chromium firefox webkit
```

For Amazon changes, also run:

```bash
make test-amazon
make test-amazon-e2e
```

These suites cover imports, repeat imports, local edits, matching, product search, and
browser import flows using synthetic data and local services, never a real Amazon or bank
account.

If host load makes a performance gate unreliable, rerun correctness checks with
`MONEYFLOW_SKIP_PERF=1` and disclose the exact timing check that failed or was skipped. Never
relax a threshold just to make a build pass.

## Work with generated files

Run `make web-generate` after changing the HTTP API contract and review the generated diff.
`make web-embed` builds ignored frontend assets in `internal/web/dist` for Go embedding. Never
commit `internal/web/dist` or generated browser screenshots.

## Send a change

Follow [AGENTS.md](https://github.com/wesm/moneyflow/blob/main/AGENTS.md) for repository
rules and [Contribute to Moneyflow](contributing.md) for bug reports and PR scope. Use
[Releases](releases.md) for packaging; building a release locally does not publish anything.
