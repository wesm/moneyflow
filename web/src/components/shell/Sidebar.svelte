<script lang="ts">
  import {
    AppSidebar,
    IconButton,
    ThemeToggle,
    Tooltip,
    type SidebarGroup,
    type SidebarSection,
  } from '@kenn-io/kit-ui'
  import ListIcon from '@lucide/svelte/icons/list'
  import PenLineIcon from '@lucide/svelte/icons/pen-line'

  import PendingCard from './PendingCard.svelte'
  import ProviderStatus from '../ProviderStatus.svelte'
  import type { PendingSummary, ViewProjection } from '../../lib/api/client'
  import type { ProviderController } from '../../lib/controller/provider'
  import { availableCapabilities, unavailableReason } from '../../lib/shell/capabilities'
  import { focusClicked } from '../../lib/shell/focus'
  import { navIcons } from '../../lib/shell/nav-icons'
  import { hasProviderStatus, navItems, type NavItem, type NavRun } from '../../lib/shell/nav-items'
  import { status, type WriteProgress } from '../../lib/shell/status.svelte'

  interface Props {
    /** The element that holds the sidebar. Clicks outside it belong to the host page. */
    shell: HTMLElement | undefined
    projection: ViewProjection
    pending: PendingSummary
    write?: WriteProgress | undefined
    /** The last write finished and its details can still be shown. */
    lastWrite?: boolean
    provider: ProviderController
    onrun: (run: NavRun) => void
    onreview: () => void
    onwrite: () => void
    onreconnect?: (() => void) | undefined
    /**
     * Reports the full footer (the pending card) while it shows, in the sidebar or in the narrow
     * drawer, and `undefined` once it is gone.
     */
    onfooter?: ((footer: HTMLElement | undefined) => void) | undefined
  }

  let {
    shell,
    projection,
    pending,
    write,
    lastWrite = false,
    provider,
    onrun,
    onreview,
    onwrite,
    onreconnect,
    onfooter,
  }: Props = $props()

  const providerNames: Record<ViewProjection['profile_kind'], string> = {
    monarch: 'Monarch',
    ynab: 'YNAB',
    simplefin: 'SimpleFIN',
    amazon: 'Amazon',
    local: 'Local',
    csv: 'CSV',
  }
  const items = $derived(navItems(projection))
  const groups = $derived<SidebarGroup[]>([
    { label: 'Explore', sections: items.explore.map(section) },
    { label: 'Maintain', sections: items.maintain.map(section) },
  ])
  const current = $derived(items.explore.find((item) => item.active)?.id ?? null)
  const reviewAvailable = $derived(availableCapabilities(projection).has('changes.review'))
  const waiting = $derived(pending.active_operations > 0)
  // Like the pending card: review needs pending edits; a running write always opens its drawer,
  // and with nothing pending, so does the last finished write.
  const showsLastWrite = $derived(lastWrite && !waiting)
  const reviewOffered = $derived(
    write !== undefined || showsLastWrite || (waiting && reviewAvailable),
  )
  const pendingTip = $derived.by(() => {
    if (write) return `Write ${write.completed}/${write.total} · w`
    if (showsLastWrite) return 'Last write · w'
    if (!waiting) return 'No pending edits'
    if (!reviewAvailable) {
      return `Review pending changes · ${unavailableReason(projection, 'changes.review')}`
    }
    return 'Review pending changes · w'
  })

  function section(item: NavItem): SidebarSection {
    return {
      id: item.id,
      label: item.label,
      href: `#${item.id}`,
      icon: navIcons[item.id] ?? ListIcon,
      viewRuns: [],
    }
  }

  // The event's path is fixed when the click happens, so it still holds after the drawer closes and
  // removes the clicked link.
  function inShell(event: MouseEvent): boolean {
    return shell !== undefined && event.composedPath().includes(shell)
  }

  /**
   * Entries run view actions in place; their links only give them a target. An unavailable entry
   * says why in the status line. Focus moves to the entry first, as WebKit does not focus a
   * clicked link.
   */
  function entryClicked(event: MouseEvent): void {
    if (!inShell(event)) return
    const link = event.target instanceof Element ? event.target.closest('a') : null
    const all = [...items.explore, ...items.maintain]
    const item = all.find((entry) => link?.getAttribute('href') === `#${entry.id}`)
    if (!link || !item) return
    event.preventDefault()
    if (!item.available) {
      if (item.reason) status.notify(item.reason)
      return
    }
    link.focus({ preventScroll: true })
    onrun(item.run)
  }

  /**
   * Focuses the narrow bar's menu button before kit opens the drawer. WebKit does not focus a
   * clicked button, and the drawer's dialog returns focus on close only to the element that held
   * it when the dialog opened. Without this, closing the drawer for a footer button left focus on
   * that button, which then left the page with the drawer's content.
   */
  function menuClicked(event: MouseEvent): void {
    if (!inShell(event)) return
    const target = event.target instanceof Element ? event.target : null
    const menu = target?.closest('.kit-app-sidebar__bar button[aria-haspopup="dialog"]')
    if (menu instanceof HTMLElement) menu.focus({ preventScroll: true })
  }

  let reported: HTMLElement | undefined

  function footerShown(footer: HTMLElement): () => void {
    reported = footer
    onfooter?.(footer)
    return () => {
      // Crossing a width band can show the next footer before this one goes.
      if (reported !== footer) return
      reported = undefined
      onfooter?.(undefined)
    }
  }
