# Command reference

Every Moneyflow subcommand and flag. Run `moneyflow --help` or `moneyflow <command> --help` to
check the exact options in your installed binary. Bare `moneyflow` prints help.

## Profiles and data directory

Profiles live in `~/.moneyflow` unless `MONEYFLOW_HOME` names another directory. Moneyflow
refuses a directory containing Python Moneyflow files; see
[Moving from Python to Go](../getting-started/transition.md) and
[Profiles, storage, and refresh](../config/caching.md).

Commands accepting `--profile NAME_OR_ID` match a profile's ID or unique display name:

- If no profile matches, the command fails with `no profile named "NAME".` and lists existing
  profiles.
- If several profiles share a name, the command lists them with their IDs and asks you to pass
  an ID.
- Without `--profile`, `moneyflow web` opens the profile selector. Other commands use the sole
  profile when only one exists and fail when several exist.

Amazon and bank CSV import commands create a new profile when given an unused name. Provider
connect commands do not create arbitrary named profiles (use **Add profile** in `moneyflow web`
for that); in an empty catalog, a connect command creates one profile named after the provider.

Never pass secrets in command flags. Monarch and YNAB setup prompt with masked input on an
interactive terminal; SimpleFIN also accepts a setup token or Access URL on standard input when
stdin is not a terminal.

## Command summary

