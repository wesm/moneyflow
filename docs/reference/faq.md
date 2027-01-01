# Common questions

Quick answers to common questions, with links to full guides.

## Do I need Python?

No. Moneyflow is a single native binary and needs no Python, Go, or Bun runtime. Maintainers
use Python and `uv` only to build this documentation site.

## Does Moneyflow change my bank or budget data?

Only for Monarch Money and YNAB, and only after you review and commit your staged edits.
Amazon, bank CSV, and SimpleFIN edits stay in your local profile. See
[Edit transactions](../guide/editing.md).

## I used Python Moneyflow. What happens to my data?

Your Python data stays untouched. Read
[Moving from Python to Go](../getting-started/transition.md) for what carries over and how to
move `~/.moneyflow` aside before setting up Go profiles.

## Does Amazon import need my Amazon password?

No. Moneyflow imports the order-history CSV files you request and download from Amazon. See
[Amazon purchases](../guide/amazon-mode.md).

## Can I use the same profile in the browser and MCP at the same time?

Yes. Both open the same SQLite profile and share pending edits. Revision checks prevent stale
writes: if one interface changes the profile while the other has a review open, commit is
refused until you review the updated state.

## Is SimpleFIN ready for everyday use?

SimpleFIN is experimental. Automated tests pass against synthetic servers, but live-bank
testing is still pending. See
[Help validate an institution](../guide/simplefin.md#help-validate-an-institution).

## Why does the website differ from my local build?

The public website publishes from the latest stable release, while a source build from `main`
can include newer changes. Run `moneyflow version` and check [Changelog](changelog.md).
