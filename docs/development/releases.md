# Releases

A Moneyflow release ships one standalone binary per platform with the web app embedded, so
users need no Python, Go, Bun, or separate web server. Use this page to check what a release
contains, rehearse a build locally, and publish a release tag.

A local cross-build does not prove that a release was published or tested on every operating
system. Use `-rc.N` preview tags to validate a release before cutting a stable tag.

SimpleFIN ships as **experimental**. Its automated adapter, storage, CLI, web, and MCP gates
must pass. Live-bank testing does not block a release; community validation follows
[Help validate an institution](../guide/simplefin.md#help-validate-an-institution).
Public-demo success is not live-bank validation, and maintainers review institution evidence
before removing the experimental label.

## Release contents

Every release publishes six archives, `SHA256SUMS`, `install.sh`, and `install.ps1`:

| Platform | Architectures | Archive |
| --- | --- | --- |
| Linux | `amd64`, `arm64` | `moneyflow_VERSION_linux_ARCH.tar.gz` |
| macOS | `amd64`, `arm64` | `moneyflow_VERSION_darwin_ARCH.tar.gz` |
| Windows | `amd64`, `arm64` | `moneyflow_VERSION_windows_ARCH.zip` |

`VERSION` is the tag without its leading `v`. Each archive contains only `moneyflow` (or
`moneyflow.exe`) at its root. `SHA256SUMS` covers all six archives and both installer scripts.
Builds disable CGO and embed the version, source commit hash, and commit date. macOS and
Windows binaries are not publisher-signed or notarized; checksums detect download corruption,
not publisher identity.

See [Installation](../getting-started/installation.md) for install and update commands. The
installer replaces only the binary and never opens or migrates profiles.

## Local rehearsal

Follow [Develop Moneyflow](developing.md) to set up the pinned mise tools and private
temporary directory. Also install Bash, Git, `tar`, `zip`, `unzip`, and `sha256sum`. The
packaging script targets Linux (CI runs it on Ubuntu) and cross-compiles all six binaries
without a C compiler. Activate mise or prefix each command with `mise exec --`:

```bash
make web-install
make release-build RELEASE_VERSION=0.0.0-rc.0
```

Archives write to ignored `dist/release/`. The builder refuses to overwrite an existing
directory; pass `RELEASE_DIR=dist/rehearsal-2` for another run. Nothing is tagged, pushed, or
published.

Verify an extracted binary on a matching host, such as Linux arm64:

```bash
mkdir -p dist/extracted
tar -xzf dist/release/moneyflow_0.0.0-rc.0_linux_arm64.tar.gz -C dist/extracted
MONEYFLOW_RELEASE_TEST_BINARY="$PWD/dist/extracted/moneyflow" \
  MONEYFLOW_RELEASE_TEST_VERSION=v0.0.0-rc.0 go test ./scripts -count=1 -v
MONEYFLOW_MCP_TEST_BINARY="$PWD/dist/extracted/moneyflow" \
  go test ./internal/mcp -run '^TestMCPSubprocessInteroperability$' -count=1 -v
```

The release smoke test verifies version metadata and serves embedded HTML and JavaScript from
the extracted binary against temporary demo data. The MCP subprocess test checks reads, staged
edits, commits, and exports over `stdio`, plus HTTP token rotation, against an isolated
synthetic profile. Installer tests use loopback downloads and temporary installation
directories, never the user's installed binary or profiles.

## Publishing

`.github/workflows/release.yml` builds and verifies archives on pull requests and manual
workflow runs without publishing. Pushing an annotated tag triggers publication once all six
native smoke jobs pass. A stable tag (`vX.Y.Z`) must point to a commit on `main`, which the
workflow enforces. A preview tag (`vX.Y.Z-rc.N`) can point to any commit.

Choose the version deliberately; there is no Python version bump for Go releases. The
annotated tag message becomes the GitHub release notes, so include provider limitations and
data-format changes in that message.

After reviewing a clean, verified commit and obtaining approval to publish:

```bash
# Replace VERSION with the chosen version, such as X.Y.Z-rc.N.
# Write reviewed release notes to a local file outside tracked source.
git tag -a vVERSION -F /path/to/release-notes.md
git push origin refs/tags/vVERSION
```

The workflow uploads assets to a draft release and then publishes it. Preview tags are marked
as prereleases and do not replace the latest stable release. No PyPI credentials or
cross-repository tokens are needed. Only the release publication and documentation deployment
jobs receive repository-content write permission.

If upload or publication fails, inspect the workflow run and any draft release before
retrying. The workflow never overwrites an existing release. Never delete or move an
already-published tag to retry a build; cut a new version when the source changes.

After publication, install from the tagged assets on a clean machine and confirm
`moneyflow version` and `moneyflow web --demo`. A local cross-build alone cannot verify GitHub
publication or platform UI checks.

## Documentation and retired release tools

The stable release workflow invokes `.github/workflows/docs.yml` with the published tag,
building and deploying the Markdown from that tag. Prereleases leave the public website
unchanged. A manual docs deployment requires a stable tag and never deploys a working branch.
See [Maintaining the documentation](https://github.com/wesm/moneyflow/blob/main/docs/README.md).

The Python application and its PyPI publishing scripts are gone. Do not update the old
`stable` branch or publish a Python package to release Go.

Before deleting an old installed application or profile, follow
[Moving from Python to Go](../getting-started/transition.md). Publication never authorizes
deleting user data.
