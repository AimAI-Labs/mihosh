<p align="center">
  <a href="https://github.com/AimAI-Labs/mihosh">
    <picture>
      <source srcset="assets/mihosh_bg.png">
      <img src="assets/mihosh_bg.png" alt="mihosh logo">
    </picture>
  </a>
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Bubbletea" src="https://img.shields.io/badge/Bubbletea-FF69B4?style=flat-square&logo=go&logoColor=white" />
  <img alt="Lipgloss" src="https://img.shields.io/badge/Lipgloss-9B59B6?style=flat-square&logo=go&logoColor=white" />
  <img alt="Cobra" src="https://img.shields.io/badge/Cobra-2ECC71?style=flat-square&logo=go&logoColor=white" />
  <img alt="Viper" src="https://img.shields.io/badge/Viper-E74C3C?style=flat-square&logo=go&logoColor=white" />
  <img alt="WebSocket" src="https://img.shields.io/badge/WebSocket-010101?style=flat-square&logo=socket.io&logoColor=white" />
</p>

# Mihosh

A terminal UI and CLI for mihomo. Manage proxy nodes, connections, logs, subscriptions, and configuration from your terminal.

See the [online documentation](https://aimai-labs.github.io/mihosh/) for setup, usage, configuration, and development.

## Release Channels (`main` vs `dev`)

| Channel | Branch | Tag Format | Distribution & Audience |
| --- | --- | --- | --- |
| **Stable** | `main` | `vX.Y.Z` | General users. Updates Homebrew (`Formula/mihosh.rb`) and supports in-app self-updates (non-Homebrew installs). |
| **Development** | `dev` | `vX.Y.Z-alpha.N` / `-beta.N` / `-rc.N` | Contributors & testers. RC tags also deploy GitHub Pages and update the Homebrew formula on `dev`. Stable self-updates ignore prereleases. |

Both branches run CI, `golangci-lint`, and CodeQL checks.

## Quick Installation

Supports Linux and macOS on amd64 and arm64. GitHub **Latest** and `install.sh` follow the most recent release, including alpha, beta, and RC builds. For a stable version, choose a plain `vX.Y.Z` tag from [Releases](https://github.com/AimAI-Labs/mihosh/releases).

### Homebrew

The tap follows `dev`, so `brew install` and `brew upgrade` can install an RC. For a stable build, download a `vX.Y.Z` release directly.

```bash
brew tap AimAI-Labs/mihosh https://github.com/AimAI-Labs/mihosh
brew trust AimAI-Labs/mihosh # Required on Homebrew 6+
brew install AimAI-Labs/mihosh/mihosh
```

Homebrew installations do not support in-app TUI automatic updates because the binary is managed inside Homebrew's Cellar. Mihosh still checks for newer stable releases and prompts you to upgrade via CLI (`mihosh update`) or Homebrew directly:

```bash
mihosh update       # auto-detects Homebrew and runs brew upgrade mihosh
brew upgrade mihosh
```

### Install Script

If the script requests a missing `.tar.gz` archive, use the manual installation instructions below.

```bash
curl -fsSL https://raw.githubusercontent.com/AimAI-Labs/mihosh/refs/heads/main/install.sh | bash
```

### Manual Installation

Download the binary for your system from [GitHub Releases](https://github.com/AimAI-Labs/mihosh/releases/latest). The release tag, also recorded in `version.txt`, replaces `<version>` in the filenames below. A `+` in the tag appears as `_` in the filename.

| System | Architecture | Binary |
| --- | --- | --- |
| Linux | amd64 (x86_64) | `mihosh-linux-amd64-<version>` |
| Linux | arm64 (aarch64) | `mihosh-linux-arm64-<version>` |
| macOS | amd64 (Intel) | `mihosh-darwin-amd64-<version>` |
| macOS | arm64 (Apple Silicon) | `mihosh-darwin-arm64-<version>` |

Each binary is also available as a `.gz` file. If you downloaded that file, run `gzip -d <filename>.gz` with the actual filename, then install the binary. For example, for Linux amd64 and tag `vX.Y.Z`:

```bash
sudo install -m 755 mihosh-linux-amd64-vX.Y.Z /usr/local/bin/mihosh
mihosh version
```

For older releases that provide a `.tar.gz` archive, use `tar -xzf` and install the extracted `mihosh` binary.
If an older Mihosh version only shows a release link for the new `.gz` files, use the install script or manual installation to upgrade.

To download a selected release through [gh-proxy.org](https://gh-proxy.org), use its tag in the download URL. For example, on Linux amd64:

```bash
version=vX.Y.Z
archive="mihosh-linux-amd64-${version//+/_}.gz"
wget -O "$archive" "https://gh-proxy.org/https://github.com/AimAI-Labs/mihosh/releases/download/$version/$archive"
```

### Development / Prerelease (`dev`)

To test upcoming changes or prereleases (`vX.Y.Z-rc.N` / `-beta.N` / `-alpha.N`), download a prerelease binary (or its `.gz` copy) from [GitHub Releases](https://github.com/AimAI-Labs/mihosh/releases) or build directly from `dev`:

```bash
git clone --branch dev https://github.com/AimAI-Labs/mihosh.git
cd mihosh
make build
```

Run `mihosh` to launch the TUI.

## TUI Screenshots

Screenshots were captured on a Linux test machine using the `en-US` interface and sample data.

### Nodes

![Nodes page with proxy groups, sample nodes, and latency results](assets/screenshots/nodes.png)

### Connections

![Connections page showing active connections and their traffic totals](assets/screenshots/connections.png)

### Logs

![Logs page showing Mihomo routing events](assets/screenshots/logs.png)

### Rules

![Rules page listing domain and IP routing rules](assets/screenshots/rules.png)

### Subscriptions

![Subscription cards showing the active plan, traffic usage, remaining quota, and expiration dates](assets/screenshots/subscriptions.png)

### Settings

![Settings page showing the en-US interface language and theme](assets/screenshots/settings.png)

### Core

![Core page showing Mihomo status and management options](assets/screenshots/core.png)

## License

Mihosh uses the [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE). This source-available license grants MIT-style permissions to everyone except Anthropic, PBC and the other parties defined in Section 2. Redistributions and derivative works must preserve that exclusion.
