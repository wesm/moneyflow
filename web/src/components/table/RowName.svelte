<script lang="ts">
  import { StatusDot } from '@kenn-io/kit-ui'

  import StagedValue from './StagedValue.svelte'

  interface Props {
    /** The group's name, such as a merchant or a period. */
    label: string
    /** The name after commit, when every transaction in the group moves to it together. */
    staged?: string | undefined
    /** Some of the group's transactions have pending edits. */
    pending: boolean
    /** Names the group this row starts when Net changes sign; see `incomeDivider`. */
    divider: 'Income' | 'Spending' | null
  }

  let { label, staged, pending, divider }: Props = $props()
</script>

<span class="mf-table__name">
  <span class="mf-table__text"><StagedValue committed={label} {staged} /></span>
  {#if pending}<StatusDot status="stale" label="Pending edits" />{/if}
  {#if divider}<span class="mf-table__divider" aria-hidden="true">{divider}</span>{/if}
</span>
