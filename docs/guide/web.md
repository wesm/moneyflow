# Web interface

`moneyflow web` runs Moneyflow in your browser with spending charts, an exact transaction
table, full keyboard shortcuts, and mouse or touch controls. It opens the same profiles and
shares the same pending edits as the [MCP server](mcp.md) and the command line.

## Start the browser app

```bash
moneyflow web                              # open the profile selector
moneyflow web --demo                       # start with temporary made-up data
moneyflow web --profile "Example Profile"  # open one saved profile directly
```

Moneyflow prints its address, such as `Moneyflow web: http://127.0.0.1:8080/`, and opens your
default browser. Pass `--open=false` to print the URL without opening a tab.

- Saved profiles bind `127.0.0.1:8080` so bookmarks and browser settings keep working. If port
  8080 is busy, Moneyflow prints a notice and picks a free `127.0.0.1` port; browser settings
  such as the theme start at their defaults on that port.
- `--demo` always picks a free port.
- `--external-url` keeps `127.0.0.1:8080` so a reverse proxy has a fixed target, and fails if
  that port is busy.
- `--listen` binds the exact host and port you give and never falls back.

To try the demo without restarting, choose **Demo** (or press `d`) in the profile selector.
Demo data stays separate from your profiles and is deleted when the server stops.

## Common tasks

Text fields and dialogs take keyboard input while they have focus. Browser Back and Forward
return to earlier views without restoring a selection. They also close an open merchant editor,
category editor, or delete confirmation without changing anything.

