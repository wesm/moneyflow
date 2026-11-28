<script lang="ts">
  import { Button, SegmentedControl, SelectDropdown } from '@kenn-io/kit-ui'
  import { onMount, tick, untrack } from 'svelte'

  import EditorCombobox from './EditorCombobox.svelte'
  import EditorPreview from './EditorPreview.svelte'
  import type { EditorCatalog, ViewProjection } from '../../lib/api/client'
  import type { EditingController } from '../../lib/controller/editing'
  import type { EditorDraft } from '../../lib/editing/draft.svelte'
  import {
    countLine,
    currentCategory,
    editorIntent,
    impactLines,
    matchChoice,
    scopeOptions,
    stageLabel,
    type EditorKind,
    type EditScope,
  } from '../../lib/editing/editor-copy'
  import { controlKey, type EditorKeyAction } from '../../lib/editing/editor-keys'
  import { merchantScope } from '../../lib/editing/merchant-scope'
  import { editorOptions, type EditorOption } from '../../lib/editing/options'
  import { ScopePreviews } from '../../lib/editing/scope-previews.svelte'
  import { StageQueue } from '../../lib/editing/stage-queue.svelte'

  interface Props {
    kind: EditorKind
    target: { kind: 'transaction' | 'aggregate'; identity: string }
    controller: EditingController
    /** The view the editor opened over. */
    projection: ViewProjection
    cursorIndex: number
    /** Prefix of the title and count IDs, which name and describe the host dialog. */
    id: string
    /** The typed input, which outlives a remount when the window crosses 640 px. */
    draft: EditorDraft
    onstage: () => void
    oncancel: () => void
  }

  let { controller, id, draft, onstage, oncancel, ...opening }: Props = $props()

  // The editor edits what it opened over; neither a later projection nor a remount retargets it.
  const opened = untrack(() => (draft.opened ??= { ...opening }))
  const view = opened.projection
  const selecting = view.selection_count > 0
  const rule = merchantScope(view, opened.cursorIndex, view.selection_count)
  const count = countLine(view, opened.target.identity)
  const merchant = opened.kind === 'merchant'
  const current = merchant ? undefined : currentCategory(view, opened.target.identity)
  const currency = view.view.currency?.currency
  let catalog = $state<EditorCatalog>()
  const previews = new ScopePreviews((scope, signal) =>
    controller.previewMerchant(opened.target, scope, signal),
  )
  let error = $state('')
  let submitting = $state(false)
  let field = $state<HTMLElement>()
  let groupStep = $state<HTMLElement>()

  const choices = $derived((merchant ? catalog?.merchants : catalog?.categories) ?? [])
  const groups = $derived(catalog?.groups ?? [])
  // A typed merchant name is the new name, so it needs no Create option. A new category does,
  // which waits for the choices, as until then the name could duplicate one that exists.
  const options = $derived(
    editorOptions(choices, draft.text, !merchant && !!catalog, merchant ? [] : groups),
  )
  const match = $derived(matchChoice(choices, draft.text))
  const creating = $derived(!merchant && !match && draft.created === draft.text.trim())
  const preview = $derived(previews.byScope[draft.scope])
  const named = $derived(merchant ? draft.text.trim() !== '' : match !== undefined || creating)
  /** Whether Enter may ask to stage; a request made while loading waits for `valid`. */
  const stageable = $derived(!submitting && named && (!creating || !!draft.groupId))
  // Only a merchant edit previews its effect, which a category edit's count line already gives.
  const valid = $derived(stageable && !!catalog && (!merchant || !!preview))
  const queue = new StageQueue()
  const impact = $derived(merchant ? impactLines(preview, draft.scope, match, currency) : [])

  let mounted = true
  onMount(() => () => (mounted = false))
  onMount(() => {
    field?.querySelector('input')?.focus()
    controller
      .catalog()
      .then((value) => (catalog = value))
      .catch(() => (error = `${merchant ? 'Merchant' : 'Category'} choices could not be loaded.`))
    if (!merchant || !rule.entity) return
    // The whole merchant's count labels its scope before the user picks it.
    return previews.load('entity')
  })

  // Every scope change re-requests its preview, aborting the earlier request.
  $effect(() => {
    const scope = draft.scope
    return merchant ? untrack(() => previews.load(scope)) : undefined
  })

  $effect(() => {
    if (queue.settle({ text: draft.text, scope: draft.scope }, stageable, valid)) void stage()
  })

  async function stage(): Promise<void> {
    if (!stageable) return
    if (!valid) return queue.request({ text: draft.text, scope: draft.scope })
    // A change since the editor opened, such as another session's import, can move transactions
    // into what it edits that its count line never named.
    const revision = controller.state.revision
    if (BigInt(view.revision) !== revision || (preview && BigInt(preview.revision) !== revision)) {
      error = 'The profile changed. Reopen this editor to review affected transactions.'
      return
    }
    // Choosing the category the target already has changes nothing.
    if (current !== undefined && match?.label === current) return oncancel()
    submitting = true
    error = ''
    const intent = editorIntent({
      kind: opened.kind,
      target: opened.target,
      text: draft.text,
      scope: merchant ? draft.scope : '',
      match,
      groupId: draft.groupId,
    })
    const failed = 'The change could not be staged.'
    try {
      if (!(await controller.submit(intent))) error = controller.state.announcement || failed
    } catch {
      // A request that never answered left no announcement of its own to show.
      error = failed
    } finally {
      submitting = false
    }
    if (!error && mounted) onstage() // Not after Esc closed the editor during the request.
  }

  /**
   * Accepting a category stages it, from a key or a click alike; accepting Create opens the group
   * step instead. A merchant name a click accepts waits, so its scope can still change.
   */
  function onaccept(option: EditorOption): void {
    if (merchant) return
    if (!option.create) return void stage()
    draft.created = option.label
    draft.groupId ||= groups[0]?.id ?? ''
    void tick().then(() => groupStep?.querySelector('button')?.focus())
  }

  function onkeyaction(action: EditorKeyAction, event: KeyboardEvent): void {
    if (action === 'cancel') {
      // Claimed here, so the overlay around the editor does not cancel it a second time.
      event.preventDefault()
      event.stopPropagation()
      oncancel()
      return
    }
    // An accepted category staged as it was accepted, or still needs the group of a new one.
    if (action === 'accept-and-stage' && !merchant) return
    void stage()
  }

  /** Esc on the group step returns to the field. */
  function back(): void {
    draft.created = undefined
    void tick().then(() => field?.querySelector('input')?.focus())
  }

  /** Keys outside the field, which handles its own: Enter on the scope, Ctrl+Enter, and Esc. */
  function keys(node: HTMLElement): () => void {
    const keydown = (event: KeyboardEvent) => {
      const control = event.target
      if (!(control instanceof HTMLElement) || field?.contains(control)) return
      const action = controlKey(event, control, stageable)
      if (action === 'none') return
      event.preventDefault()
      event.stopPropagation()
      if (action === 'stage') void stage()
      else if (groupStep?.contains(control)) back()
      else oncancel()
    }
    node.addEventListener('keydown', keydown)
    return () => node.removeEventListener('keydown', keydown)
  }
