# Profiles, storage, and refresh

Find where your profiles live, rename or back them up, inspect the edit audit log, and see when
provider data refreshes. Moneyflow reads from local SQLite files and contacts providers only
when you refresh, when a scheduled refresh is due, or when you commit Monarch or YNAB edits.
Pending edits live in the profile as an ordered journal that undo and redo step through.

## Where your data lives

Profiles live in `~/.moneyflow` unless `MONEYFLOW_HOME` points elsewhere. Moneyflow refuses a
directory containing Python Moneyflow files; see
[Moving from Python to Go](../getting-started/transition.md).

Each profile lives in `profiles/<profile-id>/` and stores its transactions, categories, and
pending journal in `moneyflow.db`. Credential and session files live alongside it in
`providers/`. The SQLite database is not application-encrypted, so keep your data directory and
backups on encrypted, private storage. Each [provider guide](../index.md#common-tasks) notes
which credential files are password-encrypted and which session files are owner-private only.

## Rename a profile

Profiles created from the command line take their provider's name (such as `Monarch` or
`YNAB`), numbering collisions as `Monarch 2`, `Monarch 3`, and so on. Rename any profile in place:

```bash
moneyflow profile rename --profile Monarch --name "Example Budget"
```

Renaming keeps the profile's ID, data, and credentials intact. The new name cannot match
another profile (though changing capitalization of the same profile's name is allowed). Running
`moneyflow web` and `moneyflow mcp` processes using that profile keep working. If another
process is modifying the catalog or holding the profile exclusively (such as during an import,
export, or recovery), rename fails as busy; retry once that operation finishes.

## Inspect past edits

Each profile maintains an append-only `audit.jsonl` beside `moneyflow.db` (one JSON object per
line). It records local commits and provider writes with transaction IDs, dates, before values,
requested changes, and provider responses, and stays intact after pending edits and completed
write batches clear.

Audit entries separate intent and attempt records from provider acknowledgments and local
completion markers. An attempt without an acknowledgment has an unknown outcome and does not
mean the provider rejected the edit; a missing completion marker can mean the process stopped
before writing the final audit line. Never resend a write blindly based on either state.

| Event | Meaning |
| --- | --- |
| `provider_planned` / `provider_attempt` | Before values and requested changes, written before sending |
| `provider_response` | Returned fields or error class (response may still fail validation) |
| `provider_acknowledged` | Provider response accepted by Moneyflow |
| `provider_read_observed` / `provider_read_confirmed` | Targeted recovery read found the requested values and confirmed the update |
| `provider_read_retry_authorized` | Targeted recovery read found the previous values, allowing a retry |
| `provider_read_unresolved` | Targeted recovery read could not resolve the uncertain update |
| `provider_noop_intent` / `provider_noop_committed` | Net-zero edit set cleared without provider calls, then confirmed saved |
| `provider_finalize_intent` / `provider_finalized` | Completed batch about to fold into SQLite, then confirmed saved |
| `provider_reconcile_intent` / `provider_reconciled` | Provider data loaded for recovery, then confirmed saved |
| `local_commit_intent` / `local_committed` | Local commit intent, then confirmed saved |

`audit.jsonl` has owner-only permissions, contains unencrypted financial labels and IDs, and
never contains credentials or raw HTTP response bodies. Keep it private and never attach it to
a public issue without stripping personal details. Inspect it with
`jq . /path/to/profile/audit.jsonl`. If Moneyflow cannot write audit records, it stops before
sending further provider writes.

## When data refreshes

Press `r` or click **Refresh** in the browser sidebar (or **Import Amazon orders** for Amazon).
Bank CSV profiles refresh only when you re-run `moneyflow provider import institution`.

- **Monarch:** `r` downloads the last 90 days unless complete history is due; `R` downloads
  complete history. See [Monarch refresh](../guide/monarch.md#refresh-data).
- **YNAB and SimpleFIN:** every refresh reads the provider's full update scope (complete budget
  for YNAB; 14-day overlapping additive feed for SimpleFIN). See [YNAB](../guide/ynab.md) and
  [SimpleFIN](../guide/simplefin.md#refresh-timing).
- **Committing edits:** never triggers a refresh; accepted edits update local rows directly.
- **Automatic schedule:** `moneyflow web` schedules due Monarch, YNAB, and SimpleFIN refreshes
  while open. MCP refreshes only when a client calls `refresh_data`.
- **Recovery:** **Stop and reconcile** reloads provider truth after an interrupted write.

Local date filters in the browser never restrict what a provider refresh downloads.

## Back up a profile

1. Stop all Moneyflow processes using the profile.
2. Copy the entire profile directory (`profiles/<profile-id>/`) to protected backup storage.
3. Include `moneyflow.db-wal` and `moneyflow.db-shm` alongside `moneyflow.db` if they exist.
4. Protect the backup as both financial data and credentials.

Never copy a live database file while Moneyflow is running, and never delete profile files to
fix a sign-in issue. If a new release cannot open an older database format, see
[The profile schema is incompatible](../reference/troubleshooting.md#the-profile-schema-is-incompatible).
