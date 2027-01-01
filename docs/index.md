# Moneyflow

Moneyflow is a local app for reviewing and cleaning up personal finance transactions. Group
spending, fix merchants and categories in bulk, and review every edit before committing it. Use
it in a browser, from an AI assistant through the Model Context Protocol (MCP), or from the
command line. All three open the same profiles and share the same pending edits.

- Your data stays in a SQLite database on your machine.
- Monarch and YNAB receive edits only after you review and commit them. Amazon, bank CSV, and
  SimpleFIN edits stay local.
- Every amount is stored as an exact integer in the currency's smallest unit, so totals never
  pick up rounding errors.

## Start here

1. [Install Moneyflow](getting-started/installation.md).
2. [Follow the quick start](getting-started/quickstart.md) to try the demo and add your data.
3. Coming from Python Moneyflow? Read [Moving from Python to Go](getting-started/transition.md)
   first.

## Ways to use Moneyflow

| Interface | Command | Guide |
| --- | --- | --- |
| Browser | `moneyflow web` | [Web interface](guide/web.md) |
| Command line | `moneyflow --help` | [Command reference](reference/cli.md) |
| AI assistant | `moneyflow mcp --profile "Example Profile"` | [MCP server](guide/mcp.md) |

## Common tasks

- Connect [Monarch Money](guide/monarch.md), [YNAB](guide/ynab.md), or
  [SimpleFIN](guide/simplefin.md) (experimental).
- Import [Amazon order history](guide/amazon-mode.md) and match bank charges to products.
- Import [Chase credit-card CSV files](guide/bank-csv.md).
- [Navigate and search](guide/navigation.md), [edit transactions](guide/editing.md), or
  [export data](guide/export.md).
- Look up [keyboard shortcuts](guide/keyboard-shortcuts.md) or
  [commands and flags](reference/cli.md).
- [Build and test Moneyflow](development/developing.md) or read the
  [architecture reference](architecture/index.md).

## For AI agents

Read [Use Moneyflow with an agent](guide/agents.md) for MCP setup, scriptable commands, and
safety rules.

Every documentation page has a Markdown copy at its source path. Replace the trailing `/` with
`.md`: `https://moneyflow.dev/docs/guide/web/` is `https://moneyflow.dev/docs/guide/web.md`.
Section index pages keep `index.md`: this page is `https://moneyflow.dev/docs/index.md`, and
`/docs/architecture/` is `/docs/architecture/index.md`.
[`https://moneyflow.dev/llms.txt`](https://moneyflow.dev/llms.txt) lists every page.
