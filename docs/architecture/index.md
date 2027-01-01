# Architecture

Moneyflow is one Go program that serves a browser interface, a Model Context Protocol (MCP)
server, and a command-line interface (CLI) over one shared application service, exact integer
money, and one SQLite database per profile. A Go host program can also embed the same service,
HTTP API, MCP tools, and refresh scheduler through the root `moneyflow` package. These pages
are the maintained reference for how the codebase fits together. Update them when the
implementation changes, and use Git history for chronology. An approved proposal becomes
architecture only when its implementation lands.

The retired Python application has its own
[architecture guide](https://github.com/wesm/moneyflow/blob/v0.11.1/docs/development/architecture.md).

## Reading map

- [State, accounting, and storage](state-and-storage.md): exact money, identities, pending edit
  journals, revision checks, profiles, recovery, local commits, and JSONL transfer.
- [Providers and data movement](providers.md): refresh, durable write-back, file imports,
  reconciliation, Amazon matching, and export.
- [Interfaces and process boundaries](interfaces.md): the browser, HTTP API, MCP server,
  onboarding, embedding in another Go program, and credentials.
- [Verification](verification.md): behavioral test coverage, synthetic fixtures, and
  performance gates.
- [Architecture decisions](decisions.md): reasons for the current design and deliberate
  differences from Python.
- [Go cutover](cutover.md): current capabilities and the remaining gates before Go fully
  replaces Python.
- [Website and publishing](website.md): static site build, Markdown copies, `/llms.txt`, and
  deployment.

## What each profile kind does

When you commit edits on a local-only profile, Moneyflow folds the pending edits into committed
SQLite tables in one atomic transaction. Monarch and YNAB profiles write reviewed edits back to
the remote provider through a durable write batch.

| Profile kind | Data input | Commit behavior |
| --- | --- | --- |
| Local or demo | Synthetic fixture or existing local SQLite state | Atomic local commit |
| Monarch | Connect; full or month-to-date first import; scheduled (every 6 hours) and manual 90-day refresh; full refresh on request or every 30 days | Durable remote updates and deletion |
| YNAB | Connect, full import, coherent full budget refresh (every 6 hours when unlocked) | Durable payee and category updates and deletion, after explicit unlock |
| Amazon | Explicit CSV file or directory import | Local commit; no outbound Amazon requests |
| Bank CSV | Explicit Chase file or directory import | Local commit that preserves local overrides across reimports |
| SimpleFIN (experimental) | Connect and additive refresh (every 24 hours) | Local commit; no remote writes |

[SimpleFIN](../guide/simplefin.md) imports newly posted transactions and commits edits locally;
live-bank validation is pending. YNAB split details are kept on their parent row, not as
independent analytical rows or editable split lines. [YNAB write-back](providers.md#ynab) uses
the shared background write worker, browser onboarding, and explicit MCP `--unlock`, which
configures the unlocked runtime without starting network work. Synthetic HTTP and workflow
tests do not claim live-write verification against a real budget. The sole installed schema
version is `CurrentSchemaVersion` in [initialize.go][source-1].

## Package ownership

```text
cmd/moneyflow             Cobra CLI commands and process lifetime (standalone)
moneyflow (root package)  Instance for a host Go program (embedded)
    |    both wire providers through internal/assembly
    |
    +-- HTTP API & web UI (internal/api, internal/web, web/)
    +-- MCP server (internal/mcp)
              |
              v
         internal/app    sessions, views (projections), edit planning, orchestration
          /    |     \
         v     v      v
   analytics  replay  store contracts <--- store/sqlite
         \     |      /
          internal/domain

internal/app consumes provider contracts implemented under internal/provider/.
File parsing belongs to internal/importer/amazon and internal/importer/bankcsv;
internal/app owns reconciliation.
internal/amazonimport coordinates Amazon import lifetime; cmd/moneyflow coordinates bank CSV files.
internal/profilecatalog and internal/onboarding own discovery, recovery, and setup attempts.
internal/profilepool keeps opened profile services shared and evictable for the web server and Instance.
```

The dependency rules matter more than the number of directories:

- Accounting and analytics consume Go values and slices, never SQL rows or provider responses.
- SQL and driver code stay inside `internal/store/sqlite`.
- Store and provider packages do not import each other; `internal/app` combines them.
- Interface adapters (`internal/api` and `internal/mcp`) submit actions through `internal/app`.
  They never query SQLite, run accounting, authenticate directly, or write provider data
  themselves. Command factories and `internal/assembly` wire concrete implementations.
- A provider network call never runs inside a SQLite transaction.
- A read transaction never stays open while rendering or waiting for input.
- The root embedding package (`github.com/wesm/moneyflow`) must not import `cobra`, `cmd/`, or
  `internal/web`. The `embed-consumer` CI job checks this rule.

[Architecture tests][source-2] enforce these package boundaries. The concrete
[provider contracts][source-3] model the capabilities shipped today; they are not a generic
plugin framework.

## Implementation rules

- Moneyflow builds without CGO so binaries stay portable across Linux, macOS, and Windows.
- Accounting uses signed integer minor units with explicit currency and scale.
- SQLite is the source of truth for each profile, storing committed data, pending edits (the
  journal), and recovery state.
- Schema changes are install-only: Moneyflow refuses an incompatible database and leaves its
  data intact. There are no database or journal-payload migrations.
- [JSONL transfer](../getting-started/transition.md) moves Go data into fresh profiles. The
  Python source exporter is not built yet.
- Business behavior is shared across the browser, MCP, and CLI, while presentation can differ.
  Changes to business rules need focused behavior tests.

[source-1]: https://github.com/wesm/moneyflow/blob/main/internal/store/sqlite/initialize.go
[source-2]: https://github.com/wesm/moneyflow/blob/main/internal/provider/architecture_test.go
[source-3]: https://github.com/wesm/moneyflow/blob/main/internal/provider/provider.go
