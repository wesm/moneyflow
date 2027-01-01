# SimpleFIN

Connect a SimpleFIN server to import posted bank and credit-card transactions and review them
in the browser or through MCP. Every edit commits locally; Moneyflow never writes back to your
bank or SimpleFIN. SimpleFIN support is **experimental**: automated tests run against synthetic
servers, and live-bank validation is pending.

## What stays local

Everything. Merchant names, categories, report visibility, deletions, and category or group
changes commit only to your local profile. Categories and groups live in Moneyflow rather than
coming from SimpleFIN. If you used Python Moneyflow, read
[Moving from Python to Go](../getting-started/transition.md) first.

## Connect a profile

You need a SimpleFIN setup token or an HTTPS Access URL.

1. Run `moneyflow web`.
2. Click **Add profile** (or press `a`), then choose **SimpleFIN (experimental)** (or press `s`).
3. Enter a profile name.
4. Pick the three-letter currency of the connected accounts (such as `USD`).
5. Paste your setup token or Access URL into the masked field.
6. Wait for the initial import to complete.

Moneyflow claims a setup token once and saves the returned Access URL and currency settings
before fetching transactions. Go SimpleFIN does not use a vault password, and Python's
`moneyflow simplefin` command does not exist. For command-line setup and an optional public-demo
test, see [SimpleFIN CLI reference](simplefin-cli.md).

Amounts parse without rounding or floating point. Trailing zeros beyond the currency's decimal
places are dropped (`100.00` imports as `100` in JPY), while unrepresentable fractions (such as
`100.50` in JPY), mixed currencies, custom currency identifiers, and partial-account errors
stop the import.

## Storage and recovery

Moneyflow stores the Access URL and currency settings in `providers/simplefin/session.json`
inside the profile folder. That file has owner-only permissions but is **not password-encrypted**,
and the SQLite database is not encrypted either. Keep both on storage only your account can
read, and never share session files or profile backups.

Each profile stays bound to its original Access URL and currency settings. If the session file
is lost, re-enter the same Access URL during reconnect (setup preserves the saved currency and
scale). Replacement credentials require a **new profile** so transaction identities never
silently rebind. Cached browsing and local editing remain available when credentials are
missing or revoked.

## Import and refresh

The first import requests up to 1,095 days of history in 90-day chunks. Later refreshes overlap
the last successful import by 14 days. Actual history returned depends on your bank and
SimpleFIN. Pending transactions are excluded.

Refresh is strictly additive: Moneyflow inserts newly seen posted transactions and leaves
existing rows unchanged.

- Local merchant/category edits, hidden flags, deletions, and undo/redo history survive refresh
  and restart.
- Upstream edits to already-imported transactions are **not applied**. There is no replace or
  hard-refresh mode.
- New transactions start in **Uncategorized**.

### Refresh timing

Press `r` or click **Refresh** in the sidebar to run a manual refresh.

| Refresh type | Rule |
| --- | --- |
| Automatic | Due 24 hours after the last successful refresh while `moneyflow web` runs |
| Manual | At least 1 hour apart, including after a failed or canceled attempt |
| After a failed automatic attempt | Paused until you manually refresh; restarting does not retry |
| MCP | Explicit only via `refresh_data`; no automatic schedule |

An HTTP rate-limit `Retry-After` response can extend the wait; wait until the eligible time
Moneyflow displays.

## Edit and commit

Use the standard [editing workflow](editing.md) (`m`, `c`, `h`, `x`, `w`, Enter). Commits save
to local SQLite only and never start a provider write batch. The same holds in [MCP](mcp.md)
with `--allow-write`.

## Troubleshooting

- **Saving a claimed token failed:** retry saving while the setup form is still open; do not
  re-claim the token.
- **Import failed after saving the connection:** reopen the profile and retry when eligible;
  Moneyflow reuses the saved Access URL.
- **Canceled setup mid-claim:** Moneyflow waits for the in-flight claim and saves any returned
  Access URL before closing.
- **Unknown claim outcome or unsaved credential:** revoke the unused connection in SimpleFIN
  and generate a new setup token.
- **Data directory refused:** it contains Python Moneyflow files. See
  [Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).

## Help validate an institution

1. Compare imported dates, exact amounts, and transaction counts with your bank.
2. Stage and commit local edits and a local deletion.
3. Run a refresh once eligible, then restart Moneyflow.
4. Confirm your edits stayed intact and the deleted transaction did not return.

Report your Moneyflow version, OS, sanitized error code, and steps without posting tokens,
Access URLs, account IDs, or raw financial responses. Confirmed issues become synthetic
regression tests. Maintainers remove the experimental label only after reviewing live-bank
evidence.
