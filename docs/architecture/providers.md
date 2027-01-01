# Providers and data movement

Read this page to understand how Moneyflow pulls data from financial providers and files,
reconciles incoming records with pending local edits, writes reviewed edits back to Monarch and
YNAB, and exports committed transactions. Provider adapters own remote wire protocols, while
the application service (`internal/app`) owns reconciliation, user intent, and write planning.
Keep that boundary intact even when a provider offers a convenient bulk endpoint.

| Provider | Data input | Edits |
| --- | --- | --- |
| Monarch | Complete or 90-day-window snapshots | Durable remote write-back |
| YNAB | Complete plan snapshots | Durable remote write-back after explicit unlock |
| SimpleFIN | Additive fetch of newly posted rows | Local only |
| Amazon | User-chosen order-history CSV files | Local only |
| Bank CSV | User-chosen Chase CSV files | Local only, with sticky overrides |

## Network refresh

[Refresh orchestration][source-1] fetches remote data outside SQLite and validates account
binding and money settings before touching the database. SimpleFIN appends newly seen rows, as
described in [SimpleFIN](#simplefin). Monarch and YNAB reconcile complete or windowed
snapshots: the service applies ("folds") the candidate snapshot against the latest pending edit
journal inside SQLite's write transaction. Identity allocation, rebasing pending edits onto the
new snapshot, replaying the rebased journal, and referential validation all happen inside that
fold. Any optimized planning path must produce the same result as the reference planner.

A time-bounded **provider-operation lease** stored in SQLite coordinates network work across
processes. Before folding a snapshot, the store also checks the **refresh generation** (a
monotonic counter incremented by each installed refresh) and verifies that no unfinished write
batch exists. Lease expiry alone is never authority to install a stale candidate or rebase a
frozen write prefix (the pending edits locked into an active write batch).

A Monarch or YNAB refresh can shrink pending operations and discard inactive redo history
(undone operations ahead of the journal cursor). Earlier retained journal-created entities
count as existing during sequential rebase. Structural operations (such as merging a merchant)
sweep newly added membership, while transaction-targeted edits keep their resolved IDs. No-op
refreshes must update operational timestamps without incrementing the semantic profile
revision.

### Deletion plausibility

A snapshot refresh pauses and requires explicit user confirmation when any of these conditions
hold:

- A nonempty profile becomes empty.
- At least 25 transactions and 10% of the compared set disappear.
- At least 1,000 transactions disappear.
- At least 5 transactions and 50% of the compared set disappear.

Integrity failures cannot be overridden by confirmation. Confirmation tokens identify
process-local candidates and bind to the checked refresh generation. Confirming folds the
candidate against the current journal rather than a precomputed stale rebase. Both ordinary
folds and confirmed folds recheck the candidate's captured credential fingerprint before
entering SQLite. If the credential file changed or disappeared, Moneyflow refuses the fold,
releases the lease, and requires reconnecting. A consumed confirmation token cannot be reused.

### Refresh scope and schedule

`ProviderRefreshDue` returns `none`, `recent`, or `full`, and provider status reports it as
`refresh_due`. The server recomputes it on each scheduled check so the browser never duplicates
the scheduling rule.

| Provider | Scheduled refresh (`moneyflow web` and embedded `RunScheduler`) | Manual refresh (`r` or `refresh_data`) |
| --- | --- | --- |
| Monarch | Recent (90 days) 6 hours after the last success; full 30 days after the last full refresh, or when that time is unknown | Recent window, unless the profile has no successful import or a full refresh is due |
| YNAB | Every 6 hours (when unlocked) | Complete plan |
| SimpleFIN | 24 hours after the last success; failed automatic attempts pause until manual action | The feed from 14 days before the last import; only new rows are added |
| Amazon, bank CSV | None | Not applicable; users import files |

A profile with no successful initial import is never due for a scheduled refresh.
`ManualRefreshScope` chooses what a manual refresh reads, and provider status reports it as
`manual_refresh`. A request that sets `CompleteHistory` (the API and MCP `complete_history`
flag, or the browser `R` shortcut) reads complete history. A month-to-date first import passes
its date range as the window of that single manual refresh, so the provider source stores no
range and later refreshes are not windowed. MCP never runs scheduled refreshes.

Moneyflow stores the last full Monarch refresh time as advisory state in the profile's
`provider-refresh.json`, outside the SQLite schema and JSONL transfers. Only a folded complete
Monarch candidate writes it. See [Monarch refresh](../guide/monarch.md#refresh-data) for the
user-facing schedule.

A Monarch recent refresh fetches a candidate whose `TransactionWindow` covers the 90 days
ending on the clock's local date. The Monarch reader sends that window as `startDate` and
`endDate` on every GraphQL page and reports it back; the service rejects any candidate with a
different window. Refresh planning replaces only provider rows dated inside that window, keeps
the entities that retained rows reference, and computes deletion plausibility only within that
window.

A read-only MCP refresh of Monarch or YNAB can still rebase pending edits and discard inactive
redo history. Read-only mode excludes user-edit tools, not reconciliation with remote provider
state.

### Refresh sharing

A process that serves MCP tools or embeds the root Go package runs at most one active refresh
at a time per profile. A new request joins the running refresh when the running refresh reads
at least as much data:

- A scheduled request reads nothing or reads what a manual request reads from the same provider
  status, so it joins any running refresh.
- A manual request joins a running manual or complete-history refresh.
- YNAB and SimpleFIN read complete data on every manual refresh, so for them a complete-history
  request is identical to a manual request. A Monarch complete-history request joins only a
  complete-history refresh.

Any broader request waits for one queued follow-up refresh. Once the running refresh stops, the
follow-up reads the broadest scope any waiting request asked for:

- A refresh that read from the provider read at least what a manual refresh reads. When a
  scheduled refresh actually read the provider, a manual follow-up behind it adopts that
  outcome instead of fetching the same data twice.
- A follow-up behind a scheduled refresh that read nothing still fetches.
- A refresh waiting for deletion confirmation already covers manual scope, so only a Monarch
  complete-history request replaces it.
- Process shutdown drops any follow-up that has not started.

Confirmation tokens are process-local, so another process can change the profile while a
refresh or reconcile here waits for confirmation. Before a request joins, starts, or is refused
because of a waiting attempt, the process compares that waiting attempt with stored profile
state:

- A waiting refresh becomes obsolete once the stored refresh generation or profile revision
  moves past it, for example after another process refreshed or edited the profile.
- A waiting reconcile becomes obsolete once the stored write batch ID changes, or its batch
  version or profile revision moves past it, for example after another process finished the
  batch.

An obsolete attempt fails with `provider_confirmation_invalid`, matching the 10-minute
confirmation deadline, and the incoming request runs fresh. The service also rejects an
obsolete reconcile token directly because confirmation checks the batch ID, version, and
revision.

## Durable remote write-back

Monarch and YNAB supply writers behind the same durable background worker. YNAB's writer
attaches only after that process explicitly unlocks its credential vault.

[Write planning][source-2] derives absolute per-transaction items from the reviewed effective
state. Net no-ops emit zero requests, and deletions supersede updates. Batch preparation checks
`expected_revision` and an owned write lease atomically, freezes the active journal prefix, and
records the batch in SQLite. A simultaneous refresh must either finish first or fail the
transactional guard.

[The worker][source-3] enforces a 4-item concurrency ceiling, saves each successful result as
it arrives, and owns retries. When multiple items target a brand-new merchant name, one leader
request must establish the remote merchant ID before dependent follower items proceed. Both a
process-local worker reservation and a cross-process operation lease are required. No provider
adapter or interface creates its own retrying write loop.

Durable batch phases cover `writing`, `reconciling`, `paused`, `reconnect`, `rate_limited`,
`attention`, and reconciliation confirmation. When a batch enters a parked phase (stopped while
waiting for user action or a retry window), the worker releases its network lease. Paused and
attention batches require explicit user action; opening another interface is not permission to
ignore them. Rate-limited batches persist their `next_eligible` timestamp. Before a resumed
worker sends data, it rechecks credentials and source fingerprints.

Updates whose network outcome is unknown are never resent automatically after a crash, while
deletions can retry within their attempt budget. Moneyflow keeps known non-applied failures
distinct from requests that may have reached the provider. Recorded successes are never resent
just because local finalization failed.

On Monarch, an explicit resume (**Check and resume**) inspects uncertain updates through a
bounded read of each affected transaction's recorded date:

- If the provider returns the requested values, Moneyflow records the success without sending
  another write.
- If the provider returns the previous values, Moneyflow authorizes a retry through the durable
  worker.
- Any other result leaves the batch parked.

This check holds the write lease and records its findings in `audit.jsonl`; it does not fetch a
full profile snapshot. Process startup and status polling never start these checks.

Finalization atomically installs the reviewed effective state, adjusted by accepted provider
responses, and retires the frozen journal prefix. It keeps the refresh timestamp and retry
floor unchanged: writing a transaction neither invalidates nor freshens the rest of the local
cache. Ordinary mapped field overrides are counted, while strict new-merchant identity
conflicts pause the batch for attention. Stable merchant rotations keep historical aliases and
provider labels; an empty old alias does not create a phantom row, and its return with
transactions can require a fresh local identity.

**Stop and reconcile** is the recovery escape hatch: the worker stops sending outbound writes,
fetches remote truth from the provider, and atomically removes the whole frozen prefix through
a refresh fold. Failed and unsent edits are abandoned without undoing writes the provider
already accepted. Recorded successful item facts support status and recovery until the fold
runs, without forcing partial rotations into the authoritative snapshot. If the reconcile fetch
fails, the batch and frozen intent remain available for another attempt.

While a write batch exists, editing, undo and redo, refresh, and starting another commit are
blocked. Browsing, transaction details, export, and recovery remain available. This restriction
avoids needing an unfrozen editable suffix in the durable-batch model.

## Monarch

[Monarch][source-4] uses the small REST-login and GraphQL endpoints Moneyflow needs. Session
files (`session.json`) and an encrypted credential vault (`credentials.enc`) support
reconnecting and authenticator (TOTP) codes without storing plaintext account passwords. Each
profile binds permanently to its selected household ID so a swapped session never silently
redirects a profile.

Complete reads fetch both visible and hidden partitions and check pagination and identity
consistency before treating absent rows as deletions. Only posted transactions are imported;
bank-pending rows are excluded. The scoped month-to-date first-import commands exist for quick
imports into pristine profiles, not for ongoing partial reconciliation. Read the adapter's
tests before changing its consistency checks, because those tests encode real provider
responses that broke earlier assumptions.

Merchant name-addressing is separate from local display allocation. Moneyflow never sends a
local collision suffix (such as `· a1b2`) as a new provider merchant name. Taxonomy management
stays in Monarch. Durable writes cover merchant name, mapped category, hide state, and
transaction deletion.

Because a Monarch write names the merchant, it cannot choose between two active merchants whose
names differ only in capitalization. Both staging and commit refuse an edit that moves
transactions into such an ambiguous merchant, and the refusal names it. Commit can still refuse
an edit that was staged earlier if a later refresh brings in the second merchant.

## YNAB

[YNAB][source-5] is a small in-repository Go HTTP client, not a generated SDK. Imports join the
full `/plans/{id}` response with transaction details under matching server knowledge and
consistent transaction and split facts. Categories missing from the top-level taxonomy
collection are retained from consistent detail labels rather than rejecting usable data.

- Import rejects absent or null amounts and unrepresentable decimal digits instead of inventing
  zero.
- Plan currency and scale are validated even when the plan has no transactions.
- Conversion from YNAB milliunits to the profile's scale is exact.
- Uncleared rows keep provider-pending status. Transfers and off-budget rows supply hidden
  state.
- A split parent stays one accounting row; child split details are stored separately and their
  sum is validated.

The selected plan's SQLite binding is authoritative over any copy in the vault. Unlocking uses
the encrypted profile vault; Moneyflow never persists a plaintext token or unlocks
automatically after a restart. Readers verify the captured vault fingerprint before every HTTP
request, including the second transaction-detail request. If saving the vault fails during
onboarding, the user must re-enter credentials so a retry cannot bypass saving and bind new
settings against an old vault.

The [YNAB transaction writer][source-12] fresh-reads each parent transaction before sending
`PUT` or `DELETE`:

- Updates send only the requested payee and category fields plus the fresh `approved` value.
  YNAB's [ExistingTransaction schema](https://api.ynab.com/papi/open_api_spec.yaml) inherits
  optional fields, so account, date, and amount are deliberately omitted.
- Omitted category, mapped category, and explicit category clearing remain distinct.
- Mapped payees send exact payee IDs. A new-name leader persists the returned payee ID before
  follower items proceed.
- Response validation preserves unrelated transaction and split facts. Ordinary payee and
  category overrides become counted provider truth, while unknown echoed IDs stay provisional
  until the next immediately due refresh.
- If a new-name response claims another active local payee's ID (including one just claimed by
  another group in the same batch), the worker stops in reconcile-only attention before
  recording the conflicting success or sending followers.

Transfers are refused from persisted provider transfer facts, not from the generic hidden flag.
ID-addressed payee edits also fresh-read the destination payee before `PUT` and reject
transfer, deleted, missing, or malformed destinations. Vault validation runs before that read
and before the `PUT`. These preflight checks cannot rule out a provider-side change after the
final `GET`. Ordinary off-budget rows stay writable. Split parents support payee changes and
whole-parent deletion, not category changes. Hide toggles and taxonomy administration are
refused before staging and rechecked during preparation. `Uncategorized` is the protected
system category.

The YNAB adapter makes one attempt per call, and the shared worker owns retries. When YNAB
returns HTTP 429 without a usable `Retry-After` header, the worker parks the batch for 1 hour;
any `Retry-After` delay is capped at the common 24-hour ceiling. A `PUT` that may have been
applied is reconcile-only, while a deletion can retry within its attempt budget. An
already-absent deletion succeeds only after the adapter verifies access to the bound plan.

Unlocking a profile with an unfinished write batch configures its writer without refreshing the
frozen prefix or dispatching writes from the CLI. Bound profiles never reuse a pre-write unlock
snapshot for refresh; fresh fetching runs under the provider-operation lease. Periodic browser
ticks resume eligible work. Live mutation tests require separate permission and disposable
targets.

## SimpleFIN

The [SimpleFIN adapter][source-13] fetches posted transactions and adds previously unseen remote
IDs. Refresh preserves existing transaction facts, local edits, deletion records, and the
complete journal, including inactive redo history. Absence from a later feed is never treated
as a deletion because the feed's limited history cannot establish one. This is additive import,
not Monarch or YNAB snapshot reconciliation.

Edits commit locally, and the adapter never sends transaction mutations to SimpleFIN. Automated
contract and synthetic workflow tests are required, while the provider stays experimental until
maintainers review authorized live-bank evidence. See [SimpleFIN](../guide/simplefin.md) for
connection and history limits.

## Amazon import and matching

[CSV parsing][source-6] and the [import coordinator][source-7] write into an ordinary profile,
not a parallel Amazon database. Imports are user-initiated and serialized by an advisory import
lock before directory traversal or upload consumption. Browser uploads spool to private files
instead of buffering whole files in server memory.

Observed orders are authoritative; orders absent from the input stay untouched. Cancelled rows
mark an order as observed without contributing an active item. Any active invalid row rejects
the candidate. In-session errors can name the file, record, and column, while persisted import
status and history stay counts-only.

[Reconciliation][source-8] pairs exact active identities first, then exact retired identities,
then unambiguous same-ASIN items and per-order ASIN-less singletons. Ambiguous leftovers retire
or allocate new IDs instead of moving categories between different purchases. Order status and
optional unit price do not define identity. Unchanged input keeps committed state and profile
revision unchanged, while operational import history can still record the attempt.

Currency and scale bind the profile. Taxonomy cloning is a one-time committed snapshot, not
live inheritance. Amazon edits commit locally. Matching reads other profiles through
short-lived read-only snapshots, skips incompatible sources, and caches results by revision.

[Matching][source-9] keeps pass exclusivity across all candidate profiles. Exact matching runs
before fuzzy matching. The fuzzy minimum is 15 major units, matching Python's executable
constant (Python's source comment said 10). Provider and display label handling, date distance,
caps, and deterministic ordering live in the matching code and its tests.

## Bank CSV import

The [bank CSV parser][source-14] produces bounded source facts with exact amounts. The CLI
discovers files and parses each file once, while [the shared import planner][source-15] owns
reconciliation. SQLite installs each file's committed rows, rebased journal, identities, and
CSV state in one write transaction. No bank network adapter or credential vault is involved.

The four tables are `csv_settings`, `csv_files`, `csv_rows`, and `csv_file_rows`:

- Opaque hashes identify source transactions and file paths.
- Per-file occurrence numbers keep repeated identical purchases distinct.
- File membership records prevent one overlapping export from removing another export's rows.
- `present`, `superseded`, and user-`deleted` source rows stay distinct.
- The shared fold explicitly records committed merchant and category overrides instead of
  inferring them from a label comparison. Active pending edits also protect missing rows.

[JSONL transfer](../getting-started/transition.md) carries this state and validates it against
the committed profile using the current install-only schema. See
[Import bank CSV files](../guide/bank-csv.md) for corrected-file policy, skipped-row behavior,
limits, and identity limitations.

## Export

[Application export][source-10] captures committed state, not the effective view. Filtered
export applies the requested analytical or MCP filters to committed rows, so pending edits can
change the displayed view without changing the export. Moneyflow warns about excluded pending
operations without suggesting a commit when a write batch makes committing unavailable.

[Exporters][source-11] consume a detached export document and write CSV, Parquet, or SQLite
without querying profiles or providers. Capture revalidates the profile revision without a
network refresh. Export metadata records scope, revision, and counts. CSV formula protection
prefixes formula-like free text (including provider transaction IDs) with an apostrophe, while
leaving generated local IDs and negative decimal numbers untouched.

Preview takes no export lock. Execution takes the profile's advisory export lock, writes to
private temporary files, publishes atomically without overwriting existing files, and cleans up
on failure. The browser streams a download and deletes the server's temporary file; MCP writes
directly into the profile's `exports/` directory. Tests cover Windows close-and-remove ordering
and stale-file cleanup. Export stays available offline and during unfinished provider batches.

[source-1]: https://github.com/wesm/moneyflow/blob/main/internal/app/provider_refresh.go
[source-2]: https://github.com/wesm/moneyflow/blob/main/internal/app/provider_write_plan.go
[source-3]: https://github.com/wesm/moneyflow/blob/main/internal/app/provider_write.go
[source-4]: https://github.com/wesm/moneyflow/tree/main/internal/provider/monarch
[source-5]: https://github.com/wesm/moneyflow/tree/main/internal/provider/ynab
[source-6]: https://github.com/wesm/moneyflow/tree/main/internal/importer/amazon
[source-7]: https://github.com/wesm/moneyflow/tree/main/internal/amazonimport
[source-8]: https://github.com/wesm/moneyflow/blob/main/internal/app/amazon_reconcile.go
[source-9]: https://github.com/wesm/moneyflow/blob/main/internal/analytics/amazon_matching.go
[source-10]: https://github.com/wesm/moneyflow/blob/main/internal/app/export.go
[source-11]: https://github.com/wesm/moneyflow/tree/main/internal/exporter
[source-12]: https://github.com/wesm/moneyflow/blob/main/internal/provider/ynab/write.go
[source-13]: https://github.com/wesm/moneyflow/tree/main/internal/provider/simplefin
[source-14]: https://github.com/wesm/moneyflow/tree/main/internal/importer/bankcsv
[source-15]: https://github.com/wesm/moneyflow/blob/main/internal/app/bankcsv_import.go
