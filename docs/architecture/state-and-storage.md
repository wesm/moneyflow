# State, accounting, and storage

Read this page to understand how Moneyflow represents exact money, tracks stable identities,
applies pending edits, coordinates locks and revisions, recovers broken databases, and transfers
profiles with JSONL. Each profile is one SQLite database that stores committed financial data,
a durable edit journal, and recovery state.

## Exact accounting

[Domain money][source-1] stores signed integer minor units, a currency code, and a decimal
scale. Parsing converts external numeric text at the boundary and rejects inputs that cannot be
represented exactly. Aggregation, filtering, sorting, replay, and serialization never use
floating-point money. YNAB milliunits must convert exactly to the profile's scale, or the
import fails. Negative and zero amounts are valid values; missing amounts are rejected instead
of becoming zero.

Aggregations keep `(currency, scale)` partitions separate. Deterministic ordering and explicit
tie-breaks keep navigation and exports reproducible. The `internal/analytics` package knows
nothing about SQLite, journal storage, credentials, or HTTP.

[Query filtering][source-2] is part of the product contract:

- Ordinary browser view search is a case-insensitive regular expression over merchant and
  category names.
- Date ranges and drill-downs ("drills", narrowing a view to one merchant, category, group, or
  account) apply to the requested analytical state and identify targets by stable entity ID.
- The hidden filter applies to grouped and transaction views alike, so lists, bulk edits, and
  filtered exports cover the rows on screen. A row with a staged hide keeps its place until the
  commit, and editing a whole merchant still changes its hidden transactions.
- The transfer filter has its own predicate; provider-derived hidden state is not a substitute.
- MCP literal search and Amazon product search are explicit application request variants, not
  changes to ordinary regular-expression search.

Named behavior tests and query types are authoritative for individual edge cases.

## Committed and effective state

Moneyflow separates saved data from staged changes:

- **Committed state** is the saved data in the profile's main SQLite tables.
- The **journal** is the durable, ordered list of staged edits saved in SQLite before you
  commit.
- **Effective state** is the snapshot produced by replaying the active journal entries onto
  committed state.
- **Projections** are the grouped summaries and transaction lists computed from effective
  state.
- **Folding** applies the active journal entries to committed SQLite tables in one atomic
  transaction.

`internal/domain` defines stable entities and [typed operations][source-4]. `internal/replay`
computes effective state from committed rows and the active journal prefix (the operations
before the undo cursor). `internal/app` uses effective state to build projections and validate
new edits:

```text
committed rows + journal operations before cursor = effective snapshot
```

The journal cursor counts active operations; it is not a sequence number, and sequence gaps
after journal rewrites are valid. Undo moves the cursor back and redo moves it forward.
Staging a new edit while the cursor sits behind the journal head permanently discards the redo
tail (the undone operations ahead of the cursor). Bulk edits remain a single undo unit.

Operation payloads identify stable local targets and carry the forward data needed for replay.
Transaction-targeted edits store their resolved local transaction IDs so replay never re-runs
the user's search or selection. Structural operations, such as merging one merchant into
another, target an entity and sweep its current membership during replay. That distinction
matters when a provider refresh introduces new transactions into a pending merge source.

Moneyflow allows three runtime journal rewrites:

- Truncating the redo tail when a user stages a new edit behind the cursor.
- Double-hide cancellation (matching Python behavior): toggling hide on pending toggles removes
  the applicable pending toggle effects, shrinks partial batches, drops empty operations, and
  adjusts the active cursor. It runs as a revision-checked mutation rather than adding a second
  compensating undo unit.
- Provider-refresh rebase, which adjusts staged edits when a remote refresh changes underlying
  rows.

Staged transaction deletion removes rows from effective state while remaining undoable. A local
commit folds the active journal prefix into committed tables atomically, discards redo history,
and clears pending history. The invariant is that freshly loaded committed state equals the
pre-fold effective snapshot, including structural entity retirements. Provider write-back uses
a response-adjusted version of this invariant described in [Providers](providers.md).