| Command | Purpose | Guide |
| --- | --- | --- |
| `moneyflow web` | Serve the browser application | [Web](../guide/web.md), [Paths and web access](../config/advanced.md) |
| `moneyflow mcp` | Serve one profile over MCP | [MCP](../guide/mcp.md) |
| `moneyflow mcp token reveal` | Print the profile's HTTP bearer token | [Authenticated HTTP](../guide/mcp.md#authenticated-http) |
| `moneyflow mcp token rotate` | Rotate and print the profile's HTTP bearer token | [Authenticated HTTP](../guide/mcp.md#authenticated-http) |
| `moneyflow profile export` | Export a profile to a new unencrypted JSONL file | [JSONL transfer](../getting-started/transition.md#transfer-a-go-profile-with-jsonl) |
| `moneyflow profile import` | Import a JSONL file into a new profile (no credentials) | [JSONL transfer](../getting-started/transition.md#transfer-a-go-profile-with-jsonl) |
| `moneyflow profile rename` | Rename a profile in place | [Rename a profile](../config/caching.md#rename-a-profile) |
| `moneyflow provider connect monarch` | Connect and import a Monarch profile | [Monarch](../guide/monarch.md) |
| `moneyflow provider connect ynab` | Connect and import a YNAB profile | [YNAB](../guide/ynab.md) |
| `moneyflow provider connect simplefin` | Connect experimental SimpleFIN (edits stay local) | [SimpleFIN CLI](../guide/simplefin-cli.md) |
| `moneyflow provider disconnect monarch` | Remove the local Monarch session | [Monarch](../guide/monarch.md#troubleshooting) |
| `moneyflow provider disconnect ynab` | Remove the local YNAB credential vault | [YNAB](../guide/ynab.md#troubleshooting) |
| `moneyflow provider import amazon DIRECTORY` | Import Amazon order-history CSV files | [Amazon](../guide/amazon-mode.md) |
| `moneyflow provider import list` | List bank CSV mappings | [Bank CSV](../guide/bank-csv.md) |
| `moneyflow provider import institution MAPPING FILE_OR_DIRECTORY` | Import bank CSV exports into a local CSV profile | [Bank CSV](../guide/bank-csv.md) |
| `moneyflow openapi` | Output the HTTP API OpenAPI contract | |
| `moneyflow version` | Print version, commit, and build date | |
| `moneyflow completion SHELL` | Generate shell completions (`bash`, `fish`, `powershell`, `zsh`) | |

## Interfaces

### `moneyflow web`

| Flag | Default | Meaning |
| --- | --- | --- |
| `--profile NAME_OR_ID` | none | Open this profile directly instead of the selector |
| `--demo` | `false` | Serve a temporary synthetic profile (mutually exclusive with `--profile`) |
| `--listen HOST:PORT` | `127.0.0.1:8080` | Explicit listen address |
| `--open` | `true` | Open the URL in your default browser (`--open=false` to skip) |
| `--base-path PATH` | `/` | URL mount path |
| `--external-url URL` | none | Canonical browser URL through a trusted reverse proxy |

Without `--listen` or `--external-url`, `--demo` picks a free `127.0.0.1` port, and a normal
start falls back to a free port when 8080 is busy (printing a notice). Binding a non-loopback
`--listen` address prints
`Warning: serving unauthenticated financial data on a non-loopback address.` See
[Paths and web access](../config/advanced.md) before serving over a network.

### `moneyflow mcp`

| Flag | Default | Meaning |
| --- | --- | --- |
| `--profile NAME_OR_ID` | none | Profile to serve |
| `--transport MODE` | `stdio` | `stdio` or `streamable-http` |
| `--allow-write` | `false` | Register staged editing, commit, and recovery tools |
| `--unlock` | `false` | Unlock the YNAB vault via the controlling terminal (does not imply `--allow-write`) |
| `--listen HOST:PORT` | `127.0.0.1:8081` | Loopback HTTP listen address |
| `--base-path PATH` | `/mcp/` | Exact HTTP endpoint path |
| `--external-url URL` | none | Canonical URL through a trusted reverse proxy |

Passing `--listen`, `--base-path`, or `--external-url` with `--transport stdio` fails with
`HTTP flags require --transport streamable-http`. The HTTP listener must bind a loopback
address.

`moneyflow mcp token reveal` and `moneyflow mcp token rotate` accept `--profile NAME_OR_ID`.
Rotation takes effect on the next HTTP request.

## Profile commands

| Command | Required flags |
| --- | --- |
| `moneyflow profile export` | `--profile NAME_OR_ID`, `--output FILE` (new JSONL file in an existing directory) |
| `moneyflow profile import` | `--input FILE` (Moneyflow profile JSONL file), `--name NAME` (new display name) |
| `moneyflow profile rename` | `--profile NAME_OR_ID`, `--name NAME` (new display name) |

Example:

```bash
moneyflow profile rename --profile Monarch --name "Example Budget"
```

- `profile export` takes an exclusive profile lock, so it refuses while any `moneyflow web` or
  `moneyflow mcp` process has the profile open. It also refuses with active edits
  (`commit or undo active edits first`), an unfinished provider write batch
  (`finish or reconcile the provider write batch first`), or an active provider lease.
- `profile rename` takes a shared profile lock and an exclusive catalog lock. Running
  `moneyflow web` and `moneyflow mcp` processes keep working; rename fails as busy only while
  another process modifies the catalog or holds an exclusive profile lock (import, export, or
  recovery).

## Provider commands

| Command | Flags |
| --- | --- |
| `provider connect monarch` | `--profile NAME_OR_ID`, `--currency CODE`, `--scale N` (0–9), `--mtd` (import from 1st of current month into a pristine profile) |
| `provider connect ynab` | `--profile NAME_OR_ID` |
| `provider connect simplefin` | `--profile NAME_OR_ID`, `--currency CODE`, `--scale N` (0–9) |
| `provider disconnect monarch` | `--profile NAME_OR_ID` |
| `provider disconnect ynab` | `--profile NAME_OR_ID` |
| `provider import amazon DIRECTORY` | `--profile NAME_OR_ID` (creates profile if absent), `--currency CODE`, `--scale N` (0–9), `--clone-taxonomy-from NAME_OR_ID` (copy categories/groups on creation) |
| `provider import list` | None; prints mappings such as `chase_credit  Chase credit-card exports (USD, 2 decimal places)` |
| `provider import institution MAPPING FILE_OR_DIRECTORY` | `--profile NAME_OR_ID` (required; unused name creates a CSV profile), `--account LABEL` (default `Chase Credit Card`), `--force` (reparse unchanged files without overwriting local edits) |

Without `--scale`, Moneyflow uses the currency's ISO 4217 decimal places (2 for USD, 0 for
JPY). `--scale` requires `--currency`. Connected SimpleFIN profiles keep their saved scale on
reconnect.

When stdin is not a terminal, `provider connect simplefin` requires `--currency`; omitting it
fails with `provide --currency with standard input`.

## Utility commands

| Command | Flags and output |
| --- | --- |
| `moneyflow openapi` | `--format yaml` (default) or `json` |
| `moneyflow version` | None; prints `moneyflow VERSION (commit COMMIT, built TIME)` |
| `moneyflow completion SHELL` | `bash`, `fish`, `powershell`, or `zsh`; run `--help` on the shell subcommand for setup |

Every command prints errors to standard error and exits with status 1 on failure. Legacy Python
Moneyflow commands do not work with this binary.
