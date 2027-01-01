# Embedding Moneyflow

Use this guide when integrating Moneyflow into another Go application. A Go application (called
the **host** on this page) can run Moneyflow in its own process: open a Moneyflow `Instance`,
serve Moneyflow's HTTP API under a path it chooses, add Moneyflow's MCP tools to its own MCP
server, and render Moneyflow's screens with the `moneyflow-views` Svelte 5 package.

The host handles four jobs that standalone Moneyflow normally does for itself:

- **Admission.** The embedded API checks no origin and no mutation token. The host decides who
  may call it and authorizes every `commit` operation itself.
- **Refresh schedule.** By default, embedded views refresh provider data only when the user
  asks. The host runs `RunScheduler`.
- **Recovery points.** The host calls `Backup` when it wants a backup.
- **Navigation.** The host decides where each profile's workspace and setup flow appear.

## Open an instance

Import `github.com/wesm/moneyflow` as package `moneyflow`. The package does not depend on
Moneyflow's built web assets or its CLI. The Go examples on this page form one file.

```go
package host

import (
    "context"
    "log/slog"
    "net/http"

    "github.com/modelcontextprotocol/go-sdk/mcp"

    moneyflow "github.com/wesm/moneyflow"
)

// APIBase is where the host serves Moneyflow's API.
const APIBase = "/embedded/moneyflow/"

// Start opens Moneyflow, mounts its API on mux, and refreshes provider data until ctx ends.
func Start(
    ctx context.Context, mux *http.ServeMux, root string, allowCommit func(*http.Request) bool,
) (*moneyflow.Instance, error) {
    instance, err := moneyflow.Open(ctx, moneyflow.Options{
        Root:        root,
        APIBasePath: APIBase,
        Logger:      slog.Default(),
    })
    if err != nil {
        return nil, err
    }
    mux.Handle(APIBase, Admit(instance, allowCommit))
    go func() {
        slog.Info("Moneyflow refresh schedule stopped", "reason", instance.RunScheduler(ctx))
    }()
    return instance, nil
}
```

- `Root` is an absolute data directory laid out like `MONEYFLOW_HOME`. Each profile lives in
  `Root/profiles/<profile ID>`. `Open` creates `Root` with owner-only permissions. Every
  ancestor directory must be owned by the current user or root and must not be group- or
  world-writable.
- `APIBasePath` is a clean path that begins and ends with `/`.
- `Logger` receives background failures, unexpected API errors, and every recovered panic with
  its stack trace, so treat its output as sensitive. A nil `Logger` discards them.
- `Open` opens no profiles eagerly and succeeds even while a profile is broken. That broken
  profile reports state `error`, and healthy profiles keep working.
- Open one `Instance` per `Root`. `Close` stops background work, waits up to 30 seconds for
  it, and closes every open profile. After `Close`, every new API request answers HTTP 503
  `profile_busy`, and every method that returns an error returns `ErrClosed`.
- Standalone `moneyflow web` and `moneyflow mcp` take shared profile locks, so they can share
  the same data directory. A profile that another process holds exclusively (for example during
  an import, export, or recovery) reports `error` until that process finishes.

## Admit API requests

`Instance.API()` serves every operation. Mount it without stripping `APIBasePath`. Every
operation has one access class:

| Class | Meaning | Host action |
| --- | --- | --- |
| `read` | Writes nothing | Forward it |
| `stage` | Changes only local data or state: pending edits, refreshed provider data, exports, setup, reconnecting, and imports | Forward it unless the host is read-only |
| `commit` | Sends edits to a provider or confirms a destructive change, such as removing a profile | Forward it only after the host's own check, such as a confirmation or a permission |

`Instance.Operations()` lists every route with its class. Each `Method + " " + Path` is a
valid `http.ServeMux` pattern, so a private mux can resolve the class of each request:

