# Monarch Money

Connect a Monarch Money household to review posted transactions in the browser or through an
MCP client. Bank-pending rows stay out of your profile. Reviewed edits to merchants,
categories, report visibility, and deletions write back to Monarch when you commit.

## What writes back to Monarch

| Change | On commit |
| --- | --- |
| Merchant name | Written to Monarch |
| Category (existing Monarch category) | Written to Monarch |
| Hide or show in reports | Written to Monarch |
| Transaction deletion | Written to Monarch |
| Create, rename, move, merge, or delete categories or groups | Not supported; manage these in Monarch |

Edits follow the standard [review and commit workflow](editing.md#review-and-commit): press `w`
(or click **Review**), check the preview, and press Enter. Moneyflow creates a durable write
batch and records each provider response as it arrives. After any failure, inspect write status
before retrying; see
[Recover an interrupted provider write](editing.md#recover-an-interrupted-provider-write).

## Connect a profile

You need your Monarch email, password, and authenticator setup key (the Base32 secret behind
the QR code in Monarch **Settings > Security**). This is the permanent setup key, not a
six-digit code: Moneyflow generates verification codes from it. If you only scanned the QR code
without saving the key, re-enable authenticator 2FA in Monarch and save the key in your
password manager. Moneyflow requires authenticator-based sign-in for Monarch.

1. Run `moneyflow web`.
2. Click **Add profile** (or press `a`), then choose **Monarch Money** (or press `m`).
3. Enter a profile name.
4. Pick the three-letter currency (such as `USD`). Monarch does not report a currency, and you
   cannot change it after setup.
5. Enter your Monarch email, password, and authenticator setup key.
6. Create and confirm a Moneyflow account password to encrypt the local credential vault.
7. Wait for sign-in and the initial import to complete.

Secret fields mask your input. Never include your authenticator secret in a bug report.

To connect a second household, choose **Add profile** again. Each profile stays bound to its
household and currency settings and cannot silently switch to a different household.

### Connect from the command line

```bash
moneyflow provider connect monarch --currency USD
moneyflow provider connect monarch --profile "Example Profile"
```

The command prompts interactively for credentials and your Moneyflow account password. In an
empty data folder (`~/.moneyflow` or `MONEYFLOW_HOME`), it creates a profile named **Monarch**.
Otherwise `--profile` selects an existing profile by name or ID (it does not create a named
profile). Without `--profile`, it uses the sole profile when only one exists. To rename the
profile later (keeping its ID, data, and credentials):

```bash
moneyflow profile rename --profile Monarch --name "Example Household"
```

Add `--mtd` on a pristine profile to import only from the first day of the current month for a
faster start. Because a month-to-date import is not a complete refresh, the first scheduled
refresh afterward downloads your full history.

## Where credentials are stored

| File inside the profile folder | Contents | Protection |
| --- | --- | --- |
| `providers/monarch/credentials.enc` | Monarch login credentials and authenticator secret | Encrypted with your Moneyflow account password (Argon2id, AES-256-GCM) |
| `providers/monarch/session.json` | Monarch session token | Owner-only file permissions; not password-encrypted |

Generated six-digit codes are never written to disk. While the saved session stays valid,
Moneyflow opens the profile without asking for your account password. When the session expires,
reconnect through setup and unlock your saved credentials. The SQLite database itself is not
application-encrypted; see [Profiles, storage, and refresh](../config/caching.md).

## Refresh data

| Refresh type | What it downloads |
| --- | --- |
| Recent refresh | Transactions dated in the last 90 days, ending today |
| Full refresh | Complete transaction history |

Press `r` or click **Refresh** in the sidebar to run a refresh. Moneyflow runs a recent refresh
unless the profile has no prior refresh, the last full refresh was 30 or more days ago, or
Moneyflow has no record of one (in which case it runs a full refresh). Scheduled refreshes use
the same rule.

To force a full refresh at any time:

- Press `R` (Shift+R) in the browser (also shown in `?` help and the **Refresh** button tooltip).
- Click **Retry** after a failed full refresh.
- Call MCP `refresh_data` with `complete_history: true`.

Committing edits does not start a refresh; accepted edits update your local profile directly.

### Automatic refresh schedule

While `moneyflow web` stays open, Moneyflow checks once on profile open and every minute
thereafter:

- Runs a recent refresh when the last refresh is 6 or more hours old.
- Runs a full refresh when the last full refresh is 30 or more days old (or unknown).

The browser opens the [refresh dialog](web.md#refresh-provider-data) during scheduled refreshes
too, and shows a stale-data banner if a refresh fails or stops early.

Automatic refresh pauses when:

- The initial import has not finished.
- A failed or canceled attempt (including hitting the browser's 30-minute limit) is waiting for
  its retry window (`provider_unavailable` waits 5 minutes).
- User action is needed, such as reconnecting or confirming removals. Press `r` after acting.

MCP never runs scheduled refreshes.

### Refresh progress

A refresh downloads visible transactions, then hidden transactions, and then verifies both
partitions to make sure nothing shifted during the first read. The refresh dialog shows running
counts such as `Fetched 7,000 transactions` followed by
`Verifying 12,000 of 31,808 transactions`, and the progress percentage never moves backward.

### What a recent refresh leaves untouched

A recent refresh replaces only transactions dated within its 90-day window:

- Older transactions, pending edits on them, and the accounts, merchants, and categories they
  reference remain untouched.
- Deletion review counts only transactions inside the 90-day window.
- Changes or deletions made in Monarch before the 90-day window appear on the next full refresh
  (at least every 30 days, or on demand with `R`).
- If Monarch moves a transaction's date from inside the 90-day window to an earlier date, the
  recent refresh treats it as removed and drops pending edits on it. The next full refresh
  restores the transaction, but not those discarded pending edits.

### Full-refresh tracking file

Moneyflow records the last full-refresh timestamp in `provider-refresh.json` beside
`moneyflow.db`. This advisory file is excluded from the SQLite schema and JSONL transfers. If
it is missing or unreadable, the next check runs a full refresh. If Moneyflow cannot write it
after a full refresh, the imported data still saves and Moneyflow shows:

```text
Refresh saved, but Moneyflow could not record it as a full refresh in provider-refresh.json. The next check will download complete history again.
```

This warning appears beside **Refresh** in the browser and in MCP `get_refresh_status`
(`warning` field).

## Limitations

- Bank-pending transactions are not imported.
- Categories and groups must be managed in Monarch.
- An unfinished provider write batch blocks refreshing until it finishes or is reconciled.
- Large or suspicious removals require explicit confirmation before installing.

## Troubleshooting

- **Sign-in expired or failed:** cached browsing and pending edits stay available. Reconnect
  when ready.
- **Interrupted write:** follow the action shown in write status and keep your profile until
  reconciled with Monarch.
- **Data directory refused:** it contains Python Moneyflow files. See
  [Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).

Remove the local Monarch session without deleting your imported transactions:

```bash
moneyflow provider disconnect monarch --profile "Example Profile"
```

Reconnect whenever you want to sync again. Never delete the whole Moneyflow folder just to
reset credentials.
