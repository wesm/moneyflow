# Use Moneyflow with an agent

An AI agent can read these docs as Markdown, inspect and stage edits through the MCP server,
and run non-interactive CLI commands. Commits, credentials, and live provider calls stay under
the data owner's control.

## Read the documentation as Markdown

- [`https://moneyflow.dev/llms.txt`](https://moneyflow.dev/llms.txt) lists every page in the
  [llmstxt.org](https://llmstxt.org/) format.
- Every page has a Markdown twin at its source path: `/docs/guide/agents/` is
  `https://moneyflow.dev/docs/guide/agents.md`. Section index pages keep `index.md`: `/docs/`
  is `https://moneyflow.dev/docs/index.md` and `/docs/architecture/` is
  `https://moneyflow.dev/docs/architecture/index.md`.
- The installed binary is authoritative for its own CLI. If a page and
  `moneyflow <command> --help` differ, follow `--help`.

## Connect through MCP

Configure your MCP client with the binary path and one profile's exact display name or ID:

```json
{
  "mcpServers": {
    "moneyflow": {
      "command": "/path/to/moneyflow",
      "args": ["mcp", "--profile", "PROFILE_NAME_OR_ID"]
    }
  }
}
```

One MCP server serves one existing profile. It never creates profiles, runs provider
onboarding, or imports Amazon files; do those in the browser or from the command line.

By default the server is read-only: 18 tools and five `moneyflow://` resources. Pass
`--allow-write` to add the 16 editing, undo/redo, commit, and write-recovery tools (34 tools
total). Every edit follows separate steps:

| Step | Tools | Effect |
| --- | --- | --- |
| Read | `search_transactions`, `get_transactions`, `get_insights`, `get_categories`, `review_changes`, and other read tools | None |
| Preview | An editing tool with `dry_run: true` | None; returns a bounded preview |
| Stage | The same tool without `dry_run`, plus `undo_changes` and `redo_changes` | Updates the pending journal with a revision check |
| Commit | `commit_changes` with `reviewed_revision` | Saves locally; starts a provider write batch for Monarch or YNAB |

Two read-mode tools still modify the local profile without `--allow-write`: `refresh_data`
imports data from the provider, and `confirm_refresh_deletions` removes local rows the provider
no longer lists. `export_transactions` creates a file in the profile's `exports/` directory.

See [MCP server](mcp.md) for the full tool list, [chart insights](mcp.md#chart-insights),
[server-side export](mcp.md#server-side-export), [refresh](mcp.md#refresh-provider-data), and
[limits](mcp.md#limits). YNAB profiles open offline by default; to refresh or commit YNAB, the
owner must start the [authenticated HTTP server](mcp.md#authenticated-http) with `--unlock` in
a terminal, enter the vault password, and provide the endpoint and bearer token.

## Scriptable CLI commands

These commands never prompt for interactive input. They print errors to standard error and exit
with status 1 on failure.

| Command | Purpose |
| --- | --- |
| `moneyflow --help`, `moneyflow <command> --help` | Show commands and flags |
| `moneyflow version` | Print version, commit, and build date |
| `moneyflow openapi --format json` | Print the HTTP API contract (default `yaml`) |
| `moneyflow provider import list` | List bank CSV mappings (such as `chase_credit`) |
| `moneyflow provider import institution chase_credit PATH --profile NAME` | Import Chase CSV files into a CSV profile (creates one if unused); see [Bank CSV](bank-csv.md) |
| `moneyflow provider import amazon DIRECTORY --profile NAME --currency USD` | Import Amazon order-history CSVs; see [Amazon purchases](amazon-mode.md) |
| `moneyflow profile export --profile NAME_OR_ID --output FILE` | Export a profile to a new JSONL file |
| `moneyflow profile import --input FILE --name NAME` | Create a new profile from a JSONL file |
| `moneyflow profile rename --profile NAME_OR_ID --name NAME` | [Rename a profile](../config/caching.md#rename-a-profile) in place |
| `moneyflow mcp --profile NAME_OR_ID` | Serve MCP over stdio |
| `moneyflow web --demo --open=false` | Serve synthetic demo data and print its URL |

A new Amazon profile prompts for a currency unless you pass `--currency`. Scale defaults to the
currency's ISO 4217 decimal places unless you pass `--scale`. Existing profiles keep their saved
currency and scale.

There is no dedicated list-profiles command. Passing a nonexistent name prints an error listing
the catalog's profiles, such as `no profile named "Unknown". Profiles: Example CSV, Example Copy`.

See [Transfer a Go profile with JSONL](../getting-started/transition.md#transfer-a-go-profile-with-jsonl)
for JSONL preconditions, limits, and exclusions.

These commands require a person at an interactive terminal:

- `moneyflow provider connect` prompts for credentials with masked input.
- `moneyflow mcp --unlock` prompts for the YNAB vault password on the controlling terminal.
- `moneyflow mcp token reveal` and `moneyflow mcp token rotate` output a bearer token.

## Rules for agents

- **Commit only after human review.** Preview with `dry_run: true`, stage the change, show
  `review_changes`, and call `commit_changes` with that `reviewed_revision` only after explicit
  approval. Monarch and YNAB commits write to remote accounts.
- **Read again on `revision_conflict`.** Never blindly resend an edit or hide toggle.
- **Never handle secrets.** Do not run `provider connect`, pass passwords or tokens in tool
  arguments or flags, or copy bearer tokens into transcripts.
- **Never touch live providers unasked.** Do not call `refresh_data`, `commit_changes`, or
  write-recovery tools against a Monarch, YNAB, or SimpleFIN profile without explicit direction.
- **Never touch Python profile folders or profile internals.** Do not set `MONEYFLOW_HOME` to
  `~/.moneyflow-python` or edit files inside a profile directory directly. See
  [Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).
- **Treat exports as private.** JSONL profile files and transaction exports contain unencrypted
  financial data. Never attach them to issues, commits, or chat.

## Test with synthetic data

For browser experiments, start the temporary demo (about 2,000 made-up transactions; deleted on
exit):

```bash
moneyflow web --demo --open=false
```

The command prints `Moneyflow web: http://127.0.0.1:PORT/p/PROFILE_ID/` on a free port. Stop
the server when finished.

MCP has no `--demo` flag. Create a private temporary catalog under your home directory (not
under a group- or world-writable directory such as `/tmp`) and import a synthetic CSV:

```bash
umask 077
export MONEYFLOW_HOME="$(mktemp -d "$HOME/moneyflow-agent.XXXXXX")"
mkdir "$MONEYFLOW_HOME/csv"
printf 'Transaction Date,Description,Amount,Category,Memo\n09/01/2026,EXAMPLE MERCHANT,-12.34,Groceries,\n' \
  > "$MONEYFLOW_HOME/csv/Chase_example.csv"
moneyflow provider import institution chase_credit "$MONEYFLOW_HOME/csv" --profile "Example CSV"
moneyflow mcp --profile "Example CSV" --allow-write
```

CSV profiles commit locally and never contact a bank. Delete the temporary directory when done.

## Contribute to Moneyflow

Coding agents working in this repository follow
[AGENTS.md](https://github.com/wesm/moneyflow/blob/main/AGENTS.md) and
[Develop Moneyflow](../development/developing.md). To run Moneyflow inside another Go program,
see [Embedding Moneyflow](../development/embedding.md) or run `go doc github.com/wesm/moneyflow`.
