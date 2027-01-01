# Import bank CSV files

Import Chase credit-card CSV exports into a dedicated local Moneyflow profile, then review and
clean up transactions in the browser or through MCP. Every edit commits locally and never
writes to your bank. Reimporting overlapping or corrected CSV files preserves your committed
edits and deletions.

## What stays local

Everything. Moneyflow makes no bank connection, stores no bank credentials, and updates the
profile only when you run the import command again.

## Import your CSV files

Bank CSV profiles are created and updated from the command line. The browser's **Add profile**
screen does not create bank CSV profiles or upload bank CSV files.

1. Confirm available mappings:

   ```bash
   moneyflow provider import list
   ```

2. Import a file or folder into a named CSV profile:

   ```bash
   moneyflow provider import institution chase_credit ./Chase.csv \
     --profile "Card imports" --account "Main card"
   ```

3. Open the profile with the command printed at the end, such as
   `moneyflow web --profile profile_…`, or pick it in `moneyflow web` or pass it to
   `moneyflow mcp --profile`.

`--profile` is required. An unused name creates a new CSV profile; an existing name or ID must
point to a CSV profile (other profile kinds are refused). While creating the profile, the
command holds the catalog lock until the first file saves, so concurrent profile commands may
report busy. Rename the profile anytime with
`moneyflow profile rename --profile "Card imports" --name "Example Card"`.

Reuse the same `--account` label for repeat imports from the same card, and use distinct labels
for different cards. If omitted, `--account` defaults to `Chase Credit Card`. A blank label is
rejected. Labels normalize for identity, so capitalization differences do not split an account.

Passing a directory walks it recursively in sorted path order and imports files matching
`Chase*.csv` without following symlinks. A file passed directly can have any name. Each file
commits independently: if a later file fails, earlier files remain imported and the command
prints their counts before exiting with an error.

## Edit imported transactions

Use the standard [editing workflow](editing.md): `m` for merchant, `c` for category, `h` to
hide/show, `x` to delete, and `w` to review and commit.

## Accepted Chase columns

`chase_credit` is currently the only built-in mapping (custom mappings are not configurable):

| Column | Role |
| --- | --- |
| `Transaction Date` | Date in `MM/DD/YYYY` format |
| `Description` | Merchant name |
| `Amount` | Signed USD amount with two decimal places (expenses are negative) |
| `Category` | Optional; blank becomes **Uncategorized** |
| `Memo` | Optional notes |
| `Post Date`, `Type` | Stored as metadata when present |

Amounts must parse exactly; values requiring rounding are rejected.

## Reimport overlapping or corrected files

Re-run the same import command to bring in newer exports. An unchanged file that previously
imported cleanly does nothing; add `--force` to reparse it without overwriting local edits.

Overlapping exports match a transaction when account, date, signed amount, currency, scale, and
trimmed merchant text all match. Category, notes, and filename do not define identity. Repeated
identical purchases inside one file match by occurrence order (first to first, second to
second). Because Chase CSVs lack bank transaction IDs, Moneyflow cannot distinguish identical
purchases that appear separately across different files; review those cases manually.

When replacing an imported file with a corrected version:

- Rows with matching source identity keep their local IDs. Committed local category overrides
  stay intact; notes and metadata update from the file.
- Changing source merchant, date, amount, or account creates a new identity and transaction.
  Local merchant renames do not alter source identity.
- A removed, unedited row is deleted only when no other imported file still contains it. If it
  reappears later, Moneyflow restores its original ID.
- Removed rows with local merchant/category edits, hidden state, or active pending edits are
  retained, and the summary warns you to check for duplicates instead of guessing which new row
  should inherit those edits.
- Committed deletions stay deleted on reimport.

File identity combines the absolute path, mapping, and normalized account label. Moving or
renaming a file (or importing from a different path on another computer) creates a new file
identity: overlapping rows still match, but the old file's claims remain so the new path cannot
retire rows on the old file's behalf.

Active pending edits stay intact across imports. Reprocessing a file can discard inactive redo
steps; the summary reports the discarded count.

## Errors and limits

A row with an invalid date, merchant, category, or amount is skipped. The summary prints the
file, record number, column, and reason without echoing transaction values. Valid rows in the
same file still import. A file with skipped rows never removes earlier rows and is retried on
the next run even if unchanged.

Missing required headers, duplicate headers, malformed CSV, invalid UTF-8, I/O errors, or
exceeded limits fail the whole file without saving partial state. A valid header with zero data
rows creates an empty CSV profile (or removes unedited rows from a previous clean import of the
same file).

| Limit | Maximum |
| --- | --- |
| Files per run | 256 |
| Data records per run (including skipped rows) | 1,000,000 |
| Columns | 128 |
| Bytes per file | 64 MiB |
| Bytes per run | 512 MiB |
| Bytes per logical CSV record | 1 MiB |
| Bytes per field | 16 KiB |

If Moneyflow refuses your data folder because it contains Python files, see
[Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).

## Move a CSV profile

Use [JSONL profile transfer](../getting-started/transition.md#transfer-a-go-profile-with-jsonl),
not transaction export. JSONL preserves source identities, latest file records, file-to-row
links, local override flags, and deletion records needed by future reimports (it omits
historical import logs). JSONL's 1,000,000-record cap counts these source and file records
alongside transactions.

A Python-to-Go exporter is not built yet. Reimporting original CSV files in Go does not carry
over Python-only edits or deletions; keep your Python data until you finish verifying.
