# Export transactions

Export committed transactions to Parquet, CSV, or SQLite for analysis in spreadsheets, Python,
SQL tools, or BI tools. Press `E` or click **Export** in the sidebar.

Exports contain unencrypted financial data and are not restorable profile backups. To back up
your full profile (including pending edits and credentials), see
[Back up a profile](../config/caching.md#back-up-a-profile). To move a profile to another
machine or Moneyflow version, use
[JSONL profile transfer](../getting-started/transition.md#transfer-a-go-profile-with-jsonl).

## Choose a format

| Format | Contents and metadata |
| --- | --- |
| Parquet | Typed columns with embedded file metadata |
| CSV | Exact decimal text and integer minor units, with `#` comment metadata lines |
| SQLite | `transactions` table and `export_metadata` table |

Every format includes `amount`, `amount_minor`, `currency`, and `scale`. In CSV exports, text
values that look like spreadsheet formulas (including provider transaction IDs) are prefixed
with an apostrophe to prevent formula execution. Stored data is unchanged, and numeric money
columns stay plain numbers.

## Choose what to include

- **Full:** exports every committed transaction in the profile.
- **Filtered:** exports committed transactions matching your current search, date period,
  filters, and drill-down.

Pending edits and undone edits are excluded; the export metadata records how many were left
out. If no transactions match, Moneyflow writes no file.

An export reads one profile revision atomically, so concurrent edits cannot mix into the file.
Metadata records the revision, timestamp, scope, date range, provider kinds, and counts. Check
both metadata and rows before sharing an export.

## Download or save the file

In the browser, pick a format and scope, then press Enter (when no button has focus) or click
**Export**. Your browser downloads the unencrypted file directly, and the server deletes its
temporary copy.

MCP clients can also run [server-side exports](mcp.md#server-side-export), which save files to
the profile's `exports/` directory on the server without overwriting existing files.

Exporting never modifies your profile or contacts a provider.
