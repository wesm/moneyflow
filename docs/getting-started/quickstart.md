# Quick start

Try Moneyflow with made-up data, stage and commit an edit, and then connect your own accounts.
[Install Moneyflow](installation.md) first.

## Try the demo

Start the browser app with synthetic data:

```bash
moneyflow web --demo
```

Moneyflow opens your default browser with about 2,000 made-up transactions from January 2024
through October 2026: checking, a rewards card, and savings in USD, plus a EUR travel card.
Recent grocery and coffee charges have raw bank names such as `CORNER GROCERY #1182` so you can
practice cleaning them up. Demo data disappears when you stop the server.

| Task | Key | Mouse or touch |
| --- | --- | --- |
| Change the grouping | `g` or `1`–`5` | Click an **Explore** entry in the sidebar |
| Open a group | Enter | Double-click (or tap) the row |
| Go back | Esc | Click an earlier breadcrumb |
| Choose a date period | `p` | Click the period label |
| Search | `/` | Click the search field |
| Show all shortcuts | `?` | |

## Stage, review, and commit an edit

Every edit waits in a pending list until you review and commit it.

1. Move to a row and press `m` to rename its merchant or `c` to change its category. You can
   also double-click the Merchant or Category cell. Press Space on several rows first to edit
   them together.
2. Check the affected transaction count and preview, then press Enter to stage the edit.
3. Press `w` (or click **Review** in the sidebar) to inspect pending changes.
4. Press Enter to commit when the preview looks right.

Press `u` to undo the latest pending edit and `U` to redo it. Pending edits survive a restart.
Monarch and YNAB commits write back to the provider; Amazon, bank CSV, and SimpleFIN commits
stay local. See [Edit transactions](../guide/editing.md) for write status and recovery.

## Add your own data

If you used Python Moneyflow, read [Moving from Python to Go](transition.md) first. Do not point
Go Moneyflow at your Python profile folder.

1. Run `moneyflow web`.
2. Choose **Add profile**, pick a source, and name the profile.
3. Follow your source's guide: [Monarch](../guide/monarch.md), [YNAB](../guide/ynab.md),
   [Amazon](../guide/amazon-mode.md), or [SimpleFIN](../guide/simplefin.md).

For [Chase credit-card CSV files](../guide/bank-csv.md), create the profile with the command-line
importer first, then open it in `moneyflow web`.

## Open a specific profile

Bypass the profile selector by passing a unique display name or profile ID:

```bash
moneyflow web --profile "Example Profile"
```

## Next steps

- [Web interface](../guide/web.md): charts, period comparisons, themes, and proxy access.
- [Keyboard shortcuts](../guide/keyboard-shortcuts.md): every shortcut for tables, charts, and
  dialogs.
- [MCP server](../guide/mcp.md): connect an AI assistant to read and stage edits.
