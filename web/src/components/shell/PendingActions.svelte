<script lang="ts">
  import { Button, KbdBadge } from '@kenn-io/kit-ui'

  import type { PendingSummary } from '../../lib/api/client'
  import { focusClicked } from '../../lib/shell/focus'

  interface Props {
    pending: PendingSummary
    reviewAvailable: boolean
    write?: { completed: number; total: number } | undefined
    /** The last write finished and its details can still be shown. */
    lastWrite?: boolean
    onreview: () => void
    onwrite: () => void
  }

  let { pending, reviewAvailable, write, lastWrite = false, onreview, onwrite }: Props = $props()
  const waiting = $derived(pending.active_operations > 0)
  /** New pending edits take the action from the last write. */
  const showsLastWrite = $derived(lastWrite && !waiting && !write)
</script>

<!-- The pending edits' actions: Review while edits wait, and a running or finished write. -->
{#if waiting}
  <Button
    size="sm"
    ariaLabel="Review pending changes"
    disabled={!reviewAvailable}
    onclick={(event) => {
      focusClicked(event)
      onreview()
    }}
  >
    Review{#snippet trailing()}<KbdBadge keys={['w']} />{/snippet}
  </Button>
{/if}
{#if write}
  <Button
    size="sm"
    onclick={(event) => {
      focusClicked(event)
      onwrite()
    }}
  >
    Write {write.completed}/{write.total}
  </Button>
{:else if showsLastWrite}
  <Button
    size="sm"
    onclick={(event) => {
      focusClicked(event)
      onwrite()
    }}
  >
    Last write
  </Button>
{/if}
