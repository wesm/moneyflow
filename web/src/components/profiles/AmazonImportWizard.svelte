<script lang="ts">
  import { Button, Spinner, StatusBar, TextInput, ThemeToggle, TopBar } from '@kenn-io/kit-ui'

  import {
    isOrderHistoryFile,
    type AmazonImportController,
  } from '../../lib/controller/amazon-import.svelte'

  interface Props {
    controller: AmazonImportController
    initialCurrency?: string
    oncomplete: () => void
    oncancel: () => void
    /** Frames the wizard as a page, with a top bar, theme button and status bar. */
    chrome?: boolean
  }

  let { controller, initialCurrency = 'USD', oncomplete, oncancel, chrome = true }: Props = $props()
  let currency = $state('')
  let initialized = false
  let taxonomySource = $state('')
  let advanced = $state(false)
  let sourceMode = $state<'files' | 'directory'>('files')
  let selectedFiles = $state<File[]>([])
  let localProblem = $state('')

  $effect(() => {
    if (initialized) return
    currency = initialCurrency
    initialized = true
  })

  async function confirmSettings(): Promise<void> {
    if (!/^[A-Za-z]{3}$/.test(currency.trim())) {
      localProblem = 'Enter a three-letter currency code, such as USD.'
      return
    }
    localProblem = ''
    await controller.start({ currency }, taxonomySource)
  }

  function chooseSource(mode: 'files' | 'directory'): void {
    if (mode === sourceMode) return
    sourceMode = mode
    // The new picker starts empty, so nothing chosen in the other one may be imported.
    selectedFiles = []
    localProblem = ''
  }

  // An export also holds photos, returns and other records. Only the orders are sent.
  function chooseFiles(files: FileList | null): void {
    const chosen = Array.from(files ?? [])
    selectedFiles = chosen.filter(isOrderHistoryFile)
    localProblem =
      chosen.length > 0 && selectedFiles.length === 0 ? 'No order history in that selection.' : ''
  }

  async function importFiles(): Promise<void> {
    if (selectedFiles.length === 0) {
      localProblem = 'Choose at least one Amazon order-history CSV file.'
      return
    }
    localProblem = ''
    if (!(await controller.upload(selectedFiles))) return
    await controller.execute()
  }

  async function cancel(): Promise<void> {
    if (await controller.cancel()) oncancel()
  }
</script>

