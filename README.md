# Moneyflow

Moneyflow is a local app for reviewing and cleaning up personal finance transactions. Group
spending by merchant, category, account, or time, fix hundreds of rows at once, and review every
change before committing it. Use it in a browser, from an AI assistant through the Model Context
Protocol (MCP), or from the command line.

Your data stays in a local SQLite database on your machine. Every amount is stored as an exact
integer in the currency's smallest unit, so totals never pick up rounding errors.

- **Docs:** [moneyflow.dev/docs](https://moneyflow.dev/docs/)
- **For agents:** [`moneyflow.dev/llms.txt`](https://moneyflow.dev/llms.txt) lists every page,
  and each page has a Markdown copy such as `https://moneyflow.dev/docs/guide/web.md`.

## Install

On Linux or macOS, download the installer, inspect it, and run it:

```bash
curl -fsSL https://github.com/wesm/moneyflow/releases/latest/download/install.sh -o install.sh
less install.sh
sh install.sh
```

For Windows, manual downloads, checksums, and building from source, see
[Installation](docs/getting-started/installation.md). If you used Python Moneyflow, read
[Moving from Python to Go](docs/getting-started/transition.md) first.

## Try the demo

Run the browser app with about 2,000 made-up transactions:

```bash
moneyflow web --demo
```

The demo needs no account and disappears when you stop the server. While it is open:

1. Press `1` through `5` (or use the sidebar) to group by merchant, category, group, account, or
   time.
2. Press Enter on any group to see its transactions, and Esc to go back.
3. Press `m` to rename a merchant or `c` to change a category. Press Space on several rows first
   to edit them together.
4. Press `w` to review your pending edits, then press Enter to commit them. Press `u` to undo
   any staged edit before committing.

## Connect your data

Run `moneyflow web` and choose **Add profile** to connect an account or import files. The browser
and your AI assistant open the same profiles and share the same pending edits, which survive a
restart.

| Source | What you can do |
| --- | --- |
| [Monarch Money](docs/guide/monarch.md) | Sync posted transactions and write reviewed merchant, category, hide, and delete edits back to Monarch |
| [YNAB](docs/guide/ynab.md) | Sync one budget (plan) and write reviewed payee, category, and delete edits back to YNAB |
| [Amazon](docs/guide/amazon-mode.md) | Import order-history CSV files, categorize purchases locally, and match bank charges to products |
| [Bank CSV](docs/guide/bank-csv.md) | Import Chase credit-card CSV files, reconcile overlapping exports, and keep local edits |
| [SimpleFIN](docs/guide/simplefin.md) | Import bank transactions read-only and edit locally (experimental; live-bank testing pending) |

## Where to go next

- [Quick start](docs/getting-started/quickstart.md): walk through the demo, make an edit, and
  add a profile.
- [Web guide](docs/guide/web.md): charts, period comparisons, themes, and proxy setup.
- [Keyboard shortcuts](docs/guide/keyboard-shortcuts.md): navigate and edit without a mouse.
- [MCP server](docs/guide/mcp.md) and [Using Moneyflow with an agent](docs/guide/agents.md):
  connect an AI assistant safely.
- [Export transactions](docs/guide/export.md): save committed data to Parquet, CSV, or SQLite.
- [Paths and web access](docs/config/advanced.md) and
  [Profiles, storage, and refresh](docs/config/caching.md): data paths, backups, and audit logs.
- [Command reference](docs/reference/cli.md): every command and flag.
- [Security](SECURITY.md): local storage, encryption, and network boundaries.
- [Develop Moneyflow](docs/development/developing.md): build, run with live reload, and test.
- [Maintaining the documentation](docs/README.md): doc structure and build checks.

Moneyflow is MIT-licensed. The website at [moneyflow.dev](https://moneyflow.dev) publishes from
each stable release, so it can lag behind `main`.
