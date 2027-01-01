# Troubleshooting

Solve common setup, profile, refresh, and keyboard problems. Start by checking
`moneyflow version` and the exact error message (commands print errors to standard error and
exit with status 1). Stop Moneyflow and make a
[complete profile backup](../config/caching.md#back-up-a-profile) before modifying files on
disk.

## The wrong Moneyflow binary starts

An older Python Moneyflow installation may appear earlier on your `PATH`. Run
`command -v moneyflow` on Linux/macOS or `Get-Command moneyflow` in PowerShell to check which
binary runs. See [Moving from Python to Go](../getting-started/transition.md).

## My profile is missing

Check which binary ran, the exact profile name, and `MONEYFLOW_HOME` (defaults to
`~/.moneyflow`).

- `no profile named "NAME".` lists the profiles present in the active catalog.
- If two profiles share a display name, pass the profile's ID to `--profile`.
- Python profiles never appear: Go refuses a folder containing Python data files.

See [Profiles and data directory](cli.md#profiles-and-data-directory).

## A refresh or provider write stopped

Open write status (`w` in the browser) and follow the recovery action shown. An uncertain write
does not prove the provider rejected the change, so never resend edits blindly. See
[Recover an interrupted provider write](../guide/editing.md#recover-an-interrupted-provider-write).

## Amazon import failed or a bank charge has no match

See [If results look wrong](../guide/amazon-mode.md#if-results-look-wrong). Keep your original
Amazon CSV files and share only synthetic examples when reporting a bug.

## The profile schema is incompatible

Moneyflow refuses to open a database format it does not support and leaves the profile
untouched. Select the profile in `moneyflow web` and choose one of two options:

- **Start fresh:** creates a separate profile while keeping the old profile, database, and
  credentials intact. Pick a provider and name to set up the new profile; local edits are not
  copied.
- **Recreate profile:** backs up the old database and replaces it with an empty database inside
  the same profile. This option is not offered for a profile written by a newer Moneyflow
  version.

To open a profile created by a newer Moneyflow version, upgrade to that version or newer.
**Start fresh** also works on a profile marked **Local · Setup incomplete** that has no
provider to complete setup. Never delete individual SQLite files (such as `moneyflow.db-wal`)
from a profile directory.

## Keyboard shortcuts do nothing

Shortcuts pause while a text field (such as search) or dialog has focus, and a focused button
or link consumes Enter and Space. Press Esc or click the table, then press the key again. See
[Keyboard shortcuts](../guide/keyboard-shortcuts.md).

## Report a bug

Include `moneyflow version`, your operating system, reproduction steps, and the error message
with all personal data removed. Never attach profile databases, provider responses, account
names, transactions, tokens, or Access URLs. File ordinary bugs on GitHub Issues and report
credential exposure through the repository's private security contact.
