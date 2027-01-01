# YNAB

Connect one YNAB budget (called a plan in YNAB's API) to review transactions in the browser or
through an MCP client. Reviewed payee changes, category changes, and deletions write back to
YNAB on commit. Your personal access token stays in an encrypted local vault, and each
Moneyflow process must unlock it before refreshing or writing.

## What writes back to YNAB

| Change | On commit |
| --- | --- |
| Payee (merchant) | Written to YNAB |
| Category, including clearing a category | Written to YNAB |
| Transaction deletion | Written to YNAB |
| Payee change or deletion on a split parent | Written to YNAB |
| Category change on a split parent | Refused |
| Hide or show in reports | Refused |
| Edits to transfers | Refused |
| Create, rename, move, merge, or delete categories or groups | Refused |

Unsupported edits are rejected before staging. Clearing a category is distinct from leaving it
unchanged. Commits use the shared [review and commit workflow](editing.md#review-and-commit)
and durable write batch.

## Connect a profile

Create a personal access token in YNAB under **Account Settings > Developer Settings**.

1. Run `moneyflow web`.
2. Click **Add profile** (or press `a`), then choose **YNAB** (or press `y`).
3. Enter a profile name.
4. Paste your personal access token, then create and confirm a Moneyflow account password to
   encrypt the local vault.
5. Select your budget (plan).
6. Review the budget's currency (taken directly from YNAB; not editable).
7. Wait for the first import to finish.

The budget's currency and scale bind the profile permanently; reconnecting cannot silently
switch to a different budget.

### Connect from the command line

```bash
moneyflow provider connect ynab
moneyflow provider connect ynab --profile "Example Profile"
```

The command prompts for your token, Moneyflow account password and confirmation, and budget
number. In an empty data folder, it creates a profile named **YNAB**; otherwise `--profile`
selects an existing profile by name or ID. Rename it afterward with
`moneyflow profile rename --profile YNAB --name "Example Budget"`.

## Token storage

Your token is encrypted with your Moneyflow account password in
`providers/ynab/credentials.enc` inside the profile folder. Moneyflow never writes the token in
plain text and never unlocks it automatically across restarts. The SQLite database is not
application-encrypted; see [Profiles, storage, and refresh](../config/caching.md).

## Open and unlock

When you select a YNAB profile in `moneyflow web`, choose:

- **Unlock YNAB:** enter your Moneyflow account password to enable refreshing and write-back.
- **Open Offline:** browse committed data without contacting YNAB.

## Refresh data

Press `r` or click **Refresh** in the sidebar. Every YNAB refresh downloads a complete budget
snapshot. While an unlocked `moneyflow web` server stays open, Moneyflow refreshes YNAB
automatically every 6 hours.

- YNAB milliunits convert to the profile's scale exactly, or the import fails.
- Transfers and off-budget activity are marked hidden in reports.
- Uncleared status is preserved.
- Split details remain attached to the parent transaction rather than appearing as separate
  editable rows.

## Use YNAB with MCP

MCP opens YNAB offline unless you unlock the vault at startup:

```bash
moneyflow mcp --profile "Example Profile" --unlock --allow-write
```

`--unlock` reads your Moneyflow account password from the controlling terminal. It does not
refresh, commit, or enable `--allow-write` on its own. For GUI clients without a controlling
terminal, start the [authenticated HTTP server](mcp.md#authenticated-http) from a terminal.
Never pass your password in tool arguments or config files.

## Limitations

- Automated tests use synthetic servers and do not guarantee live-write behavior on your budget;
  review changes carefully before committing.
- Split lines cannot be edited individually.
- Categories and groups must be managed in YNAB.

See [YNAB provider architecture](../architecture/providers.md#ynab) for the write contract.

## Troubleshooting

- **Rate limit (HTTP 429):** the write batch pauses until its next eligible retry time.
  Repeated clicks do not bypass it; wait for the displayed time or follow write status.
- **Interrupted write:** see
  [Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write).
- **Data directory refused:** it contains Python Moneyflow files. See
  [Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).

Remove the local YNAB credential vault while keeping your imported transactions:

```bash
moneyflow provider disconnect ynab --profile "Example Profile"
```
