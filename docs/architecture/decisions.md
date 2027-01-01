# Architecture decisions

This page lists the key design choices in Go Moneyflow, the reason for each choice, and the
page that owns its contract and limitations.

| Decision | Reason and owning page |
| --- | --- |
| Exact integer money in plain Go | Keeps builds portable and arithmetic exact without a dataframe engine; [State and storage](state-and-storage.md) |
| One shared application service (`internal/app.Service`) | Ensures the browser, MCP, and CLI enforce the same accounting, validation, and provider rules without duplicating business logic; [Interfaces](interfaces.md) |
| SQLite committed state plus a durable edit journal | Makes undo work by replaying pending edits, lets pending edits survive restarts, and lets local commits apply in one atomic transaction; [State and storage](state-and-storage.md) |
| Stable local entity IDs and external provider mappings | Allows display labels to change while retired entities and saved drill-down views stay coherent; [State and storage](state-and-storage.md) |
| Complete or windowed snapshot reconciliation for Monarch and YNAB | Gives refresh a coherent snapshot of provider state; [Providers](providers.md) |
| Revision and generation checks alongside OS locks and leases | Locks serialize storage access while semantic counters reject stale work; [Providers](providers.md) |
| Explicit subcommands (`web`, `mcp`, `profile`, `provider`) | Gives each interface and administrative task a sibling Cobra command with standard `--help`; [Interfaces](interfaces.md) |
| Filesystem profile catalog and shared onboarding coordinator | Runs discovery, recovery, and provider setup across the browser and CLI without Cobra-only credential logic; [Interfaces](interfaces.md) |
| Durable remote write batches with per-item results | Prevents a restart from losing track of writes the provider already accepted; [Providers](providers.md) |
| Staged deletion and exact duplicate matching | Keeps destructive changes behind explicit review instead of immediate side effects; [State and storage](state-and-storage.md) |
| Committed-only exports | Makes exported files unambiguously reflect committed state even when the current view shows pending edits; [Providers](providers.md) |
| Amazon data stored in the ordinary profile model | Avoids a parallel database and preserves local edits through deterministic reimport; [Providers](providers.md) |
| MCP stages edits before explicit commit | Routes AI assistants through the same review journal and durable write machinery as the browser, never direct remote writes; [Interfaces](interfaces.md) |
| YNAB coherent snapshot reads before writes | Keeps exact milliunits and retained split facts consistent across imports; [Providers](providers.md) |
| YNAB writes reuse durable batches | Sends fresh minimal `PUT` updates that preserve approval status and unrelated fields, and uses exact payee IDs to avoid payee-name ambiguity; [Providers](providers.md) |
| Additive SimpleFIN import | Preserves saved rows and local edits because limited feed history cannot establish deletion; [Providers](providers.md#simplefin) |
| JSONL transfer into fresh profiles, with no database migrations | Preserves committed data without rewriting the source database in place; [Moving from Python to Go](../getting-started/transition.md) |
| Source claims and sticky local CSV overrides | Lets corrected bank exports retire obsolete unedited rows without erasing user edits or resurrecting deletions; [Providers](providers.md#bank-csv-import) |
| One current Go site and a frozen Python archive | Gives readers instructions that match the application they installed; [Website and publishing](website.md) |
| One currency per web view, with no currency conversion | Keeps totals exact because mixing currencies would require exchange rates Moneyflow does not store; [Web interface](../guide/web.md#multiple-currencies) |
| Charts read committed insights through one `Service.Insights` method | Keeps browser charts and MCP `get_insights` aligned, and prevents pending edits from shifting charts before commit; [Interfaces](interfaces.md#web) |
| Hand-written Svelte charts instead of a chart library | LayerChart and its d3 dependencies shipped about 116 KB brotli of lazy chunks, more than the rest of the app, when measured before the redesign; [Interfaces](interfaces.md#web) |
| One embeddable root Go package beside the CLI | Lets a Go host program run the same HTTP API, MCP tools, and refresh schedule without spawning a second process; [Embedding Moneyflow](../development/embedding.md) |

## Deliberate differences from Python

Exact accounting and keyboard-driven cleanup remain product contracts. See
[Verification](verification.md) for their behavioral coverage.

Go deliberately adds or changes these behaviors:

- Redo support, and uniformly staged category and category-group operations.
- Durable pending edits that survive restarts instead of unsaved-data quit warnings.
- Staged transaction deletion.
- Stable-identity renames and persistent drill-down bookmarks.
- Durable partial provider write results.
- Help text that describes only the operations actually available for the current view and
  provider.
- Monarch case-collision allocations that keep distinct provider merchant IDs separate.
- Point-in-time Amazon taxonomy cloning, atomic validation of active rows on import, and the
  15-unit fuzzy-match minimum carried over from Python's code.
- An MCP server that defaults to read-only, stages writes, returns exact money strings, and
  exposes explicit commit and batch controls.

These choices are documented where they run rather than collected as release notes.

## Runtime activation

The YNAB writer runs in the browser after you unlock the vault in the profile selector. In MCP,
explicit `--unlock` prompts on the controlling terminal and keeps runtime activation separate
from write authorization (`--allow-write`) and network operations. Synthetic
request-preservation tests do not replace separately authorized live writes.
