# Website and publishing

Read this page to understand how Moneyflow builds, verifies, previews, and deploys
`moneyflow.dev`. The build produces one static site containing a hand-written homepage at `/`,
Zensical documentation at `/docs/`, Markdown copies of every docs page, and an agent index
at `/llms.txt`. These are public website routes, not routes served by the local financial web
application.

## Build and inspect

Follow [Check a documentation change](https://github.com/wesm/moneyflow/blob/main/docs/README.md#check-a-documentation-change)
to install mise tools, Playwright Chromium, and the private temporary directory. From the
repository root, with mise activated (or each command prefixed by `mise exec --`), run:

```bash
make web-install
cd web && bunx playwright install chromium && cd ..
make docs-test
make docs-check
make docs-browser-test
make docs-serve
```

| Command | What it does |
| --- | --- |
| `make docs-test` | Runs unit tests for staging, redirects, Markdown copies, `/llms.txt`, and the built-site checker |
| `make docs-check` | Lints Markdown, checks arrow lists, builds the site, and runs the built-site checker |
| `make docs-browser-test` | Opens the built site in Chromium to check homepage lightbox keyboard controls, Markdown links, and phone-width layout |
| `make docs-serve` | Builds, checks, and serves the site locally |

`make docs-serve` listens only on `http://127.0.0.1:8000/` and serves the entire assembled
site. It sends `.md` files as `text/markdown; charset=utf-8` and `.txt` files as
`text/plain; charset=utf-8` so browsers display them inline instead of downloading them.
Rebuild after editing source files because the preview server does not watch for changes.
`docs/pyproject.toml` and `docs/uv.lock` pin a separate documentation environment that installs
no part of the Python application.

`docs/site-manifest.json` controls which files publish:

- `current` lists the staged docs pages and their stylesheet.
- `static` lists the homepage and its assets under `docs/website/`.
- `redirects` maps retired routes to current pages.

`docs/tools/site.ts` stages the selected files into ignored `docs/.site-work/`, runs Zensical
with `docs/zensical.toml`, and assembles ignored `site/`. It removes only those owned output
directories before rebuilding; never hand-edit them. Page edit links come from `edit_uri` in
`docs/zensical.toml`.

## Pages for agents

Agents read Markdown more reliably than themed HTML, so the build publishes both. Each
published docs page's Markdown source is copied unchanged to its source path under `/docs/`:

| HTML page | Markdown copy |
| --- | --- |
| `/docs/` | `/docs/index.md` |
| `/docs/guide/web/` | `/docs/guide/web.md` |
| `/docs/architecture/` | `/docs/architecture/index.md` |

Section index pages keep their `index.md` name so relative `.md` links inside the copied files
resolve to other copies exactly as they do in the repository.

Every published docs page links to its Markdown copy in two places: `docs/overrides/main.html`
adds `<link rel="alternate" type="text/markdown">` to the page head, and
`docs/overrides/partials/actions.html` adds a visible **View as Markdown** link beside the
page title. Both templates derive the source path from the page's edit URL.

The build generates `/llms.txt` in the [llmstxt.org](https://llmstxt.org/) format:

- An H1 heading, `Moneyflow`.
- A blockquote containing `site_description` from `docs/zensical.toml`.
- A paragraph explaining the Markdown copies.
- One H2 heading per top-level navigation section, listing each page as
  `- [Title](https://moneyflow.dev/docs/<path>.md): description`.

Each entry's title comes from the page's H1, and its description comes from the opening
paragraph with links reduced to plain text. The build reads both from the staged page and
reads navigation from `docs/zensical.toml` so `/llms.txt` cannot drift from the docs. The
build fails if a navigation page is unpublished or lacks an H1 and opening paragraph. Nested
navigation sections appear under their top-level section.

## What the checker enforces

`bun docs/tools/site.ts check` reads the built `site/` directory and fails if any of these
conditions occur:

- A same-site link, asset, or fragment anchor does not resolve.
- A page other than a 404 or redirect lacks the canonical URL for its route.
- A docs page other than `docs/404.html` lacks its Markdown copy, its alternate link, or its
  visible Markdown link, or either link points to the wrong target.
- `/llms.txt` is missing, or one of its links does not resolve to a built file.
- A Markdown page in `site-manifest.json`'s `current` list is missing from `nav` in
  `docs/zensical.toml`.

Inspect representative pages in a browser too. A passing link checker does not prove that a
responsive layout or keyboard focus is usable.

## Homepage

The homepage is hand-written HTML in `docs/website/index.html`, styled by
`docs/website/styles/site.css`. It follows the reader's light or dark system setting. Write it
for experienced users in plain language that leads with outcomes, without narrating the
interface key by key. It contains five sections in order:

1. The hero, with the browser capture.
2. What you can do.
3. Ways to use Moneyflow (browser, command line, and AI assistants via MCP), each with its
   command and guide, plus links to `/llms.txt` and the agent guide.
4. Data sources, showing where each source's committed edits go.
5. Install and demo commands, matching [Installation](../getting-started/installation.md).

Preserve the skip link, landmarks, alt text, focus outlines, and lightbox keyboard behavior
when editing the homepage.

## Real application captures

The homepage uses real application captures rather than illustrations. Every site build runs
`make docs-screenshots`, which builds `bin/moneyflow` and runs `docs/tools/capture.ts` with
Playwright Chromium against `moneyflow web --demo`, using the isolated browser-test server
helper and generated synthetic transactions in a temporary SQLite profile. No live profile or
provider is involved.

Each run captures the merchant totals view once at `1440x900` (2x scale, dark color scheme) to
`docs/.screenshots/web-browse.png`, copies it into `site/screenshots/web-browse.png`, and
exits. The lightbox supports keyboard activation, Escape, a Close button, and focus
restoration. Image links still open directly without JavaScript, keeping the original PNG
available for full-resolution inspection.

Generated PNGs live in ignored `docs/.screenshots/` and are rebuilt on every site build rather
than committed. If durable visual assets are retained later, they belong on a separately
managed orphan-assets branch.

## Redirects

Routes from the retired Python documentation, such as `/guide/ynab/`, generate static HTML
redirect pages pointing to their matching routes under `/docs/`, and `/guide/` redirects to
`/docs/`. Each redirect preserves a bookmark's query string and fragment and offers a fallback
link without JavaScript. Add redirects to `docs/site-manifest.json` only with a reviewed
destination.

## Publication is a separate action

CI build checks validate the combined output and upload `site/` as an artifact without
publishing. The deploy workflow (`.github/workflows/docs.yml`) runs after a stable release or
through manual dispatch with a stable release tag, targeting the `documentation-production`
GitHub environment. An environment name alone is not approval protection; repository settings
must enforce required reviewers.

Before the first authorized deployment:

1. Review the built artifact, the install commands, and the transition guide.
2. Configure and verify required reviewers for `documentation-production` in GitHub.
3. Disable the old automatic documentation deployment on the `stable` branch. Changing a
   workflow on `main` does not update the copy on `stable`.
4. Confirm that GitHub Pages still uses the intended `gh-pages` output and `moneyflow.dev`
   domain.
5. Dispatch deployment for a published stable Go release tag. The workflow verifies that the
   tag is annotated and belongs to `main`, and rejects drafts and prereleases. The homepage,
   docs, `/llms.txt`, and redirects publish together. Afterward, verify old deep links,
   search, and Markdown copies on the public site.

Do not interpret a local build, commit, or uploaded preview artifact as permission to publish,
change DNS, or release the Go application. See [Go cutover](cutover.md) for remaining release
and data-transition gaps.