</script>

{#snippet brand({ rail }: { rail: boolean })}
  {#if !rail}
    <span class="mf-sidebar__brand">
      <span class="moneyflow-brand">Moneyflow</span>
      <span class="mf-sidebar__provider">{providerNames[projection.profile_kind]}</span>
    </span>
  {/if}
{/snippet}

{#snippet narrowBar()}
  <span class="mf-sidebar__brand">
    <span class="moneyflow-brand">Moneyflow</span>
    <span class="mf-sidebar__provider">{providerNames[projection.profile_kind]}</span>
  </span>
{/snippet}

{#snippet footer({ rail, drawer }: { rail: boolean; drawer: boolean })}
  {#if rail}
    <ul class="mf-rail__list">
      <li class="mf-rail__pending">
        <Tooltip text={pendingTip}>
          <IconButton
            ariaLabel="Review pending changes"
            title=""
            ariaDisabled={!reviewOffered}
            onclick={(event) => {
              focusClicked(event)
              onreview()
            }}
          >
            <PenLineIcon size={16} aria-hidden="true" />
          </IconButton>
        </Tooltip>
        {#if waiting && reviewOffered}
          <span class="mf-rail__count" aria-hidden="true">{pending.active_operations}</span>
        {/if}
      </li>
      {#if hasProviderStatus(projection.profile_kind)}
        <li><ProviderStatus controller={provider} {onreconnect} rail /></li>
      {/if}
      <li><ThemeToggle size="md" /></li>
    </ul>
  {:else}
    <div
      class={['mf-sidebar__footer', drawer && 'mf-sidebar__footer--drawer']}
      {@attach footerShown}
    >
      <PendingCard {pending} {reviewAvailable} {write} {lastWrite} {onreview} {onwrite} />
      <div class="mf-sidebar__system">
        {#if hasProviderStatus(projection.profile_kind)}
          <ProviderStatus controller={provider} {onreconnect} />
        {/if}
        <ThemeToggle size="sm" class="mf-sidebar__theme" />
      </div>
    </div>
  {/if}
{/snippet}

<!--
  On the document, not a wrapper: kit measures the sidebar's parent to choose between the full
  sidebar, the rail, and the drawer. The entries are links: Enter clicks them, and this handler
  sees that click.
-->
<svelte:document onclick={entryClicked} onclickcapture={menuClicked} />

<AppSidebar
  {groups}
  location={{ section: current, view: null }}
  page={projection.canonical_query}
  storageKey="moneyflow-sidebar"
  label="Workspace"
  {brand}
  {narrowBar}
  {footer}
/>
