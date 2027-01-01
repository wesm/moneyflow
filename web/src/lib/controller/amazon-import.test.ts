import { describe, expect, it, vi } from 'vitest'

import type { AmazonImportStatus } from './amazon-import.svelte'
import { createAmazonImportController } from './amazon-import.svelte'

describe('Amazon import controller', () => {
  it('runs settings, upload, and atomic execute through versioned attempt state', async () => {
    const transport = transportStub()
    const controller = createAmazonImportController({ transport })

    expect(await controller.start({ currency: 'usd' })).toBe(true)
    expect(transport.start).toHaveBeenCalledWith({ version: '1', currency: 'USD' })
    expect(controller.state.phase).toBe('source')

    const file = new File(['header\nvalue'], 'Retail.OrderHistory.1.csv', { type: 'text/csv' })
    expect(await controller.upload([file])).toBe(true)
    expect(transport.upload).toHaveBeenCalledWith('attempt-example', '1', [file])

    expect(await controller.execute()).toBe(true)
    expect(transport.execute).toHaveBeenCalledWith('attempt-example', '2')
    expect(controller.state.phase).toBe('complete')
    expect(controller.state.announcement).toContain('1 Amazon transaction imported')
  })

  it("sends an existing profile's exact scale, even zero", async () => {
    const transport = transportStub()
    const controller = createAmazonImportController({ transport })

    await controller.start({ currency: 'JPY', scale: 0 }, 'profile_source')

    expect(transport.start).toHaveBeenCalledWith({
      version: '1',
      currency: 'JPY',
      scale: 0,
      taxonomy_source_id: 'profile_source',
    })
  })

  it('keeps actionable coordinates in the initiating session', async () => {
    const transport = transportStub({
      execute: status({
        state: 'failed',
        state_version: '3',
        failure_code: 'amazon_import_invalid',
        coordinate: {
          relative_filename: 'Retail.OrderHistory.csv',
          record: 7,
          column: 'Total Owed',
          reason: 'amount_invalid',
        },
      }),
    })
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    await controller.upload([new File(['bad'], 'Retail.OrderHistory.csv')])

    expect(await controller.execute()).toBe(false)
    expect(controller.state.problem).toContain('record 7')
    expect(controller.state.problem).toContain('Total Owed')
  })

  it('ignores a stale polling snapshot after execute completes', async () => {
    vi.useFakeTimers()
    try {
      let resolvePoll!: (value: AmazonImportStatus) => void
      let resolveExecute!: (value: AmazonImportStatus) => void
      const transport = transportStub()
      transport.status.mockImplementation(
        async () => await new Promise<AmazonImportStatus>((resolve) => (resolvePoll = resolve)),
      )
      transport.execute.mockImplementation(
        async () => await new Promise<AmazonImportStatus>((resolve) => (resolveExecute = resolve)),
      )
      const controller = createAmazonImportController({ transport })
      await controller.start({ currency: 'USD' })
      await controller.upload([new File(['x'], 'Retail.OrderHistory.1.csv')])
      const executing = controller.execute()
      await vi.advanceTimersByTimeAsync(500)
      expect(transport.status).toHaveBeenCalled()
      resolveExecute(status({ state: 'complete', state_version: '4' }))
      expect(await executing).toBe(true)
      resolvePoll(status({ state: 'parsing', state_version: '3' }))
      await Promise.resolve()
      expect(controller.state.phase).toBe('complete')
    } finally {
      vi.useRealTimers()
    }
  })

  it('keeps the wizard open when cancellation fails', async () => {
    const transport = transportStub()
    transport.cancel.mockRejectedValue(new Error('busy'))
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    expect(await controller.cancel()).toBe(false)
    expect(controller.state.phase).toBe('failed')
  })

  it('returns a failed upload to the source step so the same attempt can retry', async () => {
    const transport = transportStub()
    transport.status.mockResolvedValue(status())
    transport.upload
      .mockRejectedValueOnce(new Error('temporary upload failure'))
      .mockResolvedValueOnce(status({ state_version: '2' }))
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    const file = new File(['x'], 'Retail.OrderHistory.csv')

    expect(await controller.upload([file])).toBe(false)
    expect(controller.state.phase).toBe('source')
    expect(controller.state.problem).toBe('Amazon order-history files could not be staged.')
    expect(controller.state.snapshot?.attempt_id).toBe('attempt-example')

    expect(await controller.upload([file])).toBe(true)
    expect(controller.state.phase).toBe('source')
    expect(controller.state.problem).toBeUndefined()
    expect(transport.upload).toHaveBeenCalledTimes(2)
  })

  it('continues from server state when an upload response is lost after staging', async () => {
    const transport = transportStub()
    transport.upload.mockRejectedValueOnce(new Error('response lost'))
    transport.status.mockResolvedValueOnce(status({ state_version: '2' }))
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    const file = new File(['x'], 'Retail.OrderHistory.csv')

    expect(await controller.upload([file])).toBe(true)
    expect(transport.status).toHaveBeenCalledWith('attempt-example')
    expect(controller.state.snapshot?.state_version).toBe('2')
    expect(controller.state.problem).toBeUndefined()

    expect(await controller.execute()).toBe(true)
    expect(transport.execute).toHaveBeenCalledWith('attempt-example', '2')
  })

  it('reports success when only the answer to a finished import is lost', async () => {
    const transport = transportStub()
    transport.execute.mockRejectedValueOnce(new Error('response lost'))
    transport.status.mockResolvedValueOnce(status({ state: 'complete', state_version: '4' }))
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    await controller.upload([new File(['x'], 'Order History.csv')])

    expect(await controller.execute()).toBe(true)
    expect(controller.state.phase).toBe('complete')
    expect(controller.state.problem).toBeUndefined()
  })

  it('closes an import the server refused without an attempt in its answer', async () => {
    const transport = transportStub()
    transport.execute.mockRejectedValueOnce(new Error('unreadable file'))
    transport.status.mockResolvedValueOnce(status({ state: 'failed', state_version: '4' }))
    transport.cancel.mockRejectedValue(new Error('the attempt already ended'))
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    await controller.upload([new File(['bad'], 'Order History.csv')])

    expect(await controller.execute()).toBe(false)
    expect(controller.state.phase).toBe('failed')
    expect(controller.state.problem).toBe('Amazon order history could not be imported.')

    expect(await controller.cancel()).toBe(true)
    expect(controller.state.phase).toBe('canceled')
  })

  it('closes a terminal failed attempt without asking the server to cancel it', async () => {
    const transport = transportStub({
      execute: status({
        state: 'failed',
        state_version: '3',
        failure_code: 'amazon_import_invalid',
      }),
    })
    const controller = createAmazonImportController({ transport })
    await controller.start({ currency: 'USD' })
    await controller.upload([new File(['bad'], 'Retail.OrderHistory.csv')])
    expect(await controller.execute()).toBe(false)

    expect(await controller.cancel()).toBe(true)
    expect(transport.cancel).not.toHaveBeenCalled()
    expect(controller.state.phase).toBe('canceled')
  })
})

