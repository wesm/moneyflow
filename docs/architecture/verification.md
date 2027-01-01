# Verification and test data

Read this page to see which automated test suites guard Moneyflow's contracts, how to run
them, and what rules apply when adding new tests. Every automated gate tests behavior against
synthetic data: temporary SQLite profiles, synthetic provider HTTP servers, and the real
application service, HTTP API, MCP server, and browser code.

## What remains a contract

Use synthetic fixtures, including [duplicate_transactions.json][source-1], to test accounting,
matching, and data preservation without touching personal profiles.

Application, API, and browser tests verify editing, undo and redo, review, provider recovery,
focus management, password masking, and responsive layout. Export tests read back typed rows
and metadata. None of these gates requires Python Moneyflow.

## Verification commands

`Makefile` and `AGENTS.md` own the required commands. The main gates are:

| Command | Checks |
| --- | --- |
| `make verify-go` | Go formatting, then `test`, `test-mcp`, `test-store`, `test-provider`, `test-provider-write`, `vet`, and `lint` |
| `make test-race` | All Go tests under the race detector |
| `make verify-web` | Generated API client, types, lint, formatting, unit tests, dependency audit, embedded assets, `test-editing-go`, and the Playwright suite |
| `make test-export` | Parquet, CSV, and SQLite export formats |
| `make test-amazon`, `make test-amazon-e2e` | Amazon import, reimport, matching, product search, and the browser import flow |

Always inspect test output after changing gate wiring or `-run` filters; a pattern that
matches zero tests passes without verifying anything.

Ordinary tests run against temporary profiles and synthetic HTTP transports. Live provider
tests are explicitly opt-in, so disable any inherited shell opt-in during ordinary checks.
Read-only live access never authorizes writes to real financial accounts.

Performance gates measure local accounting, planning, import, and SQLite work at realistic
sizes (100K rows). Under noisy host load, separate timing-sensitive gates from functional and
race tests using `MONEYFLOW_SKIP_PERF=1`, and report which timing checks were skipped or rerun
in isolation. Never weaken a financial-correctness assertion to make a timing check pass.

## What the provider and MCP suites cover

### YNAB write-back and browser workflows

YNAB write tests drive the real HTTP adapter against synthetic servers and run the shared
durable worker against temporary SQLite profiles. They cover:

- Explicit category clearing, approval and split preservation, transfer restrictions, quota
  waits, uncertain updates, failed reconciliation, confirmation, and stable-ID restoration.
- 100K-row write gates for both Monarch and YNAB; the YNAB gate mixes deletion and category
  clearing and compares application finalization against the store oracle.
- Browser workflows covering YNAB unlock, `w` followed by Enter commit, and post-commit
  refresh. Chromium runs the full Playwright suite; Firefox and WebKit run the `@smoke` tests.
  See [Test the browser UI](../development/ui-testing.md).
- Regression cases for missing or null zero-scale declarations, vault replacement between read
  requests and before ordinary or confirmed folds, failed vault-save re-entry, MCP unlock lock
  contention, live destination-payee rejection before `PUT`, and cross-group returned-ID
  conflicts.

### MCP protocol, editing, taxonomy, and export

- **Protocol and editing:** MCP tests exercise the `2026-07-28` discovery, tool-call,
  resource, and private-cache contracts through the real HTTP handler and SDK as well as the
  real `stdio` subprocess. Editing tests use temporary SQLite profiles to compare preview and
  staging, and cover atomic invalid batches, revision conflicts, explicit merchant merges,
  bounded whole-merchant previews, hide cancellation, deletion and undo, YNAB restrictions,
  and durable intent after a provider deletion failure. No live writes are implied.
- **Taxonomy (`manage_category` and `manage_category_group`):** Tests cover every action
  through MCP, side-effect-free previews, protected and invalid targets, explicit
  replacements, colliding rename rejection, and stale revisions. They verify transaction and
  entity window bounds independently, hidden membership, pristine revision-zero creation,
  staged parent and category creation, undo and redo, and Amazon local commit across SQLite
  reopen. The `stdio` subprocess test also creates and commits a group. Provider profiles
  reject taxonomy changes in both dry-run and staging paths.
- **Reconciliation controls:** Tests reject zero revisions and batch versions against real
  unfinished write batches and process-local confirmation candidates. Rejections leave the
  batch, revision, provider fetch count, and confirmation token unchanged, and valid follow-up
  requests still complete.
- **Server-side export:** Tests drive the real SDK and exporter over both `stdio` and
  authenticated HTTP subprocess calls. They check committed-only rows after staged deletion,
  exact negative CSV amounts, execution revision and exclusion metadata, format dispatch,
  lock-free preview, export contention, empty and error results, cancellation cleanup, and
  export without running or altering an unfinished provider batch. Filtered export tests cover
  inclusive date and amount bounds, literal merchant matching, category ID and label,
  committed taxonomy despite pending renames, visibility, invalid combinations, empty results,
  recorded filter metadata, and complete output beyond the 1,000-row transaction-read window.

### Writing new tests

Use Testify and existing test helpers. Write behavior tests that exercise owned application
contracts. Do not write tests that assert removed files stay absent, that Makefile text
contains a word, or that an upstream JSON or SQLite library can round-trip its own values.

## Updating the architecture docs

When behavior changes, update the relevant architecture page and its focused tests in the same
change. Keep links to source entry points accurate without mirroring every type, constant, or
SQL column into prose. Keep lasting decisions and current limitations in the owning guide, and
use Git history for implementation chronology.

Generated screenshots and `internal/web/dist` remain git-ignored outputs. Durable visual
assets, if retained, belong on a separately managed orphan-assets branch. Never put personal
financial data in test fixtures, documentation, screenshots, or commit messages.

[source-1]: https://github.com/wesm/moneyflow/blob/main/testdata/fixtures/duplicate_transactions.json
