# Amazon purchases

Import Amazon order-history CSV exports to categorize purchases locally and see which products
sit behind the Amazon charges in your bank or credit-card profiles. Moneyflow never signs in to
Amazon, and every edit stays local.

## What stays local

Everything. Merchant names, categories, report visibility, deletions, and category or group
changes save only to your local profile. Reimporting a newer export preserves your edits; see
[Edit and import again](#edit-and-import-again).

## Download your Amazon order history

1. Request your order history through Amazon's account privacy tools.
2. Download the archive when ready and unzip it.
3. Locate `Your Amazon Orders/Order History.csv`. Older exports (before Amazon renamed the
   files) contain `Retail.OrderHistory.*.csv`, sometimes inside numbered subfolders; Moneyflow
   reads both formats. A ZIP file cannot be imported directly.

Amazon's archive also includes returns, digital orders, and delivery photos. Moneyflow reads
only order-history CSV files, so you can select the entire unzipped directory.

Keep your original export files: you need them if you ever rebuild a profile, and they never
include edits you made in Moneyflow. If you used Python Moneyflow, read
[Moving from Python to Go](../getting-started/transition.md) first.

## Import purchases

1. Run `moneyflow web`.
2. Click **Add profile** (or press `a`), then choose **Amazon orders** (or press `a`).
3. Enter a profile name.
4. Pick the profile currency (`USD` is preselected).
5. Select the order-history CSV files or the unzipped export directory.
6. Optionally open **Advanced options** to copy committed categories and groups once from
   another profile.

### Import from the command line

`moneyflow provider import amazon` accepts an unzipped directory and creates the profile if it
does not yet exist:

```bash
moneyflow provider import amazon ~/Downloads/"Your Orders" --profile "Amazon Orders" --currency USD
moneyflow web --profile "Amazon Orders"
```

Without `--profile`, importing into an empty data directory creates a profile named **Amazon**.
Rename it with `moneyflow profile rename --profile Amazon --name "Amazon Orders"`.

Amounts follow the profile's currency and scale (for example, `USD` with scale 2 stores `12.34`
as `1234` minor units), which cannot change after the first successful import. One Amazon
export can include orders from regional Amazon stores in different currencies; Moneyflow
imports orders matching the profile's currency and reports how many other-currency rows it
skipped. Import the same export into a separate profile to view another currency. An export
containing zero purchases in the profile's currency is rejected.

Add `--clone-taxonomy-from NAME_OR_ID` on the first import to copy committed categories and
groups once from another profile (this is a one-time copy, not ongoing sync). Newly imported
purchases start in **Uncategorized**.

## Edit and import again

Use the standard [editing workflow](editing.md): `m` for merchant, `c` for category, `h` to
hide/show, `x` to delete, and `w` to review and commit.

To import a newer export, press `r` or click **Import Amazon orders** in the sidebar, or re-run
`moneyflow provider import amazon` with the same profile.

- Reimporting existing purchases does not create duplicates.
- Matched purchases keep their local edits across status updates and unambiguous corrections.
- Purchases you deleted stay deleted and will not match bank charges.
- Orders present in the new export reconcile against that export.
- Orders absent from the new export stay untouched, so importing a shorter date range never
  erases older history.
- Cancelled rows can retire items in the same order. Items with quantity `0` and zero charge
  (left by Amazon in orders that never shipped) can also retire items.
- Any invalid active row stops the import before modifying your profile.

Moneyflow never refreshes Amazon data automatically. Each import reports inserted, updated,
restored, and retired counts.

## Match bank charges to products

Keep your Amazon profile in the same Moneyflow data directory (`~/.moneyflow` or
`MONEYFLOW_HOME`) as your finance profiles, with the same currency and scale. Matching runs
locally and never modifies bank transactions or contacts Amazon.

In a finance profile, search for Amazon or open an Amazon-like merchant group. When every
visible row qualifies, Moneyflow shows a match mark in each row's flags:

- `✓` for a high- or medium-confidence match
- `~` for a likely match

Hover a mark to see the first matched product and confidence level, or click it (or press `i`)
to open full order and item details. Searching in a finance profile also matches Amazon product
names against their linked bank charges.

Matching uses a 7-day window and tries three passes in order across compatible Amazon profiles
(first matching pass wins):

1. Whole-order match within `0.02` currency units (exact equality for scales below 2).
2. Smaller charge consistent with gift-card use: difference at most the greater of `15`
   currency units or `10%` of the order total.
3. Individual item match when neither order pass matched.

Matches are suggestions, not proof. Verify dates, amounts, and products yourself. Moneyflow
never converts currencies.

## Accepted files and limits

Required columns: `Order ID`, `Order Date`, `Product Name`, `Order Status`, `Shipment Status`,
`Original Quantity` (or legacy `Quantity`), and `Total Amount` (or legacy `Total Owed`).
Optional columns include `ASIN`, `Unit Price`, and `Currency`.

A blank quantity counts as `1`. Rows missing an `ASIN` receive a derived item identity. Tabs
and other control characters in product names are cleaned. Amounts parse exactly; values that
cannot be represented are rejected. Trailing zeros past the currency's decimal places are
dropped, so `1,000.00` imports as `1000` in JPY.

| Limit | Maximum |
| --- | --- |
| Files | 256 |
| Logical records | 1,000,000 |
| Columns | 128 |
| One file | 64 MiB |
| Combined files | 512 MiB |
| One record | 1 MiB |
| One field | 16 KiB |

Duplicate file contents and conflicting overlapping order records are rejected.

## If results look wrong

- **No files found:** pick the unzipped export directory or the CSV files directly, not a ZIP.
- **Currency error:** check that the export contains orders in the profile's currency.
- **Row rejected:** the error names the filename, record number, and column.
- **Missing bank-charge match:** confirm both profiles share the same data folder, currency,
  and scale, and that the charge is an Amazon-like merchant within 7 days.
- **Data directory refused:** it contains Python Moneyflow files. See
  [Move Python data out of `~/.moneyflow`](../getting-started/transition.md#move-python-data-out-of-moneyflow).

Never post real Amazon order files in bug reports; create a minimal synthetic example instead.
Automated tests cover parsing, cancellation, reconciliation, local-edit preservation, matching,
product search, and CLI/API/browser imports, but cannot guarantee every future or regional
Amazon export layout.
