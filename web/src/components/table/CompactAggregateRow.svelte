<script lang="ts">
  import { IconButton } from '@kenn-io/kit-ui'
  import ChevronRightIcon from '@lucide/svelte/icons/chevron-right'

  import RowName from './RowName.svelte'
  import type { components } from '../../lib/api/schema'
  import { moneyCell } from '../../lib/table/cells'
  import { compactColumnIndex, type ColumnKey } from '../../lib/table/columns'
  import { outOfTabOrder } from '../../lib/table/pointer'

  interface Props {
    row: components['schemas']['AggregateRow']
    /** Names the group this row starts when Net changes sign; see `incomeDivider`. */
    divider?: 'Income' | 'Spending' | null
  }

  let { row, divider = null }: Props = $props()
  const layout = $derived(row.dimension === 'time' ? 'time' : 'aggregate')
  const nameKey = $derived(layout === 'time' ? 'period' : 'name')
  const column = (key: ColumnKey) => compactColumnIndex(layout, key)
  /** In and Out add to Net only when a row has both; otherwise Net already says the one there is. */
  const mixed = $derived(moneyCell(row.in, '—') !== '—' && moneyCell(row.out, '—') !== '—')
</script>

<!-- Name and Net, then Count. A row with both In and Out stacks them under Net, so each amount
     has Net's width and the row never needs more than three lines. A tap drills. -->
<div class="mf-compact">
  <div
    class="mf-compact__lead"
    role="gridcell"
    data-column={nameKey}
    aria-colindex={column(nameKey)}
  >
    <RowName label={row.label} staged={row.staged} pending={row.flags.pending} {divider} />
  </div>
  <div class="mf-compact__figure" role="gridcell" data-column="net" aria-colindex={column('net')}>
    {moneyCell(row.total, 'unsigned')}
  </div>
  <div class="mf-compact__meta mf-compact__meta--count">
    <span role="gridcell" data-column="count" aria-colindex={column('count')}>
      {`${row.count} ${row.count === 1 ? 'txn' : 'txns'}`}
    </span>
  </div>
  {#if mixed}
    <span class="mf-compact__flow" role="gridcell" data-column="in" aria-colindex={column('in')}>
      <span class="mf-compact__label">In</span>
      {moneyCell(row.in, '—')}
    </span>
    <span class="mf-compact__flow" role="gridcell" data-column="out" aria-colindex={column('out')}>
      <span class="mf-compact__label">Out</span>
      {moneyCell(row.out, '—')}
    </span>
  {/if}
</div>
<div
  class="mf-compact__action"
  role="gridcell"
  data-column="actions"
  aria-colindex={column('actions')}
>
  <span class="mf-compact__button" {@attach outOfTabOrder}>
    <IconButton ariaLabel={`Open ${row.label}`} class="mf-touch-target">
      <ChevronRightIcon size={18} aria-hidden="true" />
    </IconButton>
  </span>
</div>