```go
// operationClass is a handler that does nothing; it carries one operation's class.
type operationClass moneyflow.Class

func (operationClass) ServeHTTP(http.ResponseWriter, *http.Request) {}

// Admit forwards read and stage operations, and commit operations that allowCommit accepts.
func Admit(instance *moneyflow.Instance, allowCommit func(*http.Request) bool) http.Handler {
    classes := http.NewServeMux()
    for _, operation := range instance.Operations() {
        classes.Handle(operation.Method+" "+operation.Path, operationClass(operation.Class))
    }
    api := instance.API()
    return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
        matched, _ := classes.Handler(request)
        class, known := matched.(operationClass)
        if !known || (moneyflow.Class(class) == moneyflow.ClassCommit && !allowCommit(request)) {
            http.Error(writer, "Forbidden", http.StatusForbidden)
            return
        }
        api.ServeHTTP(writer, request)
    })
}
```

In read-only mode, reject every operation whose class is not `read` with HTTP 403 and pass
`readOnly` to the views. Errors are [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem
JSON carrying `code` and `detail`. A route targeting a profile held exclusively by another
process answers HTTP 503 `profile_busy`, which the caller can retry later. A route targeting a
profile that cannot open for another reason answers HTTP 404 `not_found`, and `Profiles`
explains why.

The host calls several endpoints directly (`<base>` stands for `APIBasePath`):

- `GET <base>api/v1/profiles` (`read`) lists the profiles.
- `POST <base>api/v1/profiles` (`stage`) with
  `{"version":"1","display_name":"Example Budget","provider_kind":"monarch"}` creates a profile
  in `needs_setup`. `provider_kind` is `monarch`, `ynab`, `simplefin`, `amazon`, or `local`.
- `POST <base>api/v1/profiles/{profile_id}/remove` (`commit`) with `{"version":"1"}` deletes
  the profile and its files. It answers HTTP 503 `profile_busy` while any process holds the
  profile.
- `POST <base>api/v1/profiles/{profile_id}/rename` (`stage`) with
  `{"version":"1","display_name":"Example Household"}` renames the profile and returns it. Its
  ID, data, and credentials stay intact. The profile stays open, so running work, pending
  confirmations, and an unlocked YNAB budget carry on. It answers HTTP 409
  `profile_name_conflict` when another profile already uses the name, and HTTP 503
  `profile_busy` while another process changes the catalog or holds the profile exclusively
  (such as during an import or export).
- `GET <base>openapi.json` and `GET <base>openapi.yaml` (`read`) describe every API operation.

## Show each profile by its state

`Instance.Profiles(ctx)` returns every profile in `Root/profiles`, sorted by name. Each
`Profile` carries `ID`, `Name`, `ProviderKind`, `State`, `Error`, `LastRefresh` (zero before
the first refresh), and `PendingEdits`. Route each profile by its `State`:

| State | Meaning | Host action |
| --- | --- | --- |
| `ready` | Nothing needs user action | Show `MoneyflowWorkspace` |
| `needs_setup` | Setup never finished | Show `MoneyflowSetup` with `provider` and `profileID` |
| `needs_reconnect` | Provider sign-in is missing or expired, such as after a restore | Show the workspace; handle `onreconnect` by opening `MoneyflowSetup` with `profileID` |
| `needs_unlock` | YNAB credentials are stored but locked | Call `Unlock`, or show `MoneyflowSetup` with `profileID` |
| `refresh_failed` | The last refresh failed; `Error` explains why | Show the workspace |
| `write_attention` | A provider write stopped and waits for user action, such as pause or a decision | Show the workspace; its review drawer shows what the write needs |
| `error` | The profile cannot open; `Error` explains why | Show `Error` instead of the workspace |

`Profiles` ignores a legacy database at the top of `Root`. `ImportProfiles` gives such a
profile an ID.

## Add the MCP tools

Create a fresh `*mcp.Server` for each MCP request or session and call `RegisterTools` on it.
`mcp` is the official MCP Go SDK, `github.com/modelcontextprotocol/go-sdk/mcp`.

```go
// MCPServer returns an MCP server with Moneyflow's read and stage tools.
func MCPServer(instance *moneyflow.Instance) (*mcp.Server, error) {
    server := mcp.NewServer(&mcp.Implementation{Name: "example-host", Version: "1"}, nil)
    err := instance.RegisterTools(server, moneyflow.ToolOptions{
        Classes: []moneyflow.Class{moneyflow.ClassRead, moneyflow.ClassStage},
        Prefix:  "moneyflow_",
    })
    return server, err
}
```

- `Classes` lists the tool classes to register. Tools share the same three classes as API
  operations. See the [MCP guide](../guide/mcp.md) for what each tool does.
- `Prefix` is prepended to every tool name and may contain letters, digits, `_`, `.`, and `-`.
- With `ClassRead`, `list_profiles` returns each profile's `id`, `name`, `provider`, and
  `state`.
- Every other tool takes an optional `profile` argument (a profile ID). It defaults to the sole
  profile; when multiple profiles exist, omitting it fails with `profile_required`.
- Calling a tool on a profile that cannot open fails with `profile_unavailable`, and `detail`
  gives the reason (such as `profile_busy: …` while another process holds the profile).
- `RegisterTools` adds no MCP resources or middleware. It returns an error for a nil server, an
  empty class list, an unknown class, an invalid prefix, or a prefix that makes any tool name
  longer than 128 characters. After `Close`, it returns `ErrClosed`.
- Each profile runs at most one refresh at a time, shared across the API, `RunScheduler`, and
  every MCP server. The API or a tool on any MCP server can confirm a deletion prompt for a
  refresh that any of them started.

## Refresh provider data

`RunScheduler` checks every Monarch, YNAB, and SimpleFIN profile immediately and then every
minute, starting any refresh that is due. Monarch refreshes the last 90 days every 6 hours and
complete history every 30 days. YNAB refreshes every 6 hours, and SimpleFIN refreshes every 24
hours. `RunScheduler` returns `ctx.Err()` when `ctx` ends and `ErrClosed` when the instance
closes. A panic in background work sets that profile to state `error` without stopping the
host.

The API, `RunScheduler`, and every MCP server share each profile's active refresh.
`refreshProvider` starts the profile's refresh (or joins one already running) and responds when
it finishes. A refresh that would delete transactions past the deletion threshold pauses for
confirmation: `refreshProvider` returns HTTP 409 with the refresh's confirmation token, and
the views ask the user and confirm through `confirmProviderRefresh` with that token. An MCP
tool can confirm it as well. The token stays valid for 10 minutes from when the refresh
started. A scheduled refresh waiting for confirmation pauses that profile's schedule until the
deletion is confirmed or a later manual refresh succeeds.

## Unlock, reconnect, and import

- `Unlock(ctx, profileID, password)` unlocks a YNAB profile's stored credentials with a
  password the host supplies. Moneyflow never stores the password. It returns `ErrUnlockFailed`
  for a wrong password, `ErrNotLocked` when the profile is not a connected YNAB profile with
  stored credentials, and `ErrProfileNotFound` when the ID matches no profile.
- To reconnect any provider, render `MoneyflowSetup` with the profile's `profileID`. The new
  sign-in must match the profile's bound provider account, and the profile keeps its ID, data,
  and pending edits.
- `ImportProfiles(ctx, sourceRoot)` copies every profile from a standalone Moneyflow data
  directory into the instance and reports what it did. It never alters the source's profiles or
  data. Like Moneyflow whenever it opens a data directory, it may create missing lock files in
  the source and tighten permissions on source files to owner-only. It skips a profile whose ID
  already exists (`exists`), a profile held by another process (`in_use`), a profile it cannot
  read (`unsupported`), and a profile whose display name is already taken (`name_taken`).

## Back up and restore

- `Backup(ctx, destination)` creates a new data directory at the absolute path `destination`,
  which must not already exist. Every ancestor of `destination` must pass the same permission
  checks as `Root`. The backup includes each profile's metadata, SQLite database, audit log,
  and refresh state, and omits provider credentials, sessions, and exports.
- If `Backup` cannot open or copy a profile, it skips that profile, copies the remaining ones,
  and returns an error naming each skipped profile. When `Backup` returns an error and `Verify`
  passes on `destination`, the backup cleanly holds every profile not named in the error, so
  keep it.
- A legacy database at the top of `Root` is not a catalog profile, so `Backup` omits it without
  error. `ImportProfiles` assigns such a profile an ID.
- `moneyflow.Verify(ctx, dir)` checks a backup without changing file contents or taking locks,
  so run it on a backup that nothing else is using.
- To restore, close the `Instance`, place the backup directory at `Root`, and call `Open`
  again. Each provider profile then reports `needs_reconnect`.

## Install the views

Install `moneyflow-views` from the same Moneyflow tag or commit as the Go module so the views
match the API they call. The repository's root `package.json` exposes the repository itself as
`moneyflow-views`, and GitHub serves every tag and commit as a tarball. Because
`@kenn-io/kit-ui` is not on the npm registry, install it from Git in the same command:

```bash
go get github.com/wesm/moneyflow@REF
npm install "github:kenn-io/kit-ui#KIT_UI_COMMIT" \
  https://codeload.github.com/wesm/moneyflow/tar.gz/REF
```

`REF` is a release tag (such as `vX.Y.Z`) or a full commit hash. `KIT_UI_COMMIT` is the
`kit-ui` commit pinned in `web/package.json` at `REF`. npm records the tarball's URL and
`integrity` hash in `package-lock.json` and unpacks the repository into
`node_modules/moneyflow-views`.

The package ships Svelte 5 and TypeScript source. It uses the host's `svelte`,
`@lucide/svelte`, and `@kenn-io/kit-ui` at the ranges declared in its `peerDependencies`, so it
follows the host's kit theme and the host, `kit-ui`, and the views share one copy of the icons.
Svelte compiles the views' TypeScript itself, so the host needs no preprocessor. Exclude both
packages from Vite's dependency pre-bundler:

```ts
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [svelte()],
  optimizeDeps: { exclude: ['@kenn-io/kit-ui', 'moneyflow-views'] },
})
```

Import the styles once, after `kit-ui`'s theme:

```ts
import '@kenn-io/kit-ui/theme.css'
import 'moneyflow-views/styles.css'
```

Every rule in `moneyflow-views/styles.css` applies only inside `.mf-views`, the root element of
each view component. It defines no `html`, `body`, or `:root` rules. The views read `kit-ui`
theme tokens, including `--edge-highlight`, `--shadow-raised`, `--shadow-sunken`,
`--shadow-panel`, and `--bg-table-header`.

## Show a workspace

```svelte
<script lang="ts">
  import {
    MoneyflowWorkspace,
    historyViewState,
    viewsFor,
    type ProviderKind,
    type ViewID,
  } from 'moneyflow-views'

  interface Props {
    profileID: string
    provider: ProviderKind
    hostFetch: typeof fetch
  }

  let { profileID, provider, hostFetch }: Props = $props()
  let workspace = $state<ReturnType<typeof MoneyflowWorkspace>>()
  let shown = $state<ViewID>()
  const views = $derived(viewsFor(provider).filter((view) => view.group === 'explore'))
</script>

<nav aria-label="Moneyflow views">
  {#each views as view (view.id)}
    <button
      aria-current={view.id === shown ? 'page' : undefined}
      onclick={() => workspace?.open(view.id)}
    >
      {view.label}
    </button>
  {/each}
</nav>
<MoneyflowWorkspace
  bind:this={workspace}
  apiBase="/embedded/moneyflow/"
  fetch={hostFetch}
  {profileID}
  viewState={historyViewState(`/money/${profileID}/`)}
  onlocation={(view) => (shown = view)}
/>
```

| Prop | Default | Meaning |
| --- | --- | --- |
| `apiBase` | required | The `APIBasePath` where the host mounts the API |
| `fetch` | required | The host's `fetch`, adding whatever headers or cookies the host's admission needs |
| `profileID` | required | The profile to display |
| `profileName` | none | Names the profile on the load-failure screen (defaults to "this profile") |
| `viewState` | required | Adapter storing Moneyflow's view query and history state |
| `readOnly` | `false` | `true` disables every edit, review, refresh, export, and commit control |
| `shortcuts` | `true` | `false` scopes Moneyflow's keys to focus inside its views so they never collide with host shortcuts; keys inside the views keep working because the grid relies on them (see [Keep keys working](#keep-keys-working)) |
| `autoRefresh` | `false` | `true` lets the page start a refresh the server reports as due; leave `false` when the host runs `RunScheduler` |
| `initialView` | none | Default view when the current history entry has no view state, such as a view named by a host link |
| `chrome` | `false` | `true` renders Moneyflow's own sidebar and page landmarks |
| `onlocation` | none | Called with the active explore `ViewID` after each change, or `undefined` when none is shown |
| `onreconnect` | none | Called when the user asks to reconnect the provider |
| `onamazonimport` | none | Called when the user starts an Amazon import; receives the saved `currency` and `scale` |

Workspace behavior and methods:

- The workspace reads `apiBase`, `fetch`, `viewState`, `autoRefresh`, and `initialView` on
  mount. Changing `profileID` or `readOnly` resets the workspace as if newly mounted; remount
  the component to change any other mount-only prop.
- When the current history entry has no view state of its own, the workspace loads
  `initialView` in the profile's default currency (the currency most transactions use) with
  bundled chart insights on the first view request. If `initialView` names a maintain dialog,
  that dialog opens once the first view loads. A history entry that already holds view state
  (such as one Back returns to) keeps it. Navigating Back or Forward before the first view
  loads cancels `initialView`, and so does calling `open`, even before the workspace mounts.
- Unmounting the workspace cancels its in-flight requests so late responses change nothing.
- In a host, a refresh started by the page (either manually or via `autoRefresh`) opens a
  dialog offering **Close** rather than **Cancel**, because the refresh continues on the server
  after the request ends. Refreshes started elsewhere (by `RunScheduler`, an MCP tool, or
  another tab) appear in the status strip.
- `viewsFor(kind)` returns the views for a provider kind in order: explore views (`merchant`,
  `category`, `group`, `account`, `time`, and `detail`), followed by maintain views
  (`duplicates`, `export`, `categories`, and `groups`, plus `amazon` for Amazon profiles). In
  read-only mode, show only the explore views.
- `open(view)` navigates just as Moneyflow's sidebar does: an explore view replaces the grid, a
  maintain view opens as a dialog, and `amazon` invokes `onamazonimport`. A view requested
  while the workspace is loading opens once loading completes. An unavailable view stays
  closed, and the status line explains why.
- Call `open` when the user chooses a view in the host's navigation. Re-opening an explore view
  applies it again even when already shown, which leaves any drill-down and can clear the
  selection; re-opening `detail` while it is already at the top level changes nothing. Never
  call `open` inside `onlocation`; use `initialView` instead of `open` for deep links.
- `review()` opens what the Review button opens: pending-edit review or the status of a running
  provider write. When nothing is pending, it shows the last write's status while the server
  still reports it, or explains why on the status line. Calling `review()` while the workspace
  loads waits until both the first view and provider write status finish loading.
- Without `chrome`, the workspace omits `main` and banner landmarks. It exposes a region named
  `Moneyflow workspace` and a command-bar region named `View controls`. Provider status sits in
  a strip above the status line. The status line displays pending edits, with their Review and
  write buttons, whenever there are edits, a redo, or a provider write to show, while keeping a
  constant height so the table never resizes as edits come and go. The status line omits the
  profile revision.
- Handle `onamazonimport` by rendering `MoneyflowSetup` with `provider="amazon"`, `profileID`,
  and `amazonSettings` set to the callback payload.

### Keep keys working

With `shortcuts={false}`, Moneyflow's keyboard shortcuts act only while focus is inside its
views. The workspace manages focus to keep keyboard navigation working smoothly:

- When the first view loads, the table takes focus from `document.body` or from the control
  that had focus at mount (such as the host link that opened it). If the user moves focus while
  the view is loading, focus stays where the user put it, even back on that link. A host text
  field also keeps focus.
- A pointer press inside the workspace that leaves nothing focused (such as clicking a chart
  label or empty space around the table) returns focus to the table, unless the press selects
  text.
- Pressing outside an open editor, delete confirmation, or period chooser closes it. If that
  press leaves nothing focused, the table takes focus once the press ends. Pressing Tab or
  Escape out of the period chooser leaves focus on the destination control.

A press on the host's own page outside the workspace leaves focus where the browser puts it.
Call `focus()` when a press on a part of the host page belonging with the workspace (such as
its page title) leaves nothing focused. `focus()` moves focus to the table unless a Moneyflow
dialog or the search field holds focus, and does nothing while the first view is loading.

### Keep the view in the host's history

`viewState` stores Moneyflow's view query and a state object for each history entry:

```ts
interface ViewStateAdapter {
  readonly state: unknown // the state saved with the current entry, or null
  readonly query: string // the current entry's Moneyflow view query, without "?"
  push(state: unknown, query: string): void
  replace(state: unknown, query: string): void
  go(delta: number): void
  listen(restore: () => void): () => void // calls restore after back or forward
}
```

`historyViewState(path)` calls `history.pushState` and `history.replaceState` at `path` and
owns that page's query string. Use it only when nothing else writes browser history. If the
host uses a client-side router, implement `ViewStateAdapter` over the router's own history.

## Run setup

```svelte
<MoneyflowSetup
  apiBase="/embedded/moneyflow/"
  fetch={hostFetch}
  provider="monarch"
  name="Example Budget"
  oncomplete={(profileID) => showWorkspace(profileID)}
  oncancel={closeSetup}
/>
```

- Without `profileID`, setup creates a profile using the display name `name` (which is required
  in that mode). If the user cancels, setup removes the new profile again. A profile that
  already holds a saved sign-in, whose SimpleFIN setup began claiming a connection, or whose
  removal failed stays in the list, and setup explains why.
- `local` completes as soon as the profile exists. `csv` completes immediately for an existing
  profile and cannot create one.
- With `profileID`, setup reconnects or unlocks that profile.
- With `amazonSettings`, Amazon setup starts the import with those settings instead of
  prompting for currency and scale.
- Setup reads its props once on mount; mount a new `MoneyflowSetup` for each flow. Unmounting
  it stops setup and leaves any profile it already created in `needs_setup`.
- Without `chrome`, setup omits its top bar, theme button, status bar, `main` landmark, and
  banner so it fits inside the host's dialog or page. Setting `chrome` frames it as a
  standalone page.

## Fetch contract

The views call the host's `fetch(input, init)` with these guarantees:

- `input` is a `Request`, a `URL`, or a URL string whose path always starts with
  `<apiBase>api/v1/`.
- `POST` requests send JSON with `Content-Type: application/json`, except Amazon file uploads,
  which send `FormData`.
- Every request sets `redirect: 'error'`, sets no token header or `credentials` option, and
  never calls a standalone bootstrap endpoint.
- Error responses are RFC 9457 problem JSON, and the views show `detail`.

Standalone Moneyflow passes a `fetch` that attaches its page and profile mutation tokens. A
host passes a `fetch` that adds whatever its own admission requires, such as a session cookie
or authorization header.
