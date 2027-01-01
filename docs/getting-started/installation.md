# Installation

Install Moneyflow as one standalone binary with the browser app built in. It runs on Linux,
macOS, and Windows on AMD64 and ARM64, and needs no Python, Go, or Bun runtime.

## Install the latest release

The installer downloads the archive for your operating system from
[GitHub Releases](https://github.com/wesm/moneyflow/releases) and verifies its checksum against
`SHA256SUMS`. Download the script, inspect it, and run it.

=== "Linux / macOS"

    ```bash
    curl -fsSL https://github.com/wesm/moneyflow/releases/latest/download/install.sh -o install.sh
    less install.sh
    sh install.sh
    ```

=== "Windows PowerShell"

    ```powershell
    Invoke-WebRequest https://github.com/wesm/moneyflow/releases/latest/download/install.ps1 -OutFile install.ps1
    Get-Content .\install.ps1
    .\install.ps1
    ```

The binary installs to `~/.local/bin` on Linux and macOS, and to
`%LOCALAPPDATA%\Programs\moneyflow\bin` on Windows. Set `MONEYFLOW_INSTALL_DIR` before running
the installer to choose a different folder. Add that folder to your `PATH` if your shell does
not find `moneyflow`.

To install a specific release, download the installer from that release and set
`MONEYFLOW_VERSION` to its tag, such as `MONEYFLOW_VERSION=vX.Y.Z sh install.sh`.

If you also have Python Moneyflow installed, run `moneyflow version` to confirm your shell
finds the Go binary.

## Verify your install

```bash
moneyflow version
moneyflow web --demo
```

The demo opens your browser with made-up data and needs no account. Demo data disappears when
you stop the server. Next, follow the [Quick start](quickstart.md).

## Update

Close Moneyflow and run the installer again. It replaces only the binary and never opens, edits,
or deletes your profiles.

## Download manually

Each release publishes `SHA256SUMS`, `install.sh`, `install.ps1`, and six archives:

| Operating system | Architecture | Archive |
| --- | --- | --- |
| Linux | AMD64 | `moneyflow_<version>_linux_amd64.tar.gz` |
| Linux | ARM64 | `moneyflow_<version>_linux_arm64.tar.gz` |
| macOS | AMD64 | `moneyflow_<version>_darwin_amd64.tar.gz` |
| macOS | ARM64 | `moneyflow_<version>_darwin_arm64.tar.gz` |
| Windows | AMD64 | `moneyflow_<version>_windows_amd64.zip` |
| Windows | ARM64 | `moneyflow_<version>_windows_arm64.zip` |

`<version>` is the release tag without the leading `v`.

1. Download your archive and `SHA256SUMS` from the same release.
2. Verify the archive's SHA-256 checksum against `SHA256SUMS`.
3. Extract `moneyflow` (or `moneyflow.exe`) to a directory on your `PATH`.

macOS and Windows binaries are not code-signed or notarized. Checksums detect corrupted
downloads; they do not prove publisher identity.

## Where your data lives

Profiles live in `~/.moneyflow` unless you set `MONEYFLOW_HOME`. Moneyflow refuses a directory
containing Python Moneyflow data so your Python files stay untouched. See
[Moving from Python to Go](transition.md).

## Build from source

Install [mise](https://mise.jdx.dev/getting-started.html) and `make`, then build `bin/moneyflow`
(`bin/moneyflow.exe` on Windows):

```bash
git clone https://github.com/wesm/moneyflow.git
cd moneyflow
mise trust
mise install
mise exec -- make web-install build
```

See [Develop Moneyflow](../development/developing.md) before running the test suite.
