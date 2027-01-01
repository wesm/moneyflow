# Interfaces and process boundaries

Read this page to understand how Moneyflow's browser app, Model Context Protocol (MCP) server,
command-line tools, and Go embedding API connect to the shared application service, and where
security, caching, and cancellation boundaries sit.

Moneyflow exposes three user-facing interfaces over the same [application service][source-3]
in `internal/app`: the browser app (`moneyflow web`), the MCP server (`moneyflow mcp`), and
CLI commands (`cmd/moneyflow`). None of them queries SQLite, calls a provider, or computes
accounting itself, so an edit, refresh, or commit behaves the same way whichever interface
starts it. A Go host program can also [embed Moneyflow](#embed-moneyflow-in-another-program)
in-process and serve the same HTTP API, MCP tools, and refresh schedule.

```text
 browser (web/)            MCP client           CLI commands (cmd/moneyflow)
      |                        |                             |
 internal/api             internal/mcp                 (direct calls)
      \                        |                             /
       +---------------- internal/app.Service --------------+
                               |
             analytics, replay, store, provider contracts
```

## Shared application layer

[Cobra commands][source-1] wire concrete dependencies and own process lifetime. Bare
`moneyflow` prints help. `moneyflow web`, `moneyflow mcp`, `moneyflow profile`, and
`moneyflow provider` are sibling commands. `--demo` and the hidden `--fixture` flag run
against temporary unregistered profiles.

The [session][source-2] owns interface-neutral navigation, search, sort order, selection, and
return positions (the saved parent view states pushed as you drill deeper). The application
service computes view projections (grouped summaries and transaction windows) and coordinates
mutations. The browser owns its focus, scrolling, dialogs, and input mapping.

The [action registry][source-4] gives every action a stable identity, a shortcut display, and
shared server-evaluated availability so the frontend never duplicates provider rules. On load,
the browser checks server capability key displays against its shortcut table
(`web/src/lib/shortcuts.ts`) and rejects any mismatch so client and server cannot drift apart
silently.

Stable shortcut keys, row ordering, focused-target precedence, bulk-selection clearing, and
`w` followed by Enter are behavior contracts for the browser interface. Widget chrome, cell
colors, and padding are not.

## Catalog and onboarding

Interactive startup selects a catalog profile, adds a new profile, launches an unregistered
demo, or offers explicit recovery for an incompatible profile. Profile listing is local-only:
having a manifest, compatible schema, provider binding, or credential and session files does
not prove that a live remote session is valid.

[Onboarding][source-5] is the shared connection coordinator. Both the CLI and the browser
present its versioned attempt state. Inspection and saved-session validation happen before
import prompts when saved state already supplies them. Binding a provider must never orphan an
unbound profile's local journal or committed data.

- Connection attempts use operating-system advisory locks and expected state versions.
- Cancel stops any attempt that has not completed, even when the client's state version lags
  behind import progress, because import progress increments the version. A completed attempt
  keeps its result.
- Canceling a new profile removes it only while it holds no saved state and no SimpleFIN token
  claim has begun for it, because a SimpleFIN claim can consume its setup token even if the
  response is lost.
- Passwords and tokens never appear in status snapshots, URLs, error bodies, or history.
- A valid saved session can skip credential entry, and a failed import can retry from saved
  session material.
- A canceled empty addition can roll back, while a profile with durable session, vault, or
  import state stays recoverable.
- YNAB presents attempt-scoped plan choices and derives currency and scale from the chosen
  plan.
- Monarch, SimpleFIN, and Amazon setup ask only for a currency, using its ISO 4217 decimal
  places as the scale (such as 2 for USD and 0 for JPY). An API or CLI caller can still name a
  scale explicitly.
- Amazon setup uses explicit currency confirmation, optional one-time taxonomy cloning, and
  file source selection.
- Recovery ends with a pristine database and preserved credential files. Reconnecting runs
  through the normal onboarding flow, not a hidden import during recovery.

## Web

The [Huma HTTP API][source-6] runs on `net/http`. The browser app uses `@kenn-io/kit-ui`
components and drives the shared application transitions. One single-page app serves the
configured `--base-path`. Profile URLs and API routes use `/p/<profile-id>/`, while shared
static assets stay at the base path.

### View responses

Besides its `rows` and `currencies`, each view response carries:

- `selection_summary`: the selected transaction counts and totals per currency.
- `staged`: pending edit overlays on rows that have uncommitted edits.
- Extra fields on grouped (aggregate) rows: `savings_rate_tenths` and `net_ratio` on Time
  rows, and `group` on category rows. `net_ratio` divides a row's net amount by the largest
  absolute net across the entire result, expressed in basis points (`-10000` to `10000`).
  Because it uses the full result's maximum, `net_ratio` does not change when the row window
  scrolls.
- `view.sort_fields`: the fields the current view can sort by, in the order the sort key
  cycles through them.
- `all_rows_selected`: `true` only when the result has rows and the selection holds every row
  in that result. Selected rows outside the current result, such as after a provider refresh,
  do not count.
- `view.drill_depth`: the number of active drill-down frames in the current view.
- `view.root`: the top-level view reached by stepping back to depth 0 (`view.back-to`),
  carrying its `mode`, `grouping`, and `time_granularity`. The server computes `view.root` by
  restoring a copy of the session from the view state and stepping it back to depth 0, so it
  always matches the back transition and a Time root always names its time unit. Reading
  `view.drill_depth` and `view.root` lets the breadcrumb trail render without parsing return
  frames.

A view request may also include an `anchor` identifying an aggregate row. The server returns
the window containing that row and reports its global position in `anchor_index`. If the
identity matches no row, the server returns the requested window unchanged, omits
`anchor_index`, and adds the warning `anchor_missing`.

When a view shifts in a way the user did not ask for, the projection reports a `view_notice`
warning. Examples include an undo or redo that pops back to the parent view because the
drilled target disappeared, or a provider refresh that clears the selection. The browser shows
these warnings in a status-line notice.

### Edit responses

- A merchant edit preview reports `source_merchant_id`, naming the merchant every affected
  transaction belongs to right now. Whole-merchant previews always set it; transaction
  selections set it only when all selected transactions share one merchant. The editor
  compares `source_merchant_id` against the matched merchant's ID to decide whether a rename
  [merges into another merchant](../guide/editing.md#open-the-editor). A whole-merchant
  preview also reports how many affected transactions lie outside the current view or currency
  in `outside_view` and `outside_currencies`.
- Mutate, undo, and redo responses include an `operation` object that the browser uses to word
  its status-line notices. It carries `kind` (`rename`, `recategorize`, `hide`, `show`,
  `delete`, `manage_category`, or `manage_group`), the review `label`, the `affected`
  transaction count, and `undoable`. Commit responses omit `operation`.
- Each choice in the editor's category or merchant catalog carries `transaction_count` (its
  committed, non-deleted transaction count) and `in_use` (computed over effective state,
  including pending edits). The category and group manager uses `in_use` to decide whether a
  deletion requires a replacement.
- Review target lists include each transaction's exact `amount`.
- When the server refuses an operation with an `invalid_operation` error (`Problem`), it may
  include a structured `reason` chosen from the store's allowlisted enum values. For example,
  `taxonomy_label_collision` marks a category or group name that another entry already uses.
- A `provider_write_unsupported` error carries `ambiguous_merchant_name` when more than one
  Monarch merchant shares [the name an edit needs](providers.md#monarch).
- The browser builds refusal messages from `code` and these structured fields, never by
  parsing free-form `detail` text.

### Charts

Charts load committed data from a separate endpoint,
`POST /api/v1/profiles/{profile_id}/view/insights`. It accepts the view's query plus optional
row identities and returns committed chart data from `Service.Insights`.

The browser caches chart responses in `InsightsCache`
(`web/src/lib/insights/cache.svelte.ts`):

- Each entry is keyed by the canonical query without `sort` and by the profile revision, so
  re-sorting reuses the cached insights.
- The cache keeps the 8 most recently used entries.
- It loads the view summary once and loads per-row trend series incrementally. It asks only
  for rows in the loaded and neighboring table windows that are neither loaded nor in flight,
  at most 200 per request, requesting the summary on the first call.
- While the displayed view's entry is loading, charts keep showing the previous entry dimmed
  and inert, as described in [Charts](../guide/web.md#charts).
- If insights arrive at a newer profile revision than the displayed view, `InsightsCache` asks
  the view controller to recheck the view once per revision and displays the newer insights
  only after the projection reaches that revision.
- When the server's calendar day changes, the cache drops all entries and reloads the view.

Charts are hand-written Svelte components with no external chart library. Inline SVG draws the
cash-flow chart and the table's trend sparklines; HTML and CSS draw the composition bars,
calendar heatmap, and KPI tiles. Chart layout and scale math live in `web/src/lib/charts/`,
and table sparkline layout lives in `web/src/lib/table/trend.ts`.

### URL state and selection

The analytical URL holds durable view state: versioned view parameters, search text, filters,
drill-down targets, and return frames. Cursor position, scroll offset, and transient selection
stay client-only and are not profile data. The server owns canonical transitions and
validation. The browser's history ledger is a navigation convenience, not authority for a
mutation or for computing a parent view.

The [view codec][source-7] and [selection helper][source-8] bound decoded and encoded inputs.
Windowed projections never send every transaction ID to the browser. A complete-result
selection stores its defining view state and resolves on the server through `internal/app`.
Mutations always carry `expected_revision`, so Moneyflow never applies an edit to a stale
partial selection.

### HTTP security and limits

The browser server is designed for local or private-network access, optionally behind a
reverse proxy such as Caddy; it is not an Internet multiuser authentication service.
[API security][source-9] and [HTTP security][source-10] enforce canonical origin and base-path
consistency, per-page mutation tokens, `Origin` and Fetch Metadata checks, no CORS, no query
logging, and `no-store` HTML. Mutation tokens never enter analytical URLs or browser history.
Every API fetch omits credentials so a proxy that authenticates with cookies blocks reads as
well as edits.

Token-expiry retry stays separate from revision-conflict handling. An expired token can retry
a rejected, unevaluated request once, while a revision conflict always requires explicit user
action.

The API buffers ordinary successful responses up to 8 MiB before sending them. A larger
response returns HTTP 500 with `response_too_large` rather than sending a truncated success. A
response-size failure does not undo an applied mutation; refresh the view before deciding
whether to retry. Buffering also lets panic recovery replace a partial response with a safe
error. Error sanitization buffers at most 1 MiB. Data exports stream separately and are not
subject to these limits.

## MCP

[MCP][source-11] runs the official Go SDK behind interface-neutral application services. A
standalone MCP server resolves one profile. The `stdio` transport writes protocol frames to
standard output and counts-only diagnostics to standard error. Streamable HTTP is stateless
and requires an exact endpoint path, a profile-scoped bearer token, a canonical `Host` header,
and exact `Origin` validation when `Origin` is sent. This bearer-token model is separate from
the browser's mutation-token model.

The Go MCP SDK is pinned to `v1.8.0` for the `2026-07-28` MCP specification, supporting
`server/discover`, per-request metadata, and complete-result envelopes. Moneyflow's structured
document version (`version: "1"`) is independent of the protocol date. The server's receiving
middleware marks profile tool, resource, template, and prompt lists and reads with private
cache scope and zero cache lifetime (`TTLMs: 0`), while the outer HTTP writer keeps `no-store`
even if the SDK sets transport cache headers.

### Read and write policy

- Read-only is the default. `--allow-write` adds staging tools, explicit commit, undo and
  redo, and write-batch controls. It never permits direct unreviewed provider mutations.
- Dry run (`dry_run: true`) validates inputs and builds previews without appending to the
  journal.
- Read tools return exact money decimal strings and signed integer minor units, never JSON
  floats.
- MCP literal search includes transaction notes (matching the Python MCP server) and leaves
  the browser's regular-expression search unchanged.

`get_insights` returns the same committed chart data as the web insights endpoint by calling
the same `Service.Insights` method over **committed** values. Transaction reads apply pending
edits, while insights ignore pending edits until commit. The MCP adapter builds an analytical
state by navigating a shared `app.Session`:

- Entity ID filters become drill-downs in the fixed order: merchant, category, group, account.
- `group_by` sets the top-level grouping when no filters are given, or the sub-grouping below
  them. Omitting `group_by` requests a transaction view.
- `keys` become aggregate row identities of that grouping and currency.
- Invalid views return `invalid_operation` with `detail` naming the cause.

The response mirrors the HTTP insights sections while encoding every monetary amount as an MCP
money object.

### Editing tools

Category and merchant assignment, whole-merchant rename and explicit merge, hide cancellation,
and transaction deletion reuse the application mutation planner and provider checks.
Transaction batches are atomic and capped at 100 unique IDs. Whole-merchant edits report the
full affected count with a bounded preview. Shared replay builds merchant and deletion
previews. Hide cancellation removes all originating active toggle effects that cancel out.
Deleted rows report `after: null`.

`manage_category` and `manage_category_group` expose category and category-group management on
local, Amazon, bank CSV, and SimpleFIN profiles:

- The MCP adapter validates action-specific input fields and allocates new local entity IDs.
  The application taxonomy planner owns identity checks, label collisions, protected-entity
  rules, replacement reassignment, and provider validation for both dry run and staging.
- The shared replay preview reports transaction changes alongside a separately bounded,
  stable-ID-ordered entity diff, including creations and retirements that touch zero
  transactions. Each list caps at 100 entries with full counts; the mutation itself is never
  truncated.
- Preview IDs are provisional; reuse only the ID returned by the staged call.
- Creating a category or group on a pristine profile accepts revision `0` using an exact
  application revision check. Every other MCP mutation and batch control requires a nonzero
  revision or batch version so `0` never activates the application's optional
  reconciliation-check bypass.
- Authoritative checks stay in the ordinary application and store path. No provider taxonomy
  API or schema change is involved.

### Export tools

`preview_export` and `export_transactions` reuse `Service.PreviewExport`,
`Service.PreviewTransactionExport`, `Service.CaptureExport`, and `internal/exporter.WriteFile`.

- Both tools default to full committed scope. Passing `scope: "filtered"` shares the
  transaction-read input parser and application predicates without pagination. Full scope
  rejects filter input.
- Category resolution uses committed taxonomy, not pending renames or creations.
- The optional application `TransactionFilter` replaces analytical `ViewState` predicates for
  that request, while browser callers continue using `ViewState`.
- Filtered export metadata records deterministic JSON tagged `mcp_transactions_v1` in
  `canonical_query`, distinct from analytical URL encoding.
- No provider I/O runs, including during an unfinished write batch.
- Preview has no filesystem side effects and takes no export lock. Execution captures the
  current revision under the profile's advisory export lock and atomically publishes a private
  Parquet (default), CSV, or SQLite file.
- The bounded reply returns a server-side path, captured revision, file size, row count, and
  journal exclusion counts. It is not an attachment or download, and it rejects
  caller-supplied paths.
- Both tools register without `--allow-write`, while `export_transactions` carries a
  non-read-only MCP protocol hint because it writes a file. Only the calling client's tool
  result may contain the export path, never diagnostics. Browser downloads remain a separate
  web flow.

### YNAB unlock and long operations

`moneyflow mcp` opens YNAB profiles offline by default. `--unlock` reads the vault password
from the controlling terminal (never protocol stdin or stdout) and configures that process's
reader and writer. It holds the provider-connect lock from inspection through runtime
configuration so a concurrent reconnect cannot pair an old decrypted token with a replacement
vault's fingerprint.

- Unlock does not fetch, refresh, or resume a write batch at startup.
- `--allow-write` registers edit tools separately; unlocking alone still permits explicit
  refresh under the read-only contract.
- A wrong password, missing vault, or plan-binding mismatch stops startup and releases the
  profile.
- Restarting the server or replacing the vault requires another explicit unlock. Unlocking in
  `moneyflow web` or the CLI does not unlock MCP memory.
- Headless clients without a controlling terminal should connect to a streamable HTTP server
  started and unlocked from a terminal, or stay offline. Passwords never travel in tool
  parameters or environment flags.

Commit and refresh calls run under a bounded supervisor and expose status and resume tools
instead of holding a tool call open across a multi-minute provider operation. MCP has no
automatic refresh schedule. Explicit refresh and refresh-deletion confirmation remain
available under the read-only contract, including their documented rebase and redo side
effects.

[Documents][source-12] cap row windows at 1,000 and combined structured and text response
content at 8 MiB. Oversize results return a bounded failure. HTTP request bodies have their
own 1 MiB cap. Raw provider responses and credential material never appear in public status or
error payloads.

## Embed Moneyflow in another program

The root Go package `github.com/wesm/moneyflow` runs Moneyflow inside a host process.
`moneyflow.Open` prepares one data directory laid out like `MONEYFLOW_HOME` and returns an
`Instance`. Both the CLI and `Instance` build providers through the same `internal/assembly`
code.

| Method | What it gives the host |
| --- | --- |
| `Profiles` | Each profile's state: `ready`, `needs_setup`, `needs_reconnect`, `needs_unlock`, `refresh_failed`, `write_attention`, or `error` |
| `API` | The HTTP API under the host's `APIBasePath`; the host admits each request, so the instance checks no origin or mutation token |
| `RegisterTools` | Selected classes of MCP tools on a host-built SDK server |
| `RunScheduler` | Due provider refreshes until its context ends |
| `ImportProfiles` | A copy of a standalone data directory's profiles without changing the source |
| `Backup`, `Verify` | A credential-free copy of the data directory, and a verifier for one |
| `Unlock` | A YNAB vault unlocked with a password the host supplies |
| `Close` | Stops background work and waits up to 30 seconds |

`Open` succeeds even when individual profiles are broken. The API, the MCP tools, and the
scheduler share one refresh and one reconcile per profile; see
[Refresh sharing](providers.md#refresh-sharing). After `Close` starts, API requests receive a
retryable HTTP 503 `profile_busy`. A panic in background work, a tool call, or setup logs to
the host's logger, and the host keeps running.

Limits: `Unlock` covers YNAB only. Profile errors can include local filesystem paths. An
instance keeps every profile it opened until `Close`. `ImportProfiles` blocks catalog changes
while it copies, and `Verify` takes no locks. The `embed-consumer` CI job builds a separate Go
module outside the repository that imports `github.com/wesm/moneyflow` and fails if the
package pulls in `cobra`, `cmd/`, or `internal/web`.

A Svelte 5 host can render the browser workspace and provider setup from `web/src/lib/views`,
which exports `MoneyflowWorkspace`, `MoneyflowSetup`, `viewsFor`, and `historyViewState`. The
standalone browser app renders the same components. In a host:

- The views send plain requests through the host's `fetch` under the host's API base with no
  token header. Standalone Moneyflow passes a `fetch` wrapper that adds its mutation tokens.
- Query and history state pass through a `ViewStateAdapter`.
- With `chrome` disabled, the host owns the sidebar, landmarks, banner, and page-wide
  shortcuts. Component styles stay scoped under `.mf-views`.
- `readOnly` disables every edit and mutation control. `autoRefresh` controls only whether the
  workspace starts refreshes that are due.
- `MoneyflowSetup` creates a profile only with a name supplied by the host.

Every API operation and MCP tool belongs to one access class: `read`, `stage`, or `commit`.
The standalone web server wraps the same API handler with its canonical-origin and
mutation-token checks; an embedded instance checks neither. The root `package.json` makes the
repository the `moneyflow-views` Svelte package, which a host installs from the same Moneyflow
commit or tag as the Go module. See [Embedding Moneyflow](../development/embedding.md) for the
complete host contract.

## Credentials, cancellation, and process ownership

The profile database is not application-encrypted. The [credential vault][source-13] uses
password-derived encryption for secrets outside SQLite, and provider-specific files hold each
provider's session format. Existing `internal/home` helpers own private publication and
permissions. Do not add platform keychain assumptions to an otherwise portable credential
flow.

Every asynchronous job has an owner, cancellation behavior, and a cleanup path. SQLite commits
are atomic; a disconnected client never justifies a partially applied local fold. Network
responses can remain uncertain, which is why outbound intent and per-item results are durable
and reconcilable. Closing a browser tab is neither a rollback mechanism nor permission to
abandon recovery state.

Diagnostics follow a strict privacy allowlist: counts, timings, revisions, opaque operation
and correlation IDs, and stable reason codes where their contract permits them. File chooser,
import, and export details shown directly to the user are explicit exceptions, never
permission to write paths or financial labels into logs.

[source-1]: https://github.com/wesm/moneyflow/tree/main/cmd/moneyflow
[source-2]: https://github.com/wesm/moneyflow/blob/main/internal/app/session.go
[source-3]: https://github.com/wesm/moneyflow/blob/main/internal/app/service.go
[source-4]: https://github.com/wesm/moneyflow/blob/main/internal/app/actions.go
[source-5]: https://github.com/wesm/moneyflow/tree/main/internal/onboarding
[source-6]: https://github.com/wesm/moneyflow/tree/main/internal/api
[source-7]: https://github.com/wesm/moneyflow/blob/main/internal/api/viewstate.go
[source-8]: https://github.com/wesm/moneyflow/blob/main/internal/app/selection.go
[source-9]: https://github.com/wesm/moneyflow/blob/main/internal/api/security.go
[source-10]: https://github.com/wesm/moneyflow/tree/main/internal/httpsecurity
[source-11]: https://github.com/wesm/moneyflow/tree/main/internal/mcp
[source-12]: https://github.com/wesm/moneyflow/blob/main/internal/mcp/documents.go
[source-13]: https://github.com/wesm/moneyflow/tree/main/internal/credentialvault
