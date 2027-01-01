# Go cutover

The repository contains one application, written in Go. The Python implementation and Nix
packaging are gone, while published Python packages remain on PyPI at `0.11.1`. This page
lists what Go covers today and what still blocks recommending a full switch for every Python
user.

## What works now

- Browser (`moneyflow web`), MCP (`moneyflow mcp`), and CLI interfaces over shared profiles
  and pending edits.
- Monarch Money and YNAB: import, refresh, and restricted durable write-back.
- Amazon: CSV imports, repeat imports that keep local edits, bank-charge matching, and product
  search.
- [Bank CSV](../guide/bank-csv.md): Chase credit-card imports that keep local edits and
  deletions across overlapping and corrected files.
- SimpleFIN: additive imports and local edits. SimpleFIN stays experimental pending live-bank
  testing.
- [Release pipeline](../development/releases.md): single-binary archives with embedded web
  assets, plus platform installers.

A source build or a passing synthetic test does not prove that a stable release was published
or that a live account was validated.

## Remaining cutover gates

| Area | Remaining work |
| --- | --- |
| Data continuity | Go-to-Go JSONL transfer keeps saved profile data. Build the Python source exporter and verify local-only edits, Amazon data, and CSV identities before recommending Python cutover. |
| Provider confidence | Record authorized live Monarch and YNAB writes and the post-commit refresh after them. |
| Installed release | Exercise released binaries and update paths on supported operating systems (Linux, macOS, and Windows). Publish only after the release gates pass. |
| Daily workflows | Check onboarding, editing, commit recovery, export, reconnect, and private-proxy access through the interfaces people use. |
| Documentation | Review and publish the Go site from a stable release tag. Building a preview does not publish it. |

The [transition guide](../getting-started/transition.md) owns data-preservation instructions.
Moneyflow has no database migrations. Keep the original data and a compatible old application;
recreating a profile or reimporting from a provider does not transfer local-only state.

Live-bank confirmation for SimpleFIN is not a cutover gate. SimpleFIN stays experimental until
maintainers review that evidence, while its automated correctness and data-preservation gates
must continue to pass.

## Functional differences from Python

- Go imports posted Monarch transactions and deliberately excludes bank-pending activity.
- Go stores categories and category groups (taxonomy) in SQLite. Python's YAML category
  utilities are not compatibility targets.
- MCP defaults to read-only access. Writes are staged, reviewed, and explicitly committed.
- [Provider restrictions](providers.md) are documented for each provider.
- YNAB split details are kept on parent rows, and split-line editing is not implemented.

New charts and editable split lines are not cutover prerequisites. Use
[Verification](verification.md) for automated gates, and record live confirmation separately.
