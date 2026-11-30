<script lang="ts">
  import { Button, DetailDrawer, KbdBadge } from '@kenn-io/kit-ui'
  import { onMount, tick, untrack } from 'svelte'

  import ReviewOperation from './ReviewOperation.svelte'
  import WriteStatus from './WriteStatus.svelte'
  import { REQUEST_FAILED, type EditingController } from '../../lib/controller/editing'
  import type { ProviderWriteController } from '../../lib/controller/provider-write'
  import type { ReviewController } from '../../lib/controller/review'
  import { transactionCount } from '../../lib/editing/toasts'
  import { reviewEnter } from '../../lib/editing/review-keys'

  interface Props {
    /** Review lists the pending edits to commit; write shows a provider write's status. */
    mode: 'review' | 'write'
    editing: EditingController
    review: ReviewController
    providerWrite: ProviderWriteController
    providerName: string
    /** True while the refresh dialog covers this overlay; its keys then do nothing here. */
    suspended?: boolean
    /** Closes the drawer. An accepted commit closes it too; the status bar shows its write. */
    onclose: () => void
    onreconnect?: (() => void) | undefined
  }

  let {
    mode,
    editing,
    review,
    providerWrite,
    providerName,
    suspended = false,
    onclose,
    onreconnect,
  }: Props = $props()
  const title = $derived(
    mode === 'review' ? 'Review pending changes' : `${providerName} write status`,
  )
  let body = $state<HTMLElement>()
  /** True until the first review loads. An Enter before then commits once it has. */
  let initialLoad = true
  let commitRequested = false
  /**
   * True while a commit runs, and for good once one is accepted, so Enter commits once. Commit
   * says so, and stays enabled so that it keeps the keyboard focus.
   */
  let committing = $state(false)
  /** Why the last commit request failed or the server refused it. */
  let error = $state('')
  let mounted = true
  const surface = () => body?.closest<HTMLElement>('[role="dialog"]') ?? undefined
  const commitButton = () =>
    surface()?.querySelector<HTMLButtonElement>('.mf-review__commit') ?? undefined

  onMount(() => () => {
    mounted = false
    commitRequested = false
  })
  $effect(() => {
    if (mode === 'review') untrack(() => void loadAndFocusCommit())
    else void tick().then(focusSurface)
  })

  /** Keeps focus inside when the drawer turns to write status, as for a blocked write. */
  function focusSurface(): void {
    const panel = surface()
    if (panel && !panel.contains(document.activeElement)) panel.focus()
  }

  async function loadAndFocusCommit(): Promise<void> {
    const accepted = await review.load()
    await tick()
    initialLoad = false
    if (!mounted) return
    const button = commitButton()
    if (button && !button.disabled) button.focus()
    if (accepted && commitRequested) {
      commitRequested = false
      await commit()
    }
  }

  async function commit(): Promise<void> {
    const revision = review.state.reviewedRevision
    if (revision === undefined || committing) return
    committing = true
    let accepted = false
    error = ''
    try {
      accepted = await editing.commit(revision)
      if (!accepted) error = editing.state.announcement || REQUEST_FAILED
    } catch {
      error = REQUEST_FAILED
    } finally {
      committing = accepted
    }
    if (!accepted) return
    review.clear()
    // A write that needed the user while the request ran has turned this drawer to its status.
    if (mounted && mode === 'review') onclose()
  }

  function keydown(event: KeyboardEvent): void {
    if (suspended || mode !== 'review') return
    const decision = reviewEnter(event, surface(), commitButton(), initialLoad)
    if (decision === 'pass') return
    event.preventDefault()
    if (decision === 'swallow') return
    if (initialLoad) commitRequested = true
    else void commit()
  }
</script>

<svelte:window onkeydown={keydown} />

<DetailDrawer {title} ariaLabel={title} {onclose} width="min(960px, 100vw)">
  <div class="mf-review" bind:this={body}>
    {#if mode === 'write'}
      <WriteStatus controller={providerWrite} {providerName} {onreconnect} />
    {:else}
      {#if review.state.phase === 'loading' && review.state.reviewedRevision === undefined}
        <p class="mf-quiet">Loading pending changes…</p>
      {/if}
      {#if review.state.announcement}<p role="alert">{review.state.announcement}</p>{/if}
      {#if error}<p class="editing-error" role="alert">{error}</p>{/if}
      <section aria-labelledby="mf-review-active">
        <h2 class="mf-review__heading" id="mf-review-active">Active operations</h2>
        <ol class="mf-review__list">
          {#each review.state.activeOperations as operation (operation.operation_id)}
            <ReviewOperation {operation} {review} />
          {/each}
        </ol>
      </section>
      {#if review.state.inactiveOperations.length}
        <section aria-labelledby="mf-review-redo">
          <h2 class="mf-review__heading" id="mf-review-redo">Inactive redo operations</h2>
          <p class="mf-quiet">Commit permanently discards this redo history.</p>
          <ol class="mf-review__list mf-quiet">
            {#each review.state.inactiveOperations as operation (operation.operation_id)}
              <li>{operation.label} · {transactionCount(operation.affected_count)}</li>
            {/each}
          </ol>
        </section>
      {/if}
    {/if}
  </div>
  {#snippet footer()}
    {#if mode === 'review'}
      <Button onclick={onclose}>Cancel</Button>
      <Button
        class="mf-review__commit"
        tone="success"
        surface="solid"
        disabled={review.state.reviewedRevision === undefined}
        onclick={() => void commit()}
      >
        <!-- Both labels hold their place, so the button keeps its width while a commit runs. -->
        <span class="mf-review__commit-label">
          <span aria-hidden={committing}>Commit reviewed changes</span>
          <span aria-hidden={!committing}>Committing…</span>
        </span>
        {#snippet trailing()}<KbdBadge keys={['Enter']} />{/snippet}
      </Button>
    {:else}
      <Button onclick={onclose}>Close</Button>
    {/if}
  {/snippet}
</DetailDrawer>

<style>
  .mf-review {
    display: grid;
    gap: var(--space-6);
    padding: var(--space-6);
    font-size: var(--font-size-md);
  }
  .mf-review__commit-label {
    display: inline-grid;
  }
  .mf-review__commit-label > span {
    grid-area: 1 / 1;
  }
  .mf-review__commit-label > [aria-hidden='true'] {
    visibility: hidden;
  }
  .mf-review__heading {
    margin: 0 0 var(--space-4);
    color: var(--text-secondary);
    font-size: var(--font-size-sm);
    font-weight: var(--font-weight-semibold);
  }
  .mf-review__list {
    margin: 0;
    padding: 0;
    list-style: none;
  }
</style>
