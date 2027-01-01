# MCP server

`moneyflow mcp` exposes one saved profile to an AI assistant such as Claude through the Model
Context Protocol (MCP). The assistant can search transactions, read spending summaries and
chart insights, and export committed data. With `--allow-write`, it can also preview, stage,
undo, redo, and commit reviewed edits using the same exact money, pending journal, and durable
provider writer as the browser app.

The server is read-only by default. It never refreshes providers on a schedule and never
resumes an unfinished provider write automatically at startup. Read
[Use Moneyflow with an agent](agents.md) for safety rules, and
[install Moneyflow](../getting-started/installation.md) and
[create a profile](../getting-started/quickstart.md#add-your-own-data) first.

## Connect an MCP client

Select one profile by its exact display name or profile ID:

```bash
moneyflow mcp --profile PROFILE_NAME_OR_ID
```

For clients using the default standard input/output (stdio) transport:

```json
{
  "mcpServers": {
    "moneyflow": {
      "command": "/path/to/moneyflow",
      "args": ["mcp", "--profile", "PROFILE_NAME_OR_ID"]
    }
  }
}
```

Moneyflow writes MCP frames to standard output and counts-only diagnostics to standard error.
Diagnostics never include merchant names, notes, search text, provider IDs, or tokens.

### Unlock YNAB

YNAB profiles open offline by default. Pass `--unlock` to unlock the profile's encrypted vault
for that MCP process. The masked prompt asks for your **Moneyflow vault password** (not your
YNAB personal access token) on the controlling terminal, never through MCP stdin/stdout.
Unlocking does not enable write tools, fetch data, or resume a pending write batch; add
`--allow-write` separately to allow staged edits and commits.

GUI-launched stdio clients usually have no controlling terminal. Start the HTTP server in a
terminal instead and connect your client to the [authenticated HTTP endpoint](#authenticated-http):

```bash
moneyflow mcp --profile PROFILE_NAME_OR_ID --unlock --allow-write --transport streamable-http
```

Never put passwords in client config files or tool arguments. Restarting the server or
replacing the vault requires another explicit unlock. `--unlock` does not connect a new YNAB
profile; run `moneyflow provider connect ynab` first. A missing vault, wrong password, or
mismatched plan binding stops startup.

## Read and write access

Without `--allow-write`, Moneyflow registers 18 tools (the read tools below plus the two
[export tools](#server-side-export)) and five resources. All money values return exact decimal
strings and signed integer minor units, never floating point.

Every tool accepts an optional `profile` argument. On a standalone MCP server, it accepts only
the opened profile's ID; any other value returns `profile_not_found`.

### Read tools

| Tool | Purpose |
| --- | --- |
| `search_transactions` | Search effective transactions with case-insensitive literal text across merchant, category, notes, and `original_statement`. |
| `get_transactions` | Return a filtered window of effective transactions. |
| `get_spending_summary` | Summarize effective expenses by category or merchant. |
| `get_insights` | Return chart data for one view; see [Chart insights](#chart-insights). |
| `get_categories` | List active category groups and categories. |
| `get_merchants` | List active merchants and exact totals, optionally filtered by case-insensitive `query` and/or exact `merchant_id` (both must match when combined). |
| `get_account_info` | Return credential-blind local profile information. |
| `get_uncategorized_transactions` | Return effective uncategorized transactions (including provider uncategorized categories and hidden rows), optionally filtered by inclusive `start_date`, `end_date`, and `merchant`. |
| `find_duplicates` | Group likely duplicate committed transactions; see [Find duplicates](#find-duplicates). |
| `get_amazon_order_details` | Return effective details and bounded Amazon enrichment for one transaction. |
| `get_transaction_details` | Return effective details for one transaction. |
| `review_changes` | Return bounded active and redo journal summaries. |
| `get_commit_status` | Return durable provider-write status without provider I/O. |
| `refresh_data` | Start one explicit provider refresh when available; see [Refresh provider data](#refresh-provider-data). |
| `get_refresh_status` | Return process-local provider refresh status. |
| `confirm_refresh_deletions` | Confirm one process-local provider deletion candidate. |

`refresh_data` and `confirm_refresh_deletions` work without `--allow-write`, but they modify
the local profile by importing provider data or removing local rows the provider no longer
lists.

Effective reads apply pending edits (including `get_transaction_details` and
`get_amazon_order_details`). Committed reads ignore pending edits until you commit:
`find_duplicates`, `get_insights`, and server-side exports read committed state.

Five resources expose the same JSON documents as the matching read tools:

| Resource | Contents |
| --- | --- |
| `moneyflow://account` | Credential-blind local profile information |
| `moneyflow://categories` | Active category groups and categories |
| `moneyflow://merchants/top` | Top 50 effective merchants by transaction count |
| `moneyflow://spending/monthly` | Current calendar month's effective spending by category |
| `moneyflow://transactions/recent` | Up to 50 recent effective transactions, including hidden rows |

### Find duplicates

`find_duplicates` uses the same rule as [duplicate review](editing.md#review-possible-duplicates)
in the browser: matching date, signed amount, currency, scale, account, and case-insensitive
merchant name over committed transactions (including hidden rows). Pass `start_date` and
`end_date` together to narrow dates. Transfers are excluded unless `include_transfers` is
`true`.

Groups are ordered newest first. `offset` and `limit` (1–400, default 50) select groups. Each
response holds at most 400 transactions and only complete groups, so `group_window.returned`
may be smaller than `limit`; continue from `offset + returned`. A single group with more than
400 transactions returns `invalid_operation`.

Rows return committed values with `pending_edit: true` when a staged edit touches the
transaction. A match is a suggestion, not proof. To act on a duplicate, stage
`delete_transactions` or `toggle_transactions_hidden` with its ID and commit after review.

### Staged editing

Enable editing and commit tools explicitly:

```bash
moneyflow mcp --profile PROFILE_NAME_OR_ID --allow-write
```

Follow this sequence for every edit:

1. Call an editing tool with `dry_run: true` to validate targets and get a bounded preview
   without changing the journal.
2. Call the same tool without `dry_run` to stage one revision-checked journal operation.
3. Inspect with `review_changes`, or adjust with `undo_changes` and `redo_changes`. Passing
   `operation_id` to `review_changes` lists that operation's transactions newest first with
   date, merchant, category, hidden state, and exact `money` (`amount`, `amount_minor`,
   `currency`, `scale`).
4. Call `commit_changes` with both `expected_revision` and `reviewed_revision` from the review.

In `review_changes`, a hide operation shows `before` and `after` as `Visible` and `Hidden` (or
`Hidden` and `Visible` when unhiding).

Staging, undo, and redo require the current `expected_revision`. On `revision_conflict`, read
current state and review again; never resend an edit automatically.

### Editing tools

| Tool | Targets and effect |
| --- | --- |
| `update_transaction_category` | One `transaction_id` and a category ID or name. |
| `batch_update_category` | `transaction_ids` and a category ID or name. |
| `reassign_transactions_merchant` | `transaction_ids` and either an existing `merchant_id` or `new_merchant_label`. If `new_merchant_label` collides, the error returns `conflicting_merchant_id` to pass as `merchant_id`. |
| `rename_merchant` | Whole `merchant_id` and `new_label`. A collision returns `conflicting_merchant_id` and requires explicit `merge_destination_id`. |
| `toggle_transactions_hidden` | `transaction_ids`. Hides visible rows in a mixed selection; otherwise flips hidden state. Cancels pending hide toggles only when they changed every target. |
| `delete_transactions` | `transaction_ids`. Stages an undoable deletion without contacting any provider. |
| `manage_category` | Create, rename, move, merge, or delete a category on a local, Amazon, bank CSV, or SimpleFIN profile. |
| `manage_category_group` | Create, rename, merge, or delete a category group on a local, Amazon, bank CSV, or SimpleFIN profile. |

On Monarch profiles, both merchant tools refuse a destination
[whose name another active merchant shares ignoring case](editing.md#rename-a-merchant). They
return `provider_write_unsupported`, and `detail` names the merchant; combine the two in
Monarch first.

Every editing tool takes `expected_revision` and optional `dry_run`. `transaction_ids` accepts
1–100 unique IDs. Any invalid or unsupported target rejects the whole call atomically.
`rename_merchant` can affect more than 100 transactions: `affected_count` gives the full count
while `changes` previews at most 100 (use `review_changes` target windows for larger edits).

Deletion previews set `after: null`. A dry-run new merchant ID is provisional; use the ID from
the staged result in follow-up calls. Never blindly resend `toggle_transactions_hidden`; read
the current revision and pending state first.

Provider restrictions apply during both preview and staging: YNAB refuses hide and transfer
edits, and Monarch and YNAB refuse taxonomy management.

### Categories and groups

Call `get_categories` for stable IDs and the current revision. `manage_category` and
`manage_category_group` require `--allow-write`, `expected_revision`, and `action`. Revision
`"0"` is valid on a pristine local profile.

| Action | `manage_category` fields | `manage_category_group` fields |
| --- | --- | --- |
| `create` | `label`, `group_id` | `label` |
| `rename` | `category_id`, `label` | `group_id`, `label` |
| `move` | `category_id`, `destination_id` (target group) | Not supported |
| `merge` | `category_id`, `destination_id` (surviving category) | `group_id`, `destination_id` (surviving group) |
| `delete` | `category_id`, `replacement_id` (required if in use) | `group_id`, `replacement_id` (required if it has categories) |

Merging or deleting reassigns transactions (for categories) or categories (for groups) and
never deletes transactions. Empty categories and empty groups delete without `replacement_id`.
Protected system entities cannot change. Unrelated fields for an action are rejected.

Creating or renaming onto a label already in use returns `invalid_operation` with a `detail`
ending in `That label already exists; use merge instead.`

Example preview of a category move (replace IDs and revision with values from `get_categories`):

```json
{
  "expected_revision": "7",
  "action": "move",
  "category_id": "category_example",
  "destination_id": "group_example",
  "dry_run": true
}
```

Inspect the preview, then send the same request with `"dry_run": false` to stage it. Results
return `entity_id`, `entity_changes` (ordered bytewise by stable ID, capped at 100),
`entity_window` (full count), `affected_count`, and `changes` (capped at 100, including hidden
rows). Created entities have `before: null`; merged or deleted entities have `after.retired: true`.
Creating an empty entity reports zero affected transactions and one new entity. Create rejects
caller-supplied IDs, and dry-run IDs are provisional. A newly staged group can immediately be
used as `group_id` for a staged category.

### Commit and recovery

Local, Amazon, bank CSV, and SimpleFIN commits fold the reviewed journal atomically. Monarch
and unlocked YNAB commits start the shared durable provider write batch. `get_commit_status`,
`pause_commit`, `resume_commit`, `stop_and_reconcile`, `get_reconcile_status`, and
`confirm_reconcile` inspect and control that batch.

An accepted `commit_changes` response can mean a provider batch is still running. Poll
`get_commit_status` and inspect `phase`. After a restart, check status and explicitly resume
eligible work; startup never resumes a batch. Pass the current batch version to control tools.
`stop_and_reconcile` discards failed and unsent edits from the batch and reloads provider data;
it does not undo writes the provider already accepted.

When a write finishes, `write` omits `phase` and sets `completed_at`. `total` and `completed`
keep the finished batch's counts until the profile changes again. A `write` object with neither
`phase` nor `completed_at` means no write completed at the current revision (including after
`stop_and_reconcile` discarded remaining edits).

If the background worker stops while the batch still reads as writing or reconciling, `write`
includes `run_failure` (`code` and `detail`). The batch becomes resumable after its 2-minute
lease expires. Standard error also logs `level=ERROR code=provider_write_stopped cause=<code>`
with codes only.

For an uncertain Monarch update, `resume_commit` checks the affected transaction on its
recorded date first to confirm an applied change or retry an unchanged one without fetching
full history. See [Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write).

### Audit warning

If Moneyflow saves changes but fails to write their completion entry to the
[audit log](../config/caching.md#inspect-past-edits), responses include `audit_warning` set to
`Changes saved, but the audit log could not record completion.`

- `commit_changes` reports it for local commits.
- For Monarch and YNAB, it usually appears in `get_commit_status` and `get_account_info`
  (inside the `write` object) once the background write finishes.
- `get_reconcile_status` and `confirm_reconcile` report it in `write` once a reconcile saves.
- `pause_commit` and `resume_commit` never return it.

Subsequent reads in the same process repeat the warning until the next saved commit or write
clears it. Do not resend the commit: the changes are already saved.

## Chart insights

`get_insights` returns the same committed chart data that powers the browser charts: KPIs with
prior-period comparisons, cash flow per chart period, spending/income composition, daily
calendar, and per-row trend series. Because it reads **committed** data only, it can differ
from effective transaction reads until you commit.

| Input | Meaning |
| --- | --- |
| `start_date`, `end_date` | Inclusive ISO dates (`YYYY-MM-DD`). Omit both for all time; one alone is invalid. |
| `currency`, `scale` | Required together when a profile has multiple currencies; otherwise default to its sole currency. |
| `group_by` | `merchant`, `category`, `group`, `account`, or `time`. Omit for a transaction view. |
| `merchant_id`, `category_id`, `group_id`, `account_id` | Filter to one entity each (equivalent to drilling in). |
| `search` | Case-insensitive regular expression over merchant, category, and (for Amazon profiles) product names. |
| `include_hidden` | With `group_by`, `false` excludes hidden rows from grouped counts (default `true`). Transaction views always include hidden rows, and hidden rows never contribute money. |
| `include_transfers` | Include the Transfers category group (default `false`). |
| `keys` | Up to 200 row IDs of the `group_by` dimension (counting repeats) to return trend series for. Invalid for `time` or transaction views. |
| `summary` | Include view-wide charts (default `true`). |

ID filters apply in the order merchant, category, group, account, and `group_by` groups what
remains. Grouping by a filtered dimension is invalid. Example charting two categories of one
merchant for August:

```json
{
  "start_date": "2026-08-01",
  "end_date": "2026-08-31",
  "merchant_id": "MERCHANT_ID",
  "group_by": "category",
  "keys": ["CATEGORY_ID_A", "CATEGORY_ID_B"]
}
```

Results include the standard header and revision plus `currency`, `scale`, `today`, `latest`,
`ranges`, `summary`, and `series`. Ranges follow the browser's [chart](web.md#charts) and
[comparison](web.md#compare-with-the-previous-period) rules. `ranges.context` orders the chart
periods for cash-flow and series values. Money values are objects with `amount`, `amount_minor`,
`currency`, and `scale`. `percent_tenths` and `share_tenths` are tenths of a percent.
`pending_count` counts bank-pending transactions, not pending edits.

An entity ID filter matching no transactions returns zeros rather than an error. Invalid input
returns `invalid_operation` with `detail` starting with `The insights request is invalid:`. An
empty profile with no `currency` returns that error because there is no default currency; pass
explicit `currency` and `scale` to receive zeros.

## Server-side export

`preview_export` reports the matching transaction count, revision, excluded pending-operation
count, and inactive redo-operation count without creating a file or taking the export lock. Its
counts describe that moment, not a locked snapshot.

`export_transactions` writes a `parquet` (default), `csv`, or `sqlite` file for the **full
committed profile** (including hidden rows), or for a filtered subset when you pass
`scope: "filtered"` and a `filter` object:

```json
{
  "format": "csv",
  "scope": "filtered",
  "filter": {
    "start_date": "2026-01-01",
    "end_date": "2026-12-31",
    "merchant": "Example Merchant",
    "include_hidden": false
  }
}
```

Filter fields match `get_transactions`: inclusive `start_date`/`end_date`, case-insensitive
literal `merchant` substring, `category_id` or normalized `category_label` (not both), exact
`min_amount`/`max_amount` strings with required `currency` and `scale`, and `include_hidden`
(default `true`). All supplied predicates must match. There is no `offset` or `limit`: every
matching committed row exports. An empty `filter` object matches the full committed profile.
`scope: "filtered"` requires `filter`; full scope rejects `filter`.

Pending edits (including pending deletions and pending category renames) are excluded, and
`excluded_pending_operations` reports how many were left out. Commit first to include them.

Files save privately and atomically inside the profile's `exports/` directory on the server
without overwriting existing files. Callers cannot pick output paths. Responses return
`location: "server"`, `path`, `filename`, `format`, `size_bytes`, `transaction_count`,
`revision`, and journal exclusion counts, not the dataset itself. Filtered exports record
deterministic JSON tagged `mcp_transactions_v1` in `canonical_query` metadata.

**HTTP clients receive a server path, not a file download.** Retrieve the file from the server
host or use the browser app's download flow.

Both export tools work without `--allow-write`, offline, during reconnect, and during a
provider write batch, without changing the profile revision or contacting providers.
`export_transactions` carries a non-read-only MCP annotation because it writes a file.

| Error code | Cause |
| --- | --- |
| `export_empty` | No committed rows matched at execution time (preview returns 0) |
| `export_busy` | Another export holds the profile's export lock |
| `export_invalid` | Invalid format |
| `export_failed` | Filesystem error |
| `export_cancelled` | Canceled before file publication (no file written) |

If a response drops after publication, check the server's `exports/` directory before retrying.
Transaction exports are not restorable profile backups.

## Refresh provider data

`refresh_data` works in both read-only and write-enabled modes for bound Monarch, unlocked
YNAB, and connected SimpleFIN profiles. It starts one explicit refresh and returns a
process-local attempt ID. On Monarch, it runs a 90-day recent refresh unless complete history
is due; pass `complete_history: true` for complete history. See
[Monarch refresh](monarch.md#refresh-data).

If a refresh is already running, `refresh_data` returns that attempt ID when the running
refresh covers at least what the call requests. A broader call (such as `complete_history: true`
during a 90-day refresh) queues one follow-up refresh that starts when the running one finishes;
`get_refresh_status` reports it as running until then.

If a refresh is waiting for deletion confirmation, a narrower or equal call returns it, while a
broader call replaces it and invalidates its confirmation token. Another process refreshing or
editing the profile also invalidates a waiting confirmation.

Poll `get_refresh_status` (`fetched`, `total`, `verifying`, `percent`) until completion. If
removal confirmation is required, pass the confirmation token from status to
`confirm_refresh_deletions`.

Refreshing can rebase pending edits and discard inactive redo history just as in the browser.
Amazon imports are not exposed through MCP; use the browser or `moneyflow provider import amazon`.

If a Monarch session expires, reconnect from a terminal:

```bash
moneyflow provider connect monarch --profile PROFILE_NAME_OR_ID
```

Then start a new refresh or resume the write batch. MCP never prompts for credentials or
verification codes.

## Authenticated HTTP

Streamable HTTP is stateless and binds loopback only:

```bash
moneyflow mcp \
  --profile PROFILE_NAME_OR_ID \
  --transport streamable-http \
  --listen 127.0.0.1:8081
```

The exact endpoint is `http://127.0.0.1:8081/mcp/`. On first use, Moneyflow creates a private
bearer-token file scoped to the profile and prints the endpoint and token file path (never the
token value). Reveal or rotate the token from a terminal:

```bash
moneyflow mcp token reveal --profile PROFILE_NAME_OR_ID
moneyflow mcp token rotate --profile PROFILE_NAME_OR_ID
```

Send `Authorization: Bearer TOKEN_VALUE` on every request. Keep tokens out of URLs, shell
history, proxy logs, and screenshots. Rotation takes effect on the next request without
restarting the server.

Requests must match the exact endpoint path and canonical `Host`. Browser requests sending an
`Origin` header must match the canonical origin exactly. Responses set `no-store`, set no
cookies, and disable CORS.

## Proxy through Caddy on a private network

Keep Moneyflow on loopback and set `--base-path` and `--external-url` with matching paths:

```bash
moneyflow mcp \
  --profile PROFILE_NAME_OR_ID \
  --transport streamable-http \
  --listen 127.0.0.1:8081 \
  --base-path /moneyflow-mcp/ \
  --external-url https://finance.example.invalid/moneyflow-mcp/
```

```caddyfile
finance.example.invalid {
    handle /moneyflow-mcp/* {
        reverse_proxy 127.0.0.1:8081
    }
}
```

Replace the example host with your private hostname. Caddy provides TLS and any network access
policy. Moneyflow still enforces the bearer token and canonical authority, and rejects direct
requests to loopback while `--external-url` is set.

## Limits

- One MCP process serves one existing profile; it never creates profiles.
- Transaction windows return at most 1,000 rows.
- Combined structured and text response content is at most 8 MiB.
- Atomic transaction batch edits accept at most 100 unique transaction IDs.
- HTTP request bodies are at most 1 MiB.
- Refresh and reconciliation confirmation tokens are process-local and do not survive a restart.
- Confirmation tokens expire 10 minutes after the refresh or reconciliation began reading
  provider data, failing with `provider_confirmation_invalid`.
- If another process refreshes, edits, or resolves a write batch while a confirmation waits,
  the waiting attempt becomes obsolete and the next `refresh_data` or `stop_and_reconcile` call
  fails it with `provider_confirmation_invalid` and starts a new request.

Use `moneyflow web` or the CLI for creating profiles, provider onboarding, interactive Amazon
imports, and visually reviewing large edit batches.

## SimpleFIN (experimental)

Connect SimpleFIN through `moneyflow web` or `moneyflow provider connect simplefin` first; see
[SimpleFIN](simplefin.md). Cached reads work offline. `refresh_data` adds newly posted
transactions without overwriting local rows and enforces the one-hour manual floor and any
rate-limit retry time. With `--allow-write`, edits commit locally and never write to SimpleFIN.

## Protocol details

Moneyflow implements the [2026-07-28 MCP specification][mcp-spec] using the official Go SDK
`v1.8.0`. Clients use `server/discover` and per-request metadata (`Mcp-Protocol-Version`,
`Mcp-Method`, and `Mcp-Name` over HTTP). The SDK handles protocol negotiation.

Profile tool and resource metadata sets private cache scope with zero lifetime, and HTTP
responses keep `no-store`. Structured financial payloads carry `version: "1"`, independent of
the MCP protocol date.

[mcp-spec]: https://modelcontextprotocol.io/specification/2026-07-28
