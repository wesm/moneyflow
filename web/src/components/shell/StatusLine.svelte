<script lang="ts">
  import { Button, KbdBadge, StatusBar, StatusDot } from '@kenn-io/kit-ui'
  import type { Snippet } from 'svelte'

  import type { KeyHint } from '../../lib/shell/key-hints'
  import { status, type Connection } from '../../lib/shell/status.svelte'

  /** Requests shorter than this never flash "Updating…". */
  const updatingDelayMs = 300

  interface Props {
    hints: KeyHint[]
    connection: Connection
    /** The profile revision, once a view has loaded. */
    revision?: string | undefined
    /** What the application is doing, such as loading or writing; it takes the hints' place. */
    activity?: string | undefined
    /** Pending text, given when the sidebar card is not showing it. */
    pending?: string | undefined
    /** Buttons that act on the pending edits, such as Review, shown after the pending text. */
    pendingActions?: Snippet | undefined
    /**
     * Phone width: the pending text takes the hint area, which has no keyboard to hint at, and
     * the profile revision is left out so the pending text fits. The pending buttons stay on the
     * right, so a notice that covers the text leaves them in reach.
     */
    compact?: boolean
    onretry: () => void
  }

  let {
    hints,
    connection,
    revision,
    activity,
    pending,
    pendingActions,
    compact = false,
    onretry,
  }: Props = $props()
  let slow = $state(false)
  const shown = $derived(connection === 'updating' && !slow ? 'connected' : connection)
  /** A notice takes the hint area, over any activity, until it clears. */
  const noticed = $derived(status.notice !== '')

  $effect(() => {
    if (connection !== 'updating') return
    const timer = setTimeout(() => (slow = true), updatingDelayMs)
    return () => {
      clearTimeout(timer)
      slow = false
    }
  })
</script>

{#snippet pendingText()}
  <span class="mf-status-line__pending" role="status" aria-label="Pending profile changes">
    {pending}
  </span>
{/snippet}

<div class="mf-status-line">
  <StatusBar>
    {#snippet left()}
      <span class="mf-status-line__hints">
        <span
          class="mf-status-line__notice"
          role="status"
          aria-label="Notice"
          title={status.notice || undefined}
        >
          {status.notice}
        </span>
        {#if !noticed}
          {#if activity}
            <span class="mf-status-line__activity">{activity}</span>
          {:else if compact}
            {#if pending}{@render pendingText()}{/if}
          {:else}
            {#each hints as hint (hint.key)}
              <span class="mf-status-line__hint"><KbdBadge keys={[hint.key]} />{hint.label}</span>
            {/each}
          {/if}
        {/if}
      </span>
    {/snippet}
    {#snippet right()}
      <span class="mf-status-line__state">
        {#if pending}
          {#if !compact}{@render pendingText()}{/if}
          {@render pendingActions?.()}
        {/if}
        <span class="mf-status-line__connection">
          {#if shown === 'updating'}
            <StatusDot status="working" label="" animated />Updating…
          {:else if shown === 'offline'}
            <StatusDot status="unclean" label="" />Offline
            <Button size="sm" onclick={onretry}>Retry</Button>
          {:else if shown === 'failed'}
            <StatusDot status="unclean" label="" />Not updated
            <Button size="sm" onclick={onretry}>Retry</Button>
          {:else}
            <StatusDot status="idle" label="" />Connected
          {/if}
        </span>
        {#if !compact && revision}<span>profile revision {revision}</span>{/if}
      </span>
    {/snippet}
  </StatusBar>
</div>