function transportStub(overrides: { execute?: AmazonImportStatus } = {}) {
  return {
    start: vi.fn(async () => status()),
    upload: vi.fn(async () => status({ state_version: '2' })),
    execute: vi.fn(
      async () =>
        overrides.execute ??
        status({
          state: 'complete',
          state_version: '3',
          result: {
            revision: '1',
            inserted: 1,
            updated: 0,
            restored: 0,
            retired: 0,
            unchanged: 0,
            other_currency: 0,
            removed_operations: 0,
            removed_targets: 0,
            no_op: false,
          },
        }),
    ),
    status: vi.fn(async () => status({ state: 'parsing', state_version: '3' })),
    cancel: vi.fn(async () => status({ state: 'canceled', state_version: '3' })),
  }
}

function status(overrides: Partial<AmazonImportStatus> = {}): AmazonImportStatus {
  return {
    version: '1',
    attempt_id: 'attempt-example',
    profile_id: 'profile-example',
    state: 'source_required',
    state_version: '1',
    progress: { phase: '', completed: 0, total: 0 },
    result: {
      revision: '0',
      inserted: 0,
      updated: 0,
      restored: 0,
      retired: 0,
      unchanged: 0,
      other_currency: 0,
      removed_operations: 0,
      removed_targets: 0,
      no_op: false,
    },
    ...overrides,
  }
}
