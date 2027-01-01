import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

import { expect, test, type Page } from '@playwright/test'

import { startOnboardingE2EServer } from '../scripts/e2e-server'

const amazonCSV = `Order ID,Order Date,Product Name,Quantity,Total Owed,Order Status,Shipment Status,ASIN,Currency,Unit Price
order-example,2026-08-19,Example Product,1,12.34,Closed,Delivered,ASIN-EXAMPLE,USD,12.34
`
const cancelledCSV = `Order ID,Order Date,Product Name,Quantity,Total Owed,Order Status,Shipment Status,ASIN,Currency,Unit Price
order-cancelled,2026-08-18,Example Product,1,12.34,Cancelled,Not Shipped,ASIN-EXAMPLE,USD,12.34
`

test('@smoke Amazon import preserves committed edits through reimport and reload', async ({
  page,
}) => {
  const server = await startOnboardingE2EServer()
  try {
    await page.goto(server.url)
    await page.keyboard.press('a')
    await page.keyboard.press('a')
    await page.getByLabel('Profile name').fill('Amazon Orders')
    await page.getByLabel('Profile name').press('Enter')

    await expect(page.getByRole('heading', { name: 'Choose a currency' })).toBeVisible()
    await page.getByRole('button', { name: 'Continue' }).click()
    await page.getByLabel('Amazon CSV files').setInputFiles({
      name: 'Retail.OrderHistory.1.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from(amazonCSV),
    })
    await page.getByRole('button', { name: 'Import' }).click()
    await expect(page.getByRole('heading', { name: 'Amazon import complete' })).toBeVisible()
    // Each result count sits beside its label, and the counts share one column.
    const counts = await page.locator('dl').evaluate((list) =>
      [...list.querySelectorAll('dd')].map((count) => {
        const label = count.previousElementSibling!.getBoundingClientRect()
        const box = count.getBoundingClientRect()
        return {
          label: count.previousElementSibling!.textContent,
          beside: box.top === label.top,
          right: box.right,
        }
      }),
    )
    expect(counts.map((count) => count.label)).toEqual([
      'Inserted',
      'Updated',
      'Restored',
      'Retired',
    ])
    expect(counts.every((count) => count.beside)).toBe(true)
    expect(new Set(counts.map((count) => count.right)).size).toBe(1)
    await page.getByRole('button', { name: 'Open profile' }).click()

    const grid = page.getByRole('grid', { name: 'Financial results' })
    await expect(grid).toBeFocused()
    await page.keyboard.press('d')
    // The selection header holds only the "Select all matching" box.
    await expect(grid.getByRole('columnheader')).toHaveText([
      '',
      'Date',
      'Product',
      'Category',
      'Order',
      'Flags',
      'Amount',
    ])
    await page.keyboard.press('i')
    await expect(page.getByRole('dialog', { name: 'Transaction information' })).toContainText(
      'Example Product',
    )
    await page.keyboard.press('Escape')

    await page.keyboard.press('m')
    const merchant = page.getByRole('combobox', { name: 'Merchant' })
    await merchant.fill('Edited purchase')
    await expect(page.getByRole('button', { name: /^Stage change to / })).toBeEnabled()
    await merchant.press('Enter')
    await expect(page.getByText(/1 pending edit/)).toBeVisible()
    await page.keyboard.press('w')
    await page.getByRole('button', { name: /^Commit reviewed changes(?: Enter)?$/ }).click()
    await expect(page.getByText(/0 pending edit/)).toBeVisible()
    await expect(grid).toBeFocused()

    await page.keyboard.press('r')
    await expect(
      page.getByRole('heading', { name: 'Choose order-history CSV files' }),
    ).toBeVisible()
    await page.getByLabel('Amazon CSV files').setInputFiles({
      name: 'Retail.OrderHistory.1.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from(amazonCSV),
    })
    await page.getByRole('button', { name: 'Import' }).click()
    await expect(page.getByRole('heading', { name: 'Amazon import complete' })).toBeVisible()
    await page.getByRole('button', { name: 'Open profile' }).click()
    await page.reload()
    await expect(grid).toBeFocused()
    await page.keyboard.press('d')
    await expect(grid.getByRole('row')).toHaveCount(2) // Header and one purchase, not a duplicate.
    await expect(grid).toContainText('Edited purchase')
    await expect(grid).toContainText('-12.34')
    await page.keyboard.press('i')
    await expect(page.getByRole('dialog', { name: 'Transaction information' })).toContainText(
      'Example Product',
    )
  } finally {
    await server.stop()
  }
})

test('a profile of cancelled orders opens in its currency once a reimport brings purchases', async ({
  page,
}) => {
  const server = await startOnboardingE2EServer()
  try {
    await page.goto(server.url)
    await page.keyboard.press('a')
    await page.keyboard.press('a')
    await page.getByLabel('Profile name').fill('Amazon Orders')
    await page.getByLabel('Profile name').press('Enter')
    await page.getByRole('button', { name: 'Continue' }).click()
    await importOrders(page, cancelledCSV)
    // A cancelled order is not a transaction, so the profile has no currency to chart yet.
    await expect(page.getByRole('main', { name: 'Moneyflow workspace' })).toContainText(
      'No transactions',
    )
    await expect(page.getByRole('region', { name: 'Charts' })).toHaveCount(0)

    // Setup replaces the workspace, which comes back with the view it kept.
    await page.getByRole('link', { name: 'Import Amazon orders' }).click()
    await importOrders(page, amazonCSV)

    await expect(page.getByRole('region', { name: 'Charts' })).toBeVisible()
    await expect(page).toHaveURL(/[?&]cur=USD%3A2(&|$)/)
  } finally {
    await server.stop()
  }
})

