# Navigate and search

Find where your money goes by grouping transactions, drilling into groups, picking date
periods, and searching. Every action works from the keyboard or with a mouse or touch. See
[Keyboard shortcuts](keyboard-shortcuts.md) for the complete key list.

## Group and drill down

Group transactions to see totals by merchant, category, category group, account, or time. Open
any group to inspect its transactions.

| Task | Key | Mouse or touch |
| --- | --- | --- |
| Cycle Merchant, Category, Group, Account, Time | `g` | |
| Group by one dimension | `1`–`5` | Click **Merchants**, **Categories**, **Groups**, **Accounts**, or **Time** in the sidebar |
| Group by account | `A` | Click **Accounts** in the sidebar |
| Show all transactions | `d` | Click **All transactions** in the sidebar |
| Open the selected group | Enter | Double-click (or tap) the row |
| Go back one step | Esc | Click an earlier breadcrumb to jump back multiple steps |

- Pressing `1`–`5`, `A`, or a sidebar link leaves any drill-down.
- From **All transactions**, `g` returns to the grouped view.
- Inside a group, `g` breaks the group's transactions down by another dimension you have not
  used yet. **Break down by** does the same, and **Transactions** removes the breakdown.

Each group row shows **In** (sum of positive amounts), **Out** (sum of negative amounts), and
**Net** (both combined). Amount sorting and percentages use **Net**. Hidden transactions count
toward row counts but add nothing to amounts. **Share** shows each row's Net as a percentage of
all rows with the same sign.

## Move through results

| Key | Action |
| --- | --- |
| Arrows or `j` / `k` | Move one row |
| Page Up / Page Down | Move one visible page |
| Home or `T` | First row |
| End or `B` | Last row |
| `s` | Cycle the sort field |
| `v` | Reverse the sort direction |

Click a column header to sort by it, and click it again to reverse. Click any row to move the
cursor there. Double-click a group to open it, a Merchant or Category cell to
[edit it](editing.md#open-the-editor), or any other cell to view the transaction's details.

Changing the period, grouping, drill-down, search, or filter resets the cursor to the first
row. After a drill-down, Esc returns to the row you left. Sorting keeps the cursor on its
current row.

Long tables load 200 rows at a time. If you scroll the cursor row off screen, the cursor moves
to the nearest visible row so the next `j` or `k` continues from there.

## Go back with Esc

Each Esc press undoes one step, in this order:

1. Close an open dialog or menu.
2. Clear the row selection.
3. Clear a search applied at this level.
4. Remove the current breakdown.
5. Return to the previous view.

At the top level with nothing left to undo, Esc does nothing. Going back keeps the active
period and filters but does not restore an earlier selection. Clicking an earlier breadcrumb
jumps straight to that level, clears everything Esc would have cleared on the way, and adds one
entry to browser history.

## Choose a date period

Choose a calendar day, month, year, custom range, or all time.

- A calendar period covers the entire day, month, or year, even when it has no transactions.
- Choosing a new period replaces previous date limits and time drill-downs while keeping your
  grouping, search, and other drill-downs.
- Left and Right arrows (or **‹** and **›** in the command bar) move to the previous or next
  period of the same length. They do not apply to custom ranges or all time unless you have
  drilled into a time row.
- `a` (or **All**) clears the period and any time drill-down.
- If you drilled into a time row without setting a period, Left and Right move to the adjacent
  period. If that time drill-down was your only drill-down and you broke it down, changing the
  period turns the breakdown into the top-level grouping.
- **Day**, **Month**, and **Year** in the command bar pick a period of that length containing
  the current period's last day, or your newest transaction if the period contains it.

Click the period label or press `p` to open the period chooser:

| Tab | Key | Choose |
| --- | --- | --- |
| Day | `d` | One calendar day |
| Month | `m` | One calendar month (‹ and › change the year) |
| Year | `y` | One year between your first and newest transaction |
| Custom | `c` | A start day and an end day, then **Apply** |

- Arrow keys move across months and years. In a calendar, Left/Right move by one day and
  Up/Down move by one week.
- Press Enter to apply, `a` or **All time** to clear the period, or Esc to close without
  changes.
- The chooser offers only dates present in the selected currency and never uses your computer's
  clock or offers dates after your newest transaction.
- If a chosen period has no transactions, click **Jump to latest** to move to the matching
  period containing your newest transaction (from a custom range, it jumps to that month).

### Group by time

Press `t` to list periods as rows (at the top level, or as a breakdown inside a drill-down).
Inside a time view, each `t` cycles the unit: year, month, day. Inside a drill-down into one
period, `t` tells you to press Esc first.

Pressing `5` or clicking **Time** chooses a default unit from the active period:

| Period | Rows shown |
| --- | --- |
| A day or month | Days |
| A year | Months |
| All time | Months, or years when transactions span more than 60 months |
| Custom range | Days up to 62 days, months up to 36 months, years beyond |

A unit chosen with `t` stays until you change the period. Days with no transactions are omitted;
months and years with no transactions appear so gaps stay visible across the chosen period.

## Search

Press `/` (or click the search field) to filter by merchant or category name. Search uses a
case-insensitive regular expression and updates results as you type.

- Press Enter (or click outside the field) to apply the search. Press Esc to cancel and restore
  the previous search. Browser Back cancels an unapplied search.
- An invalid regular expression shows an error and cannot be applied.
- Queries longer than 2,048 bytes are rejected.
- If a search request fails (for example, if the server connection drops), the field displays
  `Search failed.` with the reason.

Product names from an [Amazon import](amazon-mode.md#match-bank-charges-to-products) also match
their corresponding bank charges. MCP search works differently: it uses case-insensitive literal
text across merchant, category, notes, and original statement. See
[MCP read tools](mcp.md#read-tools).

To hide or show hidden transactions and transfers, see [Filter transactions](filters.md).

## View transaction details

Press `i` (or Enter on a transaction row, or double-click a non-editable cell) to open full
details for the transaction, including any matched Amazon order. Press Esc to close.
