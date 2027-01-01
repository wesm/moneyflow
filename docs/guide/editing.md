# Edit transactions

Rename merchants, reassign categories, hide rows from reports, and delete duplicates one row or
hundreds of rows at a time. Every edit stages as a pending change until you review and commit
it, so you can undo anything first. Pending edits, undo history, and redo history survive a
restart.

Amazon, bank CSV, and SimpleFIN commits update your local profile only. Monarch and YNAB
commits write back to the provider.

## Select transactions to edit

Without a selection, an edit targets the cursor row: one transaction in a transaction list, or
every transaction in a group in a grouped view. To edit multiple rows together, select them
first:

| Action | Key | Mouse or touch |
| --- | --- | --- |
| Select or clear the cursor row | Space | Click or tap the row checkbox |
| Select or clear all rows in the result | Ctrl+A | Click the header checkbox |
| Clear the selection | Esc | Click **Clear** |

When rows are selected, the selection bar offers **Merchant**, **Category**, **Hide**, and
**Delete**. On a phone, open a row's ⋯ menu to edit that row.

### What an edit affects

Merchant and category edits change only the transactions in your current view:

- Editing a merchant group while viewing one year or month leaves other periods untouched.
- Editing one transaction inside a merchant changes only that transaction.
- To rename a merchant everywhere across all periods, filters, and currencies, choose
  **Whole merchant** in the [merchant editor](#open-the-editor).

## Stage an edit

| Edit | Key | Mouse or touch |
| --- | --- | --- |
| Rename merchant | `m` | Double-click the Merchant cell, click its pencil button, or click **Merchant** |
| Change category | `c` | Double-click the Category cell, click its pencil button, or click **Category** |
| Hide from reports, or show again | `h` | Click **Hide** in the selection bar |
| Delete | `x` | Click **Delete** in the selection bar |
| Undo / redo | `u` / `U` | |

- Deleting (`x`) asks for confirmation and works only in a transaction list. In a grouped view,
  open the group first.
- Hiding (`h`) a mix of hidden and visible transactions hides the visible ones. If every target
  is hidden, `h` shows them again. If every target already has a pending hide or show edit, `h`
  cancels that pending edit.
- When an action cannot run, Moneyflow displays the reason, such as `No pending edit to undo.`

Provider rules control which edits are allowed. See [Monarch](monarch.md), [YNAB](ynab.md),
[Amazon](amazon-mode.md), [Bank CSV](bank-csv.md), and [SimpleFIN](simplefin.md).

Totals and charts show committed values until you commit. Rows with pending edits show a marker,
and transaction rows display their pending new values. For Monarch and YNAB, totals update once
the provider write finishes.

## Open the editor

Press `m` or `c`, double-click a Merchant or Category cell, click its pencil button, or click
**Merchant** or **Category** in the selection bar.

### Change a category

The category list opens immediately. When editing one transaction or one category, the current
category is marked and highlighted. Type to filter the list, then press Enter or click a
category to stage the change. To add a new category (on profiles that manage categories
locally), choose `Create "…"` and pick its parent group.

### Rename a merchant

Type any merchant name. Matching existing names appear as suggestions; move to one with Down or
Up, or click it. Before staging, the editor displays the exact count of affected transactions.

Choose one of two scopes:

- **These transactions:** changes only the targeted rows in the current view.
- **Whole merchant:** renames the merchant across all periods, filters, and currencies. This
  option is available only when nothing is selected and the cursor is on a merchant row or
  inside a merchant drill-down. The editor reports how many affected transactions lie outside
  the current view.

If the new name matches another merchant, the editor indicates it **Merges into** that
merchant. Changing only capitalization on the same merchant is not a merge.

Monarch can contain two merchants whose names differ only in capitalization. Moneyflow marks
one with a short suffix such as `Example Merchant · a1b2`. Moneyflow cannot merge those two or
reassign transactions into either one because Monarch addresses merchants by name. Combine them
in Monarch first, then refresh.

### Editor keys

| Key | Action |
| --- | --- |
| Type | Filter the list |
| Down / Up | Move through choices |
| Enter | Stage the edit using the highlighted choice (if any) |
| `Ctrl+Enter` / `Cmd+Enter` | Same as Enter |
| Tab | Move to the next control (does not change merchant scope) |
| Esc | Close the dropdown list after typing, or close the editor |

Choose the merchant scope before pressing Enter in the name field (Enter on the scope control
also stages the edit). When creating a new category, Enter opens the group list, `Ctrl+Enter`
stages the edit, and Esc returns to the name field.

If you submit before the name list finishes loading, the editor stages the change once names
arrive unless you alter the name or scope first. Categories must come from the loaded list.

## Undo, redo, and rapid edits

Press `u` to undo the latest pending edit and `U` to redo it. The status line confirms hides,
deletes, undos, and redos, such as `Hidden 3 transactions · Undo u`.

Rapid keyboard edits such as `h` followed by `u` run in order, each waiting for the previous
one. Dialog edits do not queue: if an earlier edit is still saving, the dialog displays
`Wait for the previous edit to finish, then try again.` and sends nothing.

## Manage categories and groups

Create, rename, move, merge, and delete categories and groups on local, Amazon, bank CSV, and
SimpleFIN profiles. Press `C` (or click **Edit categories**) for categories, and `G` (or click
**Edit groups**) for groups. Monarch and YNAB manage categories in their own apps, so `C` and
`G` tell you to edit them there. **Uncategorized** is protected and cannot be changed. See
[Categories and groups](../categories.md).

Type to filter the list, press Down to enter it, and use these keys (or the toolbar buttons):

| Key | Action |
| --- | --- |
| `n` | New category or group |
| `r` | Rename the highlighted entry |
| `g` | Move the highlighted category to another group |
| `m` | Merge the highlighted entry into another |
| `d` | Delete the highlighted entry |
| Enter | Confirm the step |
| Esc | Cancel the step, then clear the filter, then close |

Each confirmed action stages as one pending edit:

- Merging moves all transactions in a category (or all categories in a group) into the
  destination.
- Deleting a category with transactions, or a group with categories, requires a replacement.
  Pending edits count: a new category referenced by a pending edit also needs a replacement.
- Empty categories and empty groups delete without a replacement.
- Creating or renaming onto an existing name (ignoring case and surrounding spaces) is refused
  with `That label already exists; use merge instead.`

## Review possible duplicates

Find transactions that may have been recorded twice. Press `D` or click **Duplicates** in the
sidebar to scan the current view.

Moneyflow groups committed transactions only when all six fields match: date, signed amount,
currency, scale, account, and merchant name (compared ignoring case, using the provider's
original merchant name when present). There is no date tolerance or fuzzy matching.

A group is a suggestion, not proof. Moneyflow never deletes duplicates automatically. Inspect
the rows, then hide or delete the duplicates you choose. Deletions stage as pending edits until
you commit.

| Key | Action |
| --- | --- |
| `↑` / `k`, `↓` / `j`, Home, End, Page Up, Page Down | Move through rows |
| Space | Select or clear the row |
| `i` or Enter | View transaction details; press again to return |
| `h` | Hide or show the selected rows (or the cursor row) |
| `x` | Delete the selected rows (or the cursor row) after confirmation |
| Esc | Close duplicate review |

## Review and commit

Inspect every pending change before saving it. Press `w` or click **Review** in the sidebar.
The review drawer lists each staged operation with its old and new values and the affected
transactions, newest first.

- Review shows the first 20 transactions of each change; click **Show 400 more** to load more.
- Press Enter to commit, or press Esc (or click **Cancel**) to close without committing.

Commit applies only the exact revision you reviewed. If another process changed the profile in
the meantime, review again. Committing clears redo history.

Amazon, bank CSV, and SimpleFIN commits save locally in one database transaction. Monarch and
YNAB commits start a durable provider write batch and record each provider response as it
arrives, so a restart never loses progress. Edits that cancel out clear without contacting the
provider. The status line tracks progress, such as `Writing to Monarch: 3 of 6…`, and finishes
with `Saved 6 changes to Monarch.`

## Recover an interrupted provider write

If a Monarch or YNAB write stops partway (for example due to a network error, rate limit, or
expired session), editing and refreshing stay blocked until the batch resolves. The browser
opens write status automatically when attention is needed, or press `w` (or click **Status**)
to open it. Press Esc to close it.

| Button | Effect |
| --- | --- |
| **Pause** | Stops future provider requests after in-flight requests finish |
| **Resume** | Continues a paused batch |
| **Check and resume** | Verifies an uncertain Monarch update on its recorded date before continuing |
| **Stop and reconcile** | Discards the remaining unsent edits in this batch and reloads provider data |
| **Confirm reconciliation** | Confirms a provider reload that triggers removal review |
| **Reconnect Monarch** / **Reconnect YNAB** | Signs back in to resume or reconcile |

How recovery behaves:

- **Stop and reconcile** discards remaining edits from the batch and reloads truth from the
  provider. It does not undo changes the provider already accepted. If the reload fails, write
  status shows the error so you can try again.
- **Check and resume** reads an uncertain Monarch transaction on its recorded date without
  downloading your full history or resending finished edits. If the new value is already saved
  at Monarch, Moneyflow records it. If the old value is still there, Moneyflow retries. Any
  other result leaves the batch paused.
- If the background worker stops unexpectedly, the browser displays `Provider write stopped:`
  with the reason and resumes automatically within 2 minutes. The terminal running
  `moneyflow web` logs the cause.
- A write that ends through **Stop and reconcile** reports
  `Provider write stopped. Remaining edits discarded.`
- After a write completes and no edits are pending, press `w` or click **Last write** to reopen
  its summary.

Never resend an uncertain edit blindly: a timeout or warning does not prove the provider
rejected it. Check the [audit log](../config/caching.md#inspect-past-edits) for the recorded
before values, requested changes, and provider answers.