</script>

<div class="mf-editor" {@attach keys}>
  <div class="mf-editor__head">
    <h2 class="mf-editor__title" id={`${id}-title`}>
      {merchant ? 'Edit merchant' : 'Change category'}
    </h2>
    <span class="mf-editor__quiet" id={`${id}-count`}>{count}</span>
  </div>
  <div bind:this={field}>
    <EditorCombobox
      label={merchant ? 'Merchant' : 'Category'}
      {options}
      bind:value={draft.text}
      valid={stageable}
      acceptStages
      startOpen={!merchant}
      {current}
      highlightFirst={!merchant}
      {onaccept}
      {onkeyaction}
    />
  </div>
  {#if creating}
    <div class="mf-editor__group" bind:this={groupStep}>
      <span class="mf-editor__quiet">Group</span>
      <SelectDropdown
        value={draft.groupId}
        title="Category group"
        options={groups.map((group) => ({ value: group.id, label: group.label }))}
        onchange={(value) => (draft.groupId = value)}
      />
    </div>
  {/if}
  {#if merchant}
    <SegmentedControl
      block
      ariaLabel="Scope"
      options={scopeOptions(rule, previews.counts, selecting)}
      value={draft.scope}
      onchange={(value) => (draft.scope = value as EditScope)}
    />
    {#if rule.reason}<p class="mf-editor__quiet">{rule.reason}</p>{/if}
  {/if}
  {#if merchant}<EditorPreview {impact} {preview} error={previews.error} />{/if}
  {#if error}<p class="editing-error" role="alert">{error}</p>{/if}
  <div class="mf-editor__actions">
    <Button tone="info" surface="solid" disabled={!valid} onclick={() => void stage()}>
      {stageLabel(merchant ? preview?.affected_transactions : undefined)}
    </Button>
    <Button onclick={oncancel}>Cancel</Button>
  </div>
</div>

<style>
  .mf-editor {
    display: grid;
    gap: var(--space-3);
  }
  .mf-editor p {
    margin: 0;
  }
  .mf-editor__head,
  .mf-editor__group {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
  }
  .mf-editor__group {
    align-items: center;
  }
  .mf-editor__title {
    margin: 0;
    font-size: var(--font-size-md);
  }
  .mf-editor__quiet {
    color: var(--text-secondary);
    font-size: var(--font-size-xs);
  }
  .mf-editor__actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }
</style>
