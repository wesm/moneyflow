# Test the browser UI

Use this page to run and extend Moneyflow's browser tests, UI harness scenarios, and chart
accessibility contracts. Moneyflow tests its UI across two layers, both on synthetic data
without touching real provider sessions: Playwright drives the real browser app against a Go
test server, and the UI harness runs scripted and fuzzed editing scenarios through the
application service and the browser while keeping replayable evidence when a run fails.

Use the pinned mise toolchain and the
[private temporary directory](developing.md#set-a-private-temporary-directory-on-unix) that
Unix tests require.

## Browser tests

The Playwright suite lives in `web/tests/*.spec.ts`. `web/playwright.config.ts` defines three
projects: `chromium`, `firefox`, and `webkit`. Tests tagged `@smoke` in their title run on all
three browser engines; the remaining specs run on Chromium only.

`make web-e2e` runs four steps in order:

1. The full Chromium suite, excluding the chart performance test.
2. The `@smoke` tests on Firefox.
3. The `@smoke` tests on WebKit.
4. `performance.spec.ts` on Chromium alone with one worker, so other workflows do not compete
   with its timing measurements.

Before workers start, Playwright's global setup compiles `cmd/moneyflow`,
`internal/tools/webtestserver`, and `internal/tools/seedprofile` once per invocation and
removes them afterward. Each worker runs its own demo server, while editing and provider specs
create fresh servers and profiles. CI uses 2 workers; local runs use half the logical CPU
count, capped at 32. CI retries a failed test twice, except `scenario.spec.ts`, which never
retries.

Install the pinned browsers once, then run a focused spec after `make web-embed`:

```bash
bun run --cwd web playwright install --with-deps chromium firefox webkit
bun run --cwd web test:e2e -- editing.spec.ts --project=chromium
bun run --cwd web test:e2e -- keyboard.spec.ts --project=firefox --grep @smoke
bun run --cwd web test:e2e -- performance.spec.ts --project=chromium --workers=1
```

`make verify-web` builds frontend assets once and runs every browser test once. These focused
targets are useful during development and are also covered by `make verify-web`:

| Target | Runs |
| --- | --- |
| `make test-editing-go` | Editing, identity, restart, deletion, duplicate, drill, privacy, and export Go tests across `internal/app` and `internal/api` |
| `make test-editing-e2e` | `test-editing-go`, then the `base-path`, `editing`, `managers`, `origin`, `restart`, and `review` specs on Chromium |
| `make test-provider-e2e` | The `provider` and `refresh` specs on Chromium |
| `make test-amazon-e2e` | The `amazon-import` spec on Chromium |

Locate elements by ARIA role and accessible name rather than CSS class or DOM position, as
[Chart contracts](#chart-contracts) describes. Tag a test `@smoke` when a browser-engine
difference in focus, keyboard handling, or scrolling could break it.

## UI harness

The UI harness runs the real application service and browser handlers against a small
synthetic account. It checks edit scope, pending versus committed data, provider calls,
recovery, and audit output. These developer tools are not compiled into the released binary.

### Run a scenario

Build embedded frontend assets before browser runs:

```bash
make test-ui-scenarios
make fuzz-ui
make ui-probe UI_PROBE_ARGS='--seed 7'
make ui-probe-web UI_PROBE_ARGS='--seed 1'
```

- `make test-ui-scenarios` runs the Go scenarios (`./internal/uitest/...` and
  `./internal/tools/uiprobe`) and Playwright's `scenario.spec.ts`.
- `make fuzz-ui` spends 30 seconds fuzzing service histories (`FuzzFilteredEditing`) with 2
  workers. Go saves failing fuzz inputs in its usual corpus, and each failing history also
  retains its expanded actions so you can replay it without reproducing the random generator.
- `make ui-probe` and `make ui-probe-web` create a fresh directory under `.cache/ui-harness/`
  and print its path and replay command. Seeds pick merchant, category, or hide journeys; the
  service campaign also varies undo, redo, reopen, and uncertain writes. Pass `--headed` to
  `ui-probe-web` to watch actions in a visible browser; headless runs keep screenshots and a
  Playwright trace for inspection.

### Replay and reduce a failure

Copy the printed replay command. Each replay starts from fresh local and simulated provider
state rather than continuing the failed account:

```bash
make ui-probe UI_PROBE_ARGS='--replay /absolute/run/actions.jsonl --reduce'
make ui-probe-web UI_PROBE_ARGS='--replay /absolute/run/actions.jsonl'
```

Service reduction tries at most 24 shorter histories and accepts only candidates that reproduce
the original assertion failure, such as an incorrect target set or an unexpected full
download. A missing setup step or timeout does not qualify. `reduced.jsonl` saves the shorter
sequence while keeping the original actions and candidate runs available. Browser replay is
supported, while automatic minimization of browser timeouts is not.

| Artifact | Contents |
| --- | --- |
| `run.json` | Fixture, layer, seed, clock, and runtime metadata |
| `actions.jsonl` | Exact service operations or UI input actions |
| `checkpoints.jsonl` | Service observations and the first failed assertion |
| `steps.jsonl`, `observation-*.json` | Browser actions and committed, pending, and provider observations |
| `screen-*.png`, `failure.png`, `trace.zip` | Browser screenshots and Playwright trace |
| `state/`, `server/home/` | Isolated SQLite profile and separate simulated provider state |

All fixture values are synthetic. Never place personal exports, screenshots, credentials, or
provider logs in harness directories. Probe artifacts stay git-ignored; delete old run
directories when they are no longer useful.

### Add a regression

- `internal/uitest` owns the hand-reviewed 7-transaction fixture and synthetic provider. Its
  seven transactions distinguish two visible September source rows from a hidden row, an
  earlier year, another month, another account, and a destination merchant. Expected targets
  use literal external IDs; tests must never derive them using the production filter or
  mutation planner.
- `internal/uitest/runtime` composes the real SQLite store and `app.Service` with the
  simulator. The simulator preserves omitted fields, rejects missing targets, records calls,
  and persists applied writes before returning an unknown outcome. Faults can reject, block,
  or apply and block an update, while concurrent calls may still complete. Assert final
  effects and request budgets rather than an artificial call order.
- `internal/tools/webtestserver --scenario` is a test-only composition of the production API
  and browser UI. `web/scripts/scenario-server.ts` manages the child process and its private
  root under `TMPDIR`. `stop` preserves both stores, `restart` reattaches the provider, and
  `finish` deletes successful runs while copying closed stores into failure artifacts. Test
  controls observe state and schedule faults, while editing actions still flow through the
  rendered UI and production handlers. Browser restart scenarios kill the process abruptly to
  exercise crash recovery. No scenario controls exist in the production binary.

Logical application time starts at `2026-10-15 12:00 UTC`, and browser scenarios also pin the
browser clock and timezone. Deadlines, polling intervals, and process lifetimes use real
elapsed time. Random IDs and wall-clock audit timestamps are not byte-for-byte replay
guarantees.

## CI and manual checks

The `go` matrix and the `race` job in `.github/workflows/go.yml` run the Go scenarios. The
`web` job in `.github/workflows/web.yml` runs `make web-e2e`, including `scenario.spec.ts`.
Synthetic failure artifacts are kept for 7 days. Set `MONEYFLOW_UI_ARTIFACTS` to an absolute
private directory to save native fuzz and Go scenario failure artifacts in a specific place;
otherwise they stay under the private `TMPDIR`.

The browser probe provides a repeatable starting point for a manual usability pass. Inspect
both themes, narrow layouts, keyboard focus, filtering, editing, review, recovery, and empty
results. The period chooser picks dates from calendars and lists and does not accept typed
dates. Browser scenarios verify completed and discarded write results alongside exact
committed amounts and provider calls.

## Chart contracts

Browser tests locate charts by ARIA role and accessible name rather than CSS class or
position. Amounts in accessible names come from the server's `display` strings or from
`formatMinor`, so tests compare them against literal synthetic values:

| Element | Role and accessible name |
| --- | --- |
| Chart row | Region `Charts`; the `Charts` switch shows or hides it while the KPI strip stays visible |
| Phone drawer | Dialog `Moneyflow visualizations`, holding the KPI strip and the chart row |
| KPI strip | Description list of terms such as `Income`, `Spending`, `Net`, `Savings rate`, `Avg per transaction`, and `Transactions` |
| Cash flow | Group `Cash flow`; one button per period named `{label}, in {in}, out {out}, net {net}` |
| Composition | List named by its panel title (such as `Where it went`); one button per bar named `{label}, {share}, {net}`, where `{share}` ends in `%` and `{net}` is signed |
| Heatmap | Group `Daily spending`; one cell per day named `{Mon D, YYYY}, out {out}`, adding `, in {in}` when In is nonzero |

Cash-flow labels for days arrive as ISO dates in the response. The axis shows the day number,
adding the month where it changes and the year where that changes (`Jan 1`, `10`, `Feb 2`,
`Jan 2025`), while button names show the full date (`Sep 15, 2026, in …`). Month and year
labels come from the server.

When columns crowd, the axis labels every few columns. It chooses the smallest step at which
each label, measured in the axis font, keeps at least `6 px` from the next and stays inside
the chart; edge labels shift inward. Month steps divide 12, and day steps count from the first
day of each year so the label naming the year always appears.

Double-clicking a composition bar drills into its row. `performance.spec.ts` times that drill
(`chart_drill`, 70 ms p95) and moving the cursor to a new cash-flow column (`chart_cursor`,
40 ms p95); both budgets live in `web/budgets.json`. That spec runs with Playwright tracing
disabled because tracing snapshots the page inside the timed window. Every other spec keeps
the configured tracing.

The 70 ms `chart_drill` limit is sized for GitHub's Ubuntu runners. The earlier 30 ms limit
was never met there: the chart it replaced measured 31 to 37 ms, and drilling now also draws
the transaction view's calendar heatmap in the same task. The limit comes from 4x
CPU-throttled local runs, which measure slightly above those runners, plus headroom.