<div class="moneyflow-app onboarding-wizard amazon-import-wizard">
  {#if chrome}
    <TopBar ariaLabel="Amazon import">
      {#snippet left()}<span class="moneyflow-brand">Moneyflow</span>{/snippet}
      {#snippet right()}<ThemeToggle size="sm" />{/snippet}
    </TopBar>
  {/if}
  <svelte:element
    this={chrome ? 'main' : 'div'}
    class={['profile-main', !chrome && 'profile-main--framed']}
    aria-label={chrome ? 'Amazon order-history import' : undefined}
  >
    <section class="profile-panel" aria-labelledby="amazon-import-title">
      <p class="moneyflow-eyebrow">Amazon orders</p>
      {#if controller.state.phase === 'settings'}
        <h1 id="amazon-import-title">Choose a currency</h1>
        <form
          class="profile-form"
          onsubmit={(event) => {
            event.preventDefault()
            void confirmSettings()
          }}
        >
          <label for="amazon-currency">Currency</label>
          <TextInput
            id="amazon-currency"
            bind:value={currency}
            block
            autocomplete="off"
            ariaDescribedby="amazon-currency-hint"
          />
          <p id="amazon-currency-hint" class="profile-hint">
            You can't change it after the first import.
          </p>
          <Button type="button" size="sm" onclick={() => (advanced = !advanced)}>
            {advanced ? 'Hide advanced options' : 'Advanced options'}
          </Button>
          {#if advanced}
            <label for="amazon-taxonomy-source">Clone taxonomy from profile name or ID</label>
            <TextInput
              id="amazon-taxonomy-source"
              bind:value={taxonomySource}
              block
              autocomplete="off"
            />
            <p class="profile-hint">
              Taxonomy is copied once from committed state; later changes are independent.
            </p>
          {/if}
          {#if localProblem}<p class="editing-error" role="alert">{localProblem}</p>{/if}
          <div class="profile-actions">
            <Button type="button" onclick={() => void cancel()}>Cancel</Button>
            <Button type="submit" tone="info" surface="solid">Continue</Button>
          </div>
        </form>
      {:else if controller.state.phase === 'source' || controller.state.phase === 'uploading'}
        <h1 id="amazon-import-title">Choose order-history CSV files</h1>
        <p>
          Unzip Amazon's export, then choose Order History.csv in Your Amazon Orders, or the whole
          directory.
        </p>
        <p>Files are copied into private staging and removed after the atomic import attempt.</p>
        <div class="profile-actions" aria-label="Amazon import source">
          <Button onclick={() => chooseSource('files')}>Files</Button>
          <Button onclick={() => chooseSource('directory')}>Directory</Button>
        </div>
        {#if sourceMode === 'files'}
          <label for="amazon-files">Amazon CSV files</label>
          <input
            id="amazon-files"
            type="file"
            accept=".csv,text/csv"
            multiple
            onchange={(event) => chooseFiles(event.currentTarget.files)}
          />
        {:else}
          <label for="amazon-directory">Amazon export directory</label>
          <input
            id="amazon-directory"
            type="file"
            accept=".csv,text/csv"
            multiple
            webkitdirectory={true}
            onchange={(event) => chooseFiles(event.currentTarget.files)}
          />
        {/if}
        <p>
          {selectedFiles.length.toLocaleString()} file{selectedFiles.length === 1 ? '' : 's'} selected.
        </p>
        {#if localProblem || controller.state.problem}
          <p class="editing-error" role="alert">{localProblem || controller.state.problem}</p>
        {/if}
        <div class="profile-actions">
          <Button onclick={() => void cancel()}>Cancel</Button>
          <Button
            tone="info"
            surface="solid"
            disabled={controller.state.phase === 'uploading'}
            onclick={() => void importFiles()}
          >
            Import
          </Button>
        </div>
      {:else if controller.state.phase === 'importing'}
        <h1 id="amazon-import-title">Importing order history</h1>
        <div class="onboarding-working"><Spinner label="Amazon import in progress" /></div>
        <p>
          {controller.state.snapshot?.progress.completed.toLocaleString() ?? '0'} records processed. The
          profile changes atomically only after validation succeeds.
        </p>
      {:else if controller.state.phase === 'complete'}
        <h1 id="amazon-import-title">Amazon import complete</h1>
        <p>{controller.state.announcement}</p>
        <dl class="editing-summary">
          <div>
            <dt>Inserted</dt>
            <dd>{controller.state.snapshot?.result.inserted ?? 0}</dd>
          </div>
          <div>
            <dt>Updated</dt>
            <dd>{controller.state.snapshot?.result.updated ?? 0}</dd>
          </div>
          <div>
            <dt>Restored</dt>
            <dd>{controller.state.snapshot?.result.restored ?? 0}</dd>
          </div>
          <div>
            <dt>Retired</dt>
            <dd>{controller.state.snapshot?.result.retired ?? 0}</dd>
          </div>
          {#if (controller.state.snapshot?.result.other_currency ?? 0) > 0}
            <div>
              <dt>Skipped, other currency</dt>
              <dd>{controller.state.snapshot?.result.other_currency}</dd>
            </div>
          {/if}
        </dl>
        {#if (controller.state.snapshot?.result.removed_operations ?? 0) > 0 || (controller.state.snapshot?.result.removed_targets ?? 0) > 0}
          <p class="editing-error" role="alert">
            Warning: the import removed {controller.state.snapshot?.result.removed_operations ?? 0}
            pending operations and {controller.state.snapshot?.result.removed_targets ?? 0} targets that
            no longer resolve.
          </p>
        {/if}
        <div class="profile-actions">
          <Button tone="info" surface="solid" onclick={oncomplete}>Open profile</Button>
        </div>
      {:else}
        <h1 id="amazon-import-title">Amazon import needs attention</h1>
        <p class="editing-error" role="alert">
          {controller.state.problem ?? controller.state.announcement}
        </p>
        {#if controller.state.coordinate}
          <p>
            {controller.state.coordinate.relative_filename}, record {controller.state.coordinate
              .record}
            {#if controller.state.coordinate.column}
              · {controller.state.coordinate.column}{/if}
          </p>
        {/if}
        <div class="profile-actions">
          <Button onclick={() => void cancel()}>Close</Button>
        </div>
      {/if}
      <p class="kit-sr-only" aria-live="polite">{controller.state.announcement}</p>
    </section>
  </svelte:element>
  {#if chrome}
    <StatusBar>
      {#snippet left()}<span>Amazon order-history import</span>{/snippet}
      {#snippet right()}<span>{controller.state.phase}</span>{/snippet}
    </StatusBar>
  {/if}
</div>