test('imports the orders out of a whole unzipped Amazon export', async ({ page }) => {
  const server = await startOnboardingE2EServer()
  const root = await mkdtemp(join(tmpdir(), 'amazon-export-'))
  try {
    const orders = join(root, 'Your Amazon Orders')
    await mkdir(orders)
    await writeFile(
      join(orders, 'Order History.csv'),
      `ASIN,Currency,Order Date,Order ID,Order Status,Original Quantity,Product Name,Shipment Status,Total Amount,Unit Price,Website
ASIN-EXAMPLE,USD,2026-08-19T14:15:16Z,order-example,Closed,1,Example Product,Shipped,12.34,11.50,Amazon.com
ASIN-FOREIGN,EUR,2026-08-20T14:15:16Z,order-foreign,Closed,1,Example Foreign Product,Shipped,20.00,20.00,Amazon.de
`,
    )
    await writeFile(join(orders, 'Digital Content Orders.csv'), 'ASIN\nASIN-DIGITAL\n')

    await page.goto(server.url)
    await page.keyboard.press('a')
    await page.keyboard.press('a')
    await page.getByLabel('Profile name').fill('Amazon Orders')
    await page.getByLabel('Profile name').press('Enter')
    await page.getByRole('button', { name: 'Continue' }).click()
    await page.getByLabel('Amazon CSV files').setInputFiles({
      name: 'Digital Content Orders.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from('ASIN\nASIN-DIGITAL\n'),
    })
    await expect(page.getByRole('alert')).toHaveText('No order history in that selection.')
    await page.getByLabel('Amazon CSV files').setInputFiles(join(orders, 'Order History.csv'))
    await expect(page.getByText('1 file selected.')).toBeVisible()
    await page.getByRole('button', { name: 'Directory' }).click()
    await expect(page.getByText('0 files selected.')).toBeVisible()
    await page.getByLabel('Amazon export directory').setInputFiles(root)
    await expect(page.getByText('1 file selected.')).toBeVisible()
    await page.getByRole('button', { name: 'Import' }).click()

    await expect(page.getByRole('heading', { name: 'Amazon import complete' })).toBeVisible()
    await expect(page.locator('dl > div', { hasText: 'Inserted' })).toContainText('1')
    await expect(page.locator('dl > div', { hasText: 'Skipped, other currency' })).toContainText(
      '1',
    )
    await page.getByRole('button', { name: 'Open profile' }).click()
    await page.keyboard.press('d')
    const grid = page.getByRole('grid', { name: 'Financial results' })
    await expect(grid).toContainText('Example Product')
    await expect(grid).toContainText('-12.34')
  } finally {
    await rm(root, { recursive: true, force: true })
    await server.stop()
  }
})

test('an import refused as a whole can be closed', async ({ page }) => {
  const server = await startOnboardingE2EServer()
  try {
    await page.goto(server.url)
    await page.keyboard.press('a')
    await page.keyboard.press('a')
    await page.getByLabel('Profile name').fill('Amazon Orders')
    await page.getByLabel('Profile name').press('Enter')
    await page.getByRole('button', { name: 'Continue' }).click()
    await importOrders(page, amazonCSV)
    await page.getByRole('link', { name: 'Import Amazon orders' }).click()
    await page.getByLabel('Amazon CSV files').setInputFiles({
      name: 'Order History.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from('ASIN\nASIN-EXAMPLE\n'),
    })
    await page.getByRole('button', { name: 'Import' }).click()
    await expect(page.getByRole('heading', { name: 'Amazon import needs attention' })).toBeVisible()
    await page.getByRole('button', { name: 'Close' }).click()
    await expect(page.getByRole('grid', { name: 'Financial results' })).toBeVisible()
  } finally {
    await server.stop()
  }
})

test('invalid Amazon rows show actionable coordinates to the initiating tab', async ({ page }) => {
  const server = await startOnboardingE2EServer()
  try {
    await page.goto(server.url)
    await page.keyboard.press('a')
    await page.keyboard.press('a')
    await page.getByLabel('Profile name').fill('Invalid Import')
    await page.getByLabel('Profile name').press('Enter')
    await page.getByRole('button', { name: 'Continue' }).click()
    await page.getByLabel('Amazon CSV files').setInputFiles({
      name: 'Retail.OrderHistory.bad.csv',
      mimeType: 'text/csv',
      buffer: Buffer.from(amazonCSV.replace('12.34,Closed', 'not-money,Closed')),
    })
    await page.getByRole('button', { name: 'Import' }).click()
    await expect(page.getByRole('alert')).toContainText('record 1')
    await expect(page.getByRole('alert')).toContainText('Total Owed')
  } finally {
    await server.stop()
  }
})

async function importOrders(page: Page, csv: string): Promise<void> {
  await page.getByLabel('Amazon CSV files').setInputFiles({
    name: 'Retail.OrderHistory.1.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from(csv),
  })
  await page.getByRole('button', { name: 'Import' }).click()
  await expect(page.getByRole('heading', { name: 'Amazon import complete' })).toBeVisible()
  await page.getByRole('button', { name: 'Open profile' }).click()
}