The profile's `audit.jsonl` file beside `moneyflow.db` keeps edit evidence after the journal
and provider write batch clear. Store mutations serialize file appends under the SQLite write
lock. Moneyflow writes a durable intent record before dispatching to a provider or running a
local fold, then writes separate records for provider responses and completed database commits.
The audit file and SQLite database are not one atomic transaction. A missing completion marker
means completion is unconfirmed, not that it is safe to retry a remote request. See
[Inspect past edits](../config/caching.md#inspect-past-edits) for inspection and retention.

## Stable identities and bookmarks

Transactions, merchants, accounts, categories, and groups carry stable local IDs. External
provider IDs live in separate mapping tables; display labels are never primary keys. Collision
allocation preserves distinct provider identities instead of silently merging them. Retired IDs
are never reused.

Known drill identities survive entity retirement and process restarts. Renaming a stable entity
keeps its drill-down view populated and updates its label. A historically known retired
identity produces an ordinary empty view, while a syntactically valid identity with no history
in the profile returns an invalid-view error. Identity registry entries can outlive the pending
edits that first introduced them; committing is not the only durable writer of identity
bookkeeping.

Deleting an imported transaction retains its external mapping. If the provider later returns
the same external ID, Moneyflow restores the same local ID; a new external ID receives a new
local ID.

## Revisions and concurrency

[Profile service][source-5] revalidates the profile revision before reusing cached effective
state. Mutation-time `expected_revision` checks run authoritatively inside the SQLite write
transaction; any pre-check against cached state is only a fast failure path. Target resolution
computed from a snapshot is valid only if that write transaction's revision check succeeds.

SQLite locking serializes writes while revision checks prevent semantically stale actions;
neither replaces the other. Store errors leave the transaction rolled back and report the
current revision only when Moneyflow can read it safely. Never automatically replay a user
action that failed with a revision conflict or store-busy error. Selection revalidation is
exact: if Moneyflow cannot resolve every selected target, it clears the selection and announces
the failure rather than applying an edit to an accidental partial subset.

Provider refresh generation, write-batch version, and lease expiry are separate counters with
separate jobs. Operational polling and lease maintenance never increment the semantic profile
revision, so they do not invalidate analytical caches.

A pause, resume, or reconcile request names its batch by version alone. Each batch therefore
starts in its own version range, taken from the revision it was prepared at, so a request kept
from an earlier batch is refused instead of acting on a later one.

## Profiles, files, and recovery

[Profile catalog][source-6] discovers per-profile manifests under the catalog root.
`MONEYFLOW_HOME` selects that root; the default is `~/.moneyflow`. Before creating, locking, or
writing anything, `home.ResolveRoot` refuses any root that contains a top-level
`accounts.json`, `config.yaml`, `credentials.enc`, `merchants.json`, or `moneyflow.log`. The
retired Python app wrote those files and Go never does. Python also stored
`profiles/<account-id>/` folders that would collide with Go's nested profiles.

New profiles live under `profiles/<opaque-id>/`. A root-level legacy Go database stays in
place, and downstream code receives its root directory like any other profile. When that root
profile receives its manifest, Moneyflow names it after its provider (`Monarch`, `YNAB`,
`SimpleFIN`, `Amazon`, `Local`, or `CSV`), appending " 2", " 3", and so on when another profile
already uses that name. Before a manifest exists, the catalog lists it under that provider
name, using `Local` for an unbound database or `Unknown profile` when its provider cannot be
read. Profiles created through **Add profile** take the name the user enters.

`moneyflow profile rename` changes only the manifest's display name while keeping the profile
ID, provider binding, data, and credentials intact. A profile can take a different
capitalization of its own name, while colliding with another profile's name fails. Rename holds
an exclusive catalog lock and a shared profile lock, so it fails as busy when another process
holds the catalog or holds the profile exclusively (such as during import, export, or
recovery). Running `moneyflow web` and `moneyflow mcp` processes that have the profile open
keep working.

Profile lookup matches ID or key first, then a unique normalized display name. Without an
explicit profile choice, non-interactive CLI commands use the sole persistent profile only when
exactly one exists. Interactive commands show the profile selector.

Temporary demo and fixture profiles are unregistered and never reuse the default financial
profile. The web selector's demo lives in a `moneyflow-v2-demo-*` directory under the private
catalog root, so it does not require a private system temporary directory. The web server keeps
that demo open, never idle-closes it, and deletes it on shutdown. While open, the demo holds a
shared profile lock on its directory. At startup, the web server removes a leftover demo
directory only when it can acquire an exclusive profile lock on it and the directory is at
least 10 minutes old, so demos left by crashed servers disappear while active or newly created
demos remain.

[Home locks][source-7] use operating-system advisory locks rather than marker files. Always
acquire locks in order: catalog lock first, then profile lifecycle lock, then the
operation-specific lock (import or export). Import and export are independent operations under
lifecycle protection; never acquire the catalog lock while holding a lifecycle lock. SQLite
operation **leases** (time-bounded rows in SQLite that coordinate background network workers
across processes) serve network workers, not file recovery. Unlike OS advisory locks, leases
are not released automatically when a process dies.

Canceling a newly created, pristine profile writes a durable retirement byte to its lifecycle
lock file before releasing the lock. New lock holders reject retired profiles. This lets Windows
close the lock file before moving the directory for deletion without allowing stale commands to
reopen it. Profile locks never recreate a missing root. If cleanup fails after retirement,
catalog discovery hides the leftover directory rather than reopening it or automatically
retrying deletion.

SQLite uses `STRICT` tables, integer money, WAL mode, bounded busy handling, and
`synchronous=FULL`. Runtime connections allow up to 256 MiB of memory-mapped reads (`mmap`) to
reduce file-read overhead while leaving integrity checks and durable writes unchanged. A
mapped-file I/O error can terminate the process instead of returning a normal read error; see
[SQLite's mmap tradeoffs](https://sqlite.org/mmap.html).

The current schema distinguishes omitted category changes from explicit category clearing in
durable write items and results. Provider transfer restrictions are stored as separate
committed facts keyed by local transaction or merchant ID. SQLite triggers reject missing
owners and clean up deleted or retired owners; refresh replaces these restriction facts
atomically and increments the semantic revision when they change.

SQLite databases are not application-encrypted. Credentials are encrypted separately, so
private directory and file permissions remain important. Use the existing `internal/home`
helpers for atomic publication and cleanup.

[Recovery][source-8] requires exclusive lifecycle ownership. The web server's profile cache
must close its own service before running recovery instead of contending against its own shared
lock. **Recreate profile** backs up the old database and its WAL/SHM sidecar files on the same
filesystem, installs a pristine schema, and preserves credential and session files. It does not
migrate data or silently reconnect and import.

Recovery markers support idempotent roll-forward. Backup-file presence distinguishes an unmoved
old main database from a newly installed file, so Moneyflow never silently opens a partially
moved database as a healthy profile. Newer-schema profiles require a newer application;
recovery never offers to erase them as an ordinary incompatibility fix.

Source and test entry points: [schema installation][source-9], [profile.sql][source-10],
[replay equivalence tests][source-11], and [catalog recovery tests][source-12].

## JSONL profile transfer

[The transfer format][source-13] carries typed saved records in a versioned JSONL document with
a header and a required record-count footer. Its format version describes the interchange
contract, not a database schema version. Exact decimal amounts, minor units, currency, and
scale must agree. Known drill identities, deletion records, provider lineage, YNAB splits and
restrictions, and Amazon and CSV source records survive alongside committed entities and
transactions. See
[Transfer a Go profile with JSONL](../getting-started/transition.md#transfer-a-go-profile-with-jsonl)
for commands, limits, exclusions, and remaining Python bridge requirements.

[SQLite transfer][source-14] reads source records and checks export eligibility in one read
transaction. The CLI holds an exclusive profile lifecycle lock and opens the source with the
read-only, source-compatible opener, so it never initializes or repairs the source. Active
pending edits, unfinished write batches, and unexpired provider-operation leases block export.
File publication never replaces an existing destination file.

Import decodes and validates the full file before reserving a fresh catalog profile. The
catalog holds its locks while SQLite installs saved state atomically and
[the application][source-15] reloads the profile to compare counts and exact per-currency
totals. Only successful population and verification permit manifest publication. Domain
identities are preserved, the catalog profile ID is new, and no credentials, journal entries,
or resumable provider work are copied. No network refresh runs during transfer.

[source-1]: https://github.com/wesm/moneyflow/blob/main/internal/domain/money.go
[source-2]: https://github.com/wesm/moneyflow/blob/main/internal/analytics/filter.go
[source-4]: https://github.com/wesm/moneyflow/blob/main/internal/domain/operations.go
[source-5]: https://github.com/wesm/moneyflow/blob/main/internal/app/profile_service.go
[source-6]: https://github.com/wesm/moneyflow/blob/main/internal/profilecatalog/catalog.go
[source-7]: https://github.com/wesm/moneyflow/blob/main/internal/home/lock.go
[source-8]: https://github.com/wesm/moneyflow/blob/main/internal/profilecatalog/recovery.go
[source-9]: https://github.com/wesm/moneyflow/blob/main/internal/store/sqlite/initialize.go
[source-10]: https://github.com/wesm/moneyflow/blob/main/internal/store/sqlite/schema/profile.sql
[source-11]: https://github.com/wesm/moneyflow/blob/main/internal/replay/replay_equivalence_test.go
[source-12]: https://github.com/wesm/moneyflow/blob/main/internal/profilecatalog/recovery_test.go
[source-13]: https://github.com/wesm/moneyflow/blob/main/internal/profiletransfer/format.go
[source-14]: https://github.com/wesm/moneyflow/blob/main/internal/store/sqlite/profile_transfer.go
[source-15]: https://github.com/wesm/moneyflow/blob/main/internal/app/profile_transfer.go