| Task | Key | Mouse or touch |
| --- | --- | --- |
| Change the grouping | `g`, `1`–`5` | Click an **Explore** entry in the sidebar |
| Group by time, or cycle year, month, day | `t` | Click **Time** in the sidebar |
| List every transaction | `d` | Click **All transactions** in the sidebar |
| Open a group | Enter | Double-click the row (tap on a phone) |
| Go back | Esc | Click an earlier breadcrumb |
| Break a group down by another dimension | `g`, `t` | Choose **Break down by** |
| Choose a date period | `p`, Left / Right, `a` | Use the period control, ‹ ›, or **Day**, **Month**, **Year**, **All** |
| Sort | `s`, `v` | Click a column header; click again to reverse |
| Search or filter | `/`, `f` | Use the search field or **Filters** menu |
| Select rows | Space, `Ctrl+A` | Click a row checkbox; the header checkbox selects all |
| Edit merchant or category | `m`, `c` | Double-click the cell, click its pencil button, or use the selection bar |
| Hide or delete | `h`, `x` | Use the selection bar (or the row's ⋯ menu on a phone) |
| Show transaction details | `i`, or Enter on a transaction | Double-click another cell (tap the row on a phone) |
| Undo or redo | `u`, `U` | |
| Review and commit | `w` | Click **Review** in the sidebar |
| Refresh provider data | `r`, `R` | Click **Refresh** in the sidebar |
| Export | `E` | Click **Export** in the sidebar |
| Find possible duplicates | `D` | Click **Duplicates** in the sidebar |
| Edit categories or groups | `C`, `G` | Click **Edit categories** or **Edit groups** |
| List shortcuts | `?` | |

When an action cannot run, Moneyflow explains why. When a request fails, an error banner shows
the server's reason.

For full workflows, see [Navigate and search](navigation.md), [Edit transactions](editing.md),
[Export transactions](export.md), and [Keyboard shortcuts](keyboard-shortcuts.md).

## Charts

Charts show committed data for the selected period, so pending edits appear in charts only
after you commit. MCP clients read the same numbers through
[`get_insights`](mcp.md#chart-insights). For chart keyboard controls, see
[Charts in Keyboard shortcuts](keyboard-shortcuts.md#charts).

**Totals.** Shows Income, Spending, and Net for the period, each with its change from the
previous period. Drilled views also show average per transaction; top-level views show savings
rate (Net divided by Income, when Income is above zero). Hidden transactions are counted but
contribute no money.

**Cash flow.** Displays one column per period, with money in above zero, money out below, and a
line for Net. Hover a column to read its numbers. Partial periods, such as the current month,
appear lighter and labeled, for example `Oct 2026 (to date)` or `Jan 2026 (Jan 15–31)`.

- Click a column to select that period.
- Drag across columns to select a custom range.
- Shift-click a column (or press Shift+Enter on it) to extend the current period to that column.

The columns cover the range around your chosen period:

| Chosen period | Columns shown |
| --- | --- |
| A day | All days in that month |
| A month | The 13 months ending with that month |
| A year | Each year from your first transaction through that year, up to 10 years |
| A custom range | Days up to 62 days, months up to 36 months, then years |
| All time | Months from your first to newest transaction, or years past 60 months |

**Where it went.** Lists up to eight rows with the largest share of the period and groups any
remaining rows into the last bar. Switch between **Spending** and **Income**. Click a bar to
move the cursor to that row; double-click to open it. In the Time grouping, this panel breaks
the selected period down by category group instead.

**Daily spending.** In transaction views, a calendar shades each day by spending and marks days
with income. Click a day to select it.

Use the **Charts** switch to hide or show charts while keeping the totals visible. On a phone,
**Charts** opens them in a drawer.

## Compare with the previous period

The **vs prior** column and each total's change compare the chosen period with the matching
earlier period:

| Chosen period | Compared with | Label |
| --- | --- | --- |
| A day | The previous day | `vs Sep 14` |
| A month | The previous month | `vs Aug` |
| The current month | The previous month, day 1 through today's day number | `vs Sep 1–7` |
| A year | The previous year | `vs 2025` |
| The current year | The previous year through the same date | `vs 2025 to date` |
| A custom range | The same number of days immediately before it | `vs Feb 7 – Mar 9` |
| All time | None (hidden) | — |

"Today" uses the server's clock. When the earlier month is shorter, the day number stops at its
last day, and February 29 compares against February 28. Transactions dated after today still
count in the current period so totals match the table.

Change indicators read as follows:

- `▲ 20.0%` or `▼ 5.3%`: the amount increased or decreased. Higher spending and lower income
  appear red; other changes appear green.
- `new`: the prior value was zero.
- `—`: both values are zero. A change rounding to `0.0%` appears gray with no arrow.
- A signed amount such as `+460.00`: Net crossed between spending and income.

The **Trend** column shows the 12 months ending with your chosen period, or with the current
month while a period is in progress.

## Multiple currencies

Each view displays one currency; Moneyflow never converts currencies. When a profile contains
more than one currency, switch currencies in the toolbar menu (under **View** on a phone).
Switching currencies leaves any drill-down or breakdown and clears the selection.

## Mobile layout

The browser app adapts to narrow screens. Tap a row to open it, use its ⋯ menu to edit, and
open **View** for period, currency, filters, and breakdowns. The table never scrolls sideways;
secondary columns drop out as the screen narrows.

## Themes

The browser starts in dark mode on a first visit. Click the theme button in the sidebar footer
to cycle **Light**, **Dark**, and **System** (which follows your operating system setting).
Your choice stays in browser storage for that address and port. Moneyflow does not read Python
`config.yaml` theme settings.

## Serve behind a private proxy

The browser app has no login. Keep it on loopback or a trusted private network, or place an
authenticated TLS reverse proxy in front of it. Never expose it to the public internet.

To serve under `https://finance.example.com/moneyflow/`:

```bash
moneyflow web --listen 127.0.0.1:8080 --open=false \
  --base-path /moneyflow --external-url https://finance.example.com/moneyflow
```

The `--external-url` path must match `--base-path`. Keep the path prefix when proxying; do not
strip it. Example Caddy configuration:

```caddyfile
redir /moneyflow /moneyflow/ 308
handle /moneyflow/* {
    reverse_proxy 127.0.0.1:8080
}
```

When `--external-url` is set, Moneyflow accepts mutations only through that canonical origin,
not directly on the loopback listener. See [Paths and web access](../config/advanced.md) for
proxy logging guidance.

## Refresh provider data

For Monarch, YNAB, and SimpleFIN profiles, press `r` or click **Refresh** in the sidebar to
download new data. For Monarch, `r` reads the last 90 days and `R` (Shift+R) reads complete
history; see [Monarch refresh](monarch.md#refresh-data). If a scheduled refresh is due when you
open a profile, it starts automatically.

A dialog tracks progress until the refresh finishes:

- **Success:** the dialog closes and reports the result, such as
  `Refresh complete: 40 imported, 0 removed.`
- **Esc:** stops the refresh. Any saved data stays saved. Automatic refresh waits 5 minutes;
  pressing `r` still runs immediately.
- **Failure:** shows the reason. Choose **Retry**, or **Continue with data from** a date to
  keep working offline.
- **Removals:** small removals apply automatically. Large or suspicious removals (such as
  emptying the profile or removing 1,000 transactions) ask for confirmation; see
  [Deletion plausibility](../architecture/providers.md#deletion-plausibility). Press Enter to
  confirm or Esc to keep your current data.
- **Reconnect needed:** choose **Reconnect** to sign in again.

If an MCP client or another tab is already refreshing, the dialog follows that refresh. Only
the interface that started a refresh can cancel it. The browser stops any refresh that runs
longer than 30 minutes without modifying stored data.

### Stale data banner

If a refresh failed or did not finish, a banner above the table reports the data age and cause,
for example `Showing data from 10 days ago (Oct 3, 2026, 9:15 AM). Refresh stopped.` It stays
until a refresh succeeds. After a rate limit or failure, it shows when the next attempt is
allowed, such as `Retry available at 10:40 AM`, with a **Refresh** or **Reconnect** button.
See [SimpleFIN refresh timing](simplefin.md#refresh-timing).

## Reconnect and recovery

When a profile needs a reconnect, YNAB vault unlock, or schema recovery, the browser guides you
through the step. Closing the tab preserves pending edits. If another process modifies the
profile while you edit, Moneyflow refuses the stale edit so you can review the latest state and
try again. For interrupted provider writes, see
[Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write).

If profile setup fails, the form explains why and stays open with your entered profile name and
Monarch email. Re-enter passwords, tokens, and Access URLs.

## Limitations

- No currency conversion.
- Charts, totals, **Trend**, and **vs prior** reflect committed values only.
- The **In**, **Out**, **Share**, **Trend**, and **vs prior** columns cannot be sorted.
- No command palette; press `?` to list all shortcuts (unavailable actions appear dimmed).
