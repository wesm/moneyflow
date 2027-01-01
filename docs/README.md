# Maintaining the documentation

Write documentation so a reader can use or maintain Moneyflow without reading its commit
history. Follow the
[documentation rules in AGENTS.md](https://github.com/wesm/moneyflow/blob/main/AGENTS.md#documentation).

## Where each fact belongs

| Reader question | Owning page |
| --- | --- |
| What is Moneyflow? | [Overview](index.md); README routes to guides |
| How do I install or update it? | [Installation](getting-started/installation.md) |
| How do I use the browser or MCP interface? | [Web](guide/web.md) and [MCP](guide/mcp.md) |
| How does an agent read the docs or operate Moneyflow safely? | [Agents](guide/agents.md) |
| What happens to my Python data? | [Moving from Python to Go](getting-started/transition.md) |
| How do I import and match Amazon purchases? | [Amazon purchases](guide/amazon-mode.md) |
| How does a provider connect, store credentials, or write changes? | Its guide under `guide/` |
| What does a command accept? | Command `--help`; [Command reference](reference/cli.md) routes to it |
| How do components fit together now? | [Architecture](architecture/index.md) |
| How do I build, test, and publish? | [Development](development/developing.md) and [Releases](development/releases.md) |
| How do I run Moneyflow inside another program? | [Embedding Moneyflow](development/embedding.md) |

Update the owning section when behavior changes, and link to it from related pages instead of
copying details. Keep exact commands, flags, limits, failure behavior, and authorization
requirements.

## What gets published

`docs/site-manifest.json` selects the published pages and redirects. `docs/zensical.toml`
defines the current navigation. List every published Markdown page in `docs/zensical.toml` so
`/llms.txt`, which agents read, covers it. The built site includes the homepage, the guides,
their Markdown copies, and `/llms.txt`. See [Website and publishing](architecture/website.md)
for the build pipeline and screenshot capture tools. Keep README and command `--help`
consistent with the current guides.

The documentation describes the release it ships with. Stable releases deploy the site from
their release tag after publication, so write for the next release. Prereleases do not replace
the public site. A manual deployment requires an explicit stable release tag.

Keep current contracts and their rationale in the architecture and user guides, and use Git
history for implementation chronology. Describe unbuilt work explicitly as a limitation; an
approved proposal is not evidence that a feature exists.

## Check a documentation change

Set up the mise tools and private temporary directory from
[Development](development/developing.md). The website build captures `web-browse.png` using
Playwright Chromium, so install the frontend dependencies and Chromium once (prefix each
command with `mise exec --` if mise is not active in your shell):

```bash
make web-install
cd web && bunx playwright install --with-deps chromium && cd ..
```

Then install the locked docs environment and run the tests and build checks:

```bash
uv sync --project docs --frozen
make docs-test
make docs-check
```

`make docs-check` lints Markdown, checks arrow-list formatting, and builds the site into
ignored `site/`. `docs/tools/site.ts` stages only manifest-listed pages, leaves this README in
the repository, and checks links, canonical metadata, Markdown copies, `llms.txt`, and
navigation coverage across the complete built site.

To preview the built site locally:

```bash
make docs-serve
```

Open `http://127.0.0.1:8000/` and rebuild after editing.

When a screenshot materially helps a reader, capture the existing synthetic browser demo
fixtures and inspect the rendered image. Never capture private profiles or label a Python
screenshot as the Go application. Generated screenshots and embedded web assets stay ignored;
retained visual assets belong on a separately managed orphan-assets branch.

The documentation toolchain uses Python and uv. The Moneyflow application, its tests, release
archives, and end users do not require Python. Do not restore the Python application for docs
builds.
