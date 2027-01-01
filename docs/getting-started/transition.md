# Moving from Python to Go

Go Moneyflow replaces the Python application. Two things change right away: the Go version has
no terminal app (TUI), and it cannot open Python profiles directly.

- **No terminal app:** Use the [browser app](../guide/web.md) (`moneyflow web`) instead. The
  keys you know still work, including `g`, `m`, `c`, `h`, `x`, `u`, `w`, `/` and Space, and it
  adds charts. Press `?` for the full list. Connecting accounts, importing files, and moving
  profiles still work from the command line.
- **Python stays on PyPI:** If you need the terminal app, the Python version stays available on
  PyPI at its last release, `0.11.1`.
- **Fresh profiles in Go:** Start new profiles in Go and fill them from your providers and
  source files. Your Python data stays untouched where you left it.

## What carries over

| Your Python data | In Go |
| --- | --- |
| Monarch and YNAB transactions, and edits already sent to them | Return when you reconnect the provider |
| Amazon order history | Returns when you reimport the original CSV files |
| Chase bank CSV transactions | Return when you reimport the original CSV files |
| SimpleFIN transactions | Return when you reconnect; available history may differ |
| Local-only edits (Amazon and CSV merchant names, categories, hidden rows, deletions) | Do not carry over; reapply them in Go |
| Unsent Python edits | Do not carry over |
| Python `config.yaml` themes, category YAML, and default-provider settings | Not read by Go |

## Before you switch

1. Stop Python Moneyflow and back up its whole data directory.
2. Commit any Python edits you want sent to Monarch or YNAB so they return when you reconnect.
3. Record or [export](../guide/export.md) any local-only changes you want to reapply.
4. Locate your original Amazon and Chase bank CSV files for reimporting.

## Move Python data out of `~/.moneyflow`

Both Python and Go default to `~/.moneyflow` (or `MONEYFLOW_HOME`), and they cannot share it.
Go refuses any directory containing a top-level `accounts.json`, `config.yaml`,
`credentials.enc`, `merchants.json`, or `moneyflow.log`. It stops before changing anything and
prints the directory path and move command.

1. Stop every Moneyflow process, Python and Go.
2. Move the Python folder aside:

   ```bash
   mv ~/.moneyflow ~/.moneyflow-python
   ```

3. If you tested an earlier Go build that stored profiles in `~/.moneyflow/v2`, move them to
   `~/.moneyflow`:

   ```bash
   mv ~/.moneyflow-python/v2 ~/.moneyflow
   ```

   Those earlier builds named every profile "Moneyflow".
   [Rename it](../config/caching.md#rename-a-profile) if you want:

   ```bash
   moneyflow profile rename --profile Moneyflow --name Monarch
   ```

Keep `~/.moneyflow-python` until you finish verifying your Go profiles.

## Rebuild your profiles

1. Run `moneyflow web` and choose **Add profile**.
2. Reconnect [Monarch](../guide/monarch.md), [YNAB](../guide/ynab.md), or
   [SimpleFIN](../guide/simplefin.md).
3. Reimport your [Amazon CSV files](../guide/amazon-mode.md) and
   [Chase CSV files](../guide/bank-csv.md).
4. Compare dates, totals, categories, hidden rows, and Amazon matches against your Python data.

## Check which binary your shell runs

Both versions use the command name `moneyflow`. Run `command -v moneyflow` on Linux or macOS,
or `Get-Command moneyflow` in PowerShell, to see which one comes first on your `PATH`. Run
`moneyflow version` to confirm the Go binary.

Go uses subcommands: `moneyflow web`, `moneyflow mcp`, `moneyflow profile`, and
`moneyflow provider`. Python commands such as `moneyflow --demo`, `moneyflow amazon`, and
`moneyflow simplefin` do not exist in Go. Use `moneyflow web --demo` and the
[Command reference](../reference/cli.md).

## Transfer a Go profile with JSONL

Use JSONL (JSON Lines, one JSON record per line) transfer to copy a Go profile to another
machine, move it to another data folder, or carry it across releases that cannot open the older
database format.

1. Commit or undo all pending edits. Finish or reconcile any unfinished provider write.
2. Close every Moneyflow process using the profile (browser server and MCP servers).
3. Export using a binary that can open the source profile:

   ```bash
   moneyflow profile export --profile "Example Profile" --output profile.jsonl
   ```

4. Import using the destination binary:

   ```bash
   moneyflow profile import --input profile.jsonl --name "Imported Profile"
   ```

5. Compare the printed record counts and per-currency totals. Open the new profile and check
   categories, hidden rows, and Amazon matches.
6. Reconnect providers in the new profile. Keep the source profile and JSONL file until you
   finish checking the result.

To move between two data directories, set `MONEYFLOW_HOME` separately for the export and import
commands. Import always assigns a new profile ID and refuses a display name already in use. It
verifies counts and totals before publishing the profile. Other profile commands wait while an
import runs; if one reports the catalog is busy, retry after the import finishes.

The export file holds **unencrypted financial data**, including notes and provider record IDs.
Never attach it to public issues. Export creates the file readable only by you and refuses to
overwrite an existing file. The parent directory must already exist, and its permissions stay as
they are. On filesystems that cannot create the file without replacing an existing one, export
fails and deletes its temporary file.

**Transferred:** committed edits, retired and merged entities, deletion records, provider
identities, YNAB split details and write restrictions, Amazon import data and local edits, and
bank CSV source identities, local overrides, latest file records, and file-to-row links. Future
CSV reimports reconcile against the transferred state.

**Not transferred:** credentials, tokens, undo and redo history, write batches, scheduler state,
and past import logs. Export reports how many inactive redo steps it omitted without changing
the source profile. Import adds any missing system categories and reports the count separately.

Amazon's category hierarchy transfers, but its link to a taxonomy-source profile does not. Set
that link again in the destination catalog if needed.

**Limits:** 512 MiB per file, 1 MiB per record, and 1,000,000 records total. That record count
includes accounts, categories, provider metadata, Amazon items, and CSV source and file
records, not just transactions. Profiles past these limits cannot be exported; Moneyflow does
not split or truncate them. Import rejects unknown fields or versions, incomplete files,
duplicate records, invalid references, and inconsistent amounts.

## When a release cannot open a profile

Each Go release uses one current database schema and refuses profiles it cannot read. It never
migrates a database in place. Choose **Start fresh** to create a separate profile while keeping
the old files, or export the profile with the older binary and import it with the new one. See
[The profile schema is incompatible](../reference/troubleshooting.md#the-profile-schema-is-incompatible).

Export before upgrading: a newer binary cannot export an older schema it does not read. Keep a
backup and the older binary. Never delete database, WAL, or SHM files while Moneyflow is
running.
