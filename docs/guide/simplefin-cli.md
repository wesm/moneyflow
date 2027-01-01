# SimpleFIN CLI reference

Connect, retry, and open an experimental SimpleFIN profile from the command line. Every edit
stays local; Moneyflow never writes to your bank. See [SimpleFIN](simplefin.md) for browser
setup, credential storage, refresh timing, and history limits.

## Commands

```bash
# Connect in an empty data folder; paste the token at the masked prompt
moneyflow provider connect simplefin --currency USD

# Retry import using a saved connection in an existing profile
moneyflow provider connect simplefin --profile "Example SimpleFIN" --currency USD

# Open the profile in the browser or MCP
moneyflow web --profile "Example SimpleFIN"
moneyflow mcp --profile "Example SimpleFIN"
```

| Flag | Meaning |
| --- | --- |
| `--currency CODE` | Three-letter import currency |
| `--scale N` | Decimal places (0–9) for a new profile; defaults to the currency's ISO 4217 scale (such as `2` for USD). Existing profiles keep their saved scale |
| `--profile NAME_OR_ID` | Existing profile name or ID |

- In an empty data directory (`~/.moneyflow` or `MONEYFLOW_HOME`), `provider connect simplefin`
  creates a profile named **SimpleFIN**. Rename it with
  `moneyflow profile rename --profile SimpleFIN --name "Example SimpleFIN"`.
- `--profile` selects an existing profile rather than creating a new named one. To create a
  named profile interactively, use **Add profile** in `moneyflow web`.
- On an interactive terminal, omitted `--currency` prompts for input and the credential prompt
  hides typing.
- With redirected stdin, `--currency` is required and Moneyflow reads the token or Access URL
  from standard input (for example, piped from a password manager).
- Saved currency and scale remain authoritative on retry.
- Local files are owner-private, not password-encrypted.

Never place a setup token or Access URL in command arguments, shell history, or tracked files.
Python commands such as `simplefin status`, `simplefin default`, and `simplefin refresh --hard`
do not exist in Go.

## Optional public-demo check

This check is manual and opt-in. It never runs in CI, never gates a release, and does not count
as live-bank validation.

1. Request a fresh demo setup token from the official
   [SimpleFIN Bridge developer guide](https://beta-bridge.simplefin.org/info/developers). Do
   not use real bank credentials.
2. Create an owner-private temporary data directory under your home folder (not `/tmp`) and
   connect:

   ```bash
   umask 077
   simplefin_demo_root="$(mktemp -d "$HOME/moneyflow-simplefin-demo.XXXXXX")"
   MONEYFLOW_HOME="$simplefin_demo_root" moneyflow provider connect simplefin --currency USD --scale 2
   # Paste the demo token at the masked prompt above.

   MONEYFLOW_HOME="$simplefin_demo_root" moneyflow web --profile SimpleFIN
   ```

3. Verify setup completes and posted transactions load.
4. Stage and commit a local edit, then restart `moneyflow web` and confirm the edit persisted.
5. Attempt a manual refresh within 1 hour: Moneyflow should block it until the displayed retry
   time, with no bank write.

Remove only the temporary directory when done; never delete your real profile folder or publish
session files or raw responses.
