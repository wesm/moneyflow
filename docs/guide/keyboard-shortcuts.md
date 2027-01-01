# Keyboard shortcuts

Navigate, filter, edit, review, and export in the browser without touching the mouse. Press `?`
at any time to view the shortcut list for the current screen. When a shortcut is unavailable
(for example, because a provider does not allow that edit), pressing the key explains why.

## Main view

| Key | Action | Mouse or touch alternative |
| --- | --- | --- |
| `↑` / `k`, `↓` / `j` | Move up or down one row | Click a row |
| Page Up / Page Down | Move one visible page of rows | Scroll the table |
| Home or `T` | First row | |
| End or `B` | Last row | |
| `g` | Cycle Merchant, Category, Group, Account, Time; inside a drill-down, break down by another dimension | **Break down by** in the command bar |
| `1`–`5` | Group by Merchant, Category, Group, Account, or Time | **Explore** entries in the sidebar |
| `A` | Group by account and leave any drill-down | **Accounts** in the sidebar |
| `d` | Show all transactions | **All transactions** in the sidebar |
| Enter | Open the selected group, or view details for a transaction row | Double-click a group (tap on a phone) |
| Esc | Go back one step ([Esc order](navigation.md#go-back-with-esc)) | Click an earlier breadcrumb |
| `t` | Group or break down by time; inside a time view, cycle Year, Month, Day ([details](navigation.md#group-by-time)) | **Time** in the sidebar |
| `p` | Choose a day, month, year, custom range, or all time ([period chooser](navigation.md#choose-a-date-period)) | Click the period label |
| `←` / `→` | Previous or next period, or the period adjacent to a time drill-down | **‹** and **›** in the command bar |
| `a` | Clear the period and any time drill-down | **All** in the period control |
| `s` | Cycle the sort field | Click a column header |
| `v` | Reverse the sort direction | Click the sorted column header again |
| `/` | [Search](navigation.md#search) | Click the search field |
| `f` | [Filter](filters.md) hidden rows and transfers | Click **Filters** |
| `i` | Show transaction details | Double-click a cell other than Merchant or Category |
| `D` | Find possible [duplicates](editing.md#review-possible-duplicates) | **Duplicates** in the sidebar |
| Space | Select or clear the cursor row | Click the row checkbox |
| Ctrl+A | Select or clear every row in the result | Click the header checkbox |
| `m` | Edit merchant | Pencil button, double-click Merchant cell, or **Merchant** in the selection bar |
| `c` | Change category | Pencil button, double-click Category cell, or **Category** in the selection bar |
| `h` | Hide from reports, or show again | **Hide** in the selection bar |
| `x` | Delete after confirmation (transaction rows only; grouped views show `Open the group to delete its transactions.`) | **Delete** in the selection bar |
| `C` | Manage categories | **Edit categories** in the sidebar |
| `G` | Manage category groups | **Edit groups** in the sidebar |
| `u` | Undo the latest pending edit | |
| `U` | Redo the latest undone edit | |
| `w` | Review and commit pending changes, or open write status | **Review** on the pending-edits card, or **Last write** |
| `E` | Export committed transactions | **Export** in the sidebar |
| `r` | Refresh provider data, or import Amazon files (for Monarch, last 90 days unless [complete history is due](monarch.md#refresh-data)) | **Refresh** (or **Import Amazon orders**) in the sidebar |
| `R` | Refresh complete Monarch history | Tooltip on the sidebar **Refresh** button names it |
| `?` | Show shortcuts for the current view | |

Read [Edit transactions](editing.md) before editing grouped rows: a grouped edit applies to every
transaction in that group inside the current view.

## Charts

Press Tab to move focus into a chart, then use these keys. See [Charts](web.md#charts).

| Chart | Key | Action |
| --- | --- | --- |
| Cash flow | Left / Right, Home / End | Move between columns |
| Cash flow | Enter | Select the column's period |
| Cash flow | Shift+Enter | Extend the current period to that column |
| Where it went | Up / Down, Home / End | Move between bars |
| Where it went | Enter | Drill into the bar's row |
| Where it went | Space | Move the table cursor to the bar's row |
| Daily spending | Arrows, Home / End | Move between days |
| Daily spending | Enter | Select the day |
| Any chart | Esc | Return focus to the table (closes the **Visualizations** drawer on a phone) |

## Dialogs

Most dialogs use Tab, Enter, and Esc. In the export dialog, Enter starts the export unless a
button has focus. Dialogs with their own shortcuts are documented with their workflows:

| Dialog | Where to find its keys |
| --- | --- |
| Period chooser | [Choose a date period](navigation.md#choose-a-date-period) |
| Merchant and category editor | [Editor keys](editing.md#editor-keys) |
| Category and group managers | [Manage categories and groups](editing.md#manage-categories-and-groups) |
| Possible duplicates | [Review possible duplicates](editing.md#review-possible-duplicates) |
| Review pending changes | [Review and commit](editing.md#review-and-commit) |
| Provider write status | [Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write) |

## If a key does nothing

Shortcuts pause while a text input, search field, or dialog has focus. A focused button or link
consumes Enter and Space. Press Esc or click the table, then try again.

Closing the tab preserves pending edits. If a provider write was interrupted, see
[Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write).
