<div align="center">
  <p>English · <a href="README.md">简体中文</a></p>
  <img src="website/assets/goim.png" width="84" height="84" alt="GoIM logo" />
  <h1>GoIM</h1>
  <p><strong>Local network messaging and file sharing</strong></p>
  <p>
    <a href="https://ytltt.cn/goim/en/">Website</a> ·
    <a href="https://ytltt.cn/goim/en/docs/robots/">Robot API</a> ·
    <a href="https://github.com/Ezreal-byte/GoIM/releases/latest">Download</a> ·
    <a href="#quick-start">Quick start</a> ·
    <a href="#firewall-ports">Firewall ports</a> ·
    <a href="#interoperability-and-compatibility">Compatibility</a>
  </p>
  <p>
    <a href="https://qm.qq.com/cgi-bin/qm/qr?k=&amp;group_code=1084364974"><img src="docs/assets/community/qq.svg" alt="QQ group 1084364974" /></a>
    <a href="https://www.kdocs.cn/l/cdcdb0XI3TTt"><img src="docs/assets/community/wechat.svg" alt="WeChat group" /></a>
    <a href="https://linux.do/"><img src="docs/assets/community/linuxdo.svg" alt="LINUX DO homepage" /></a>
  </p>
  <p>
    <a href="https://atomgit.com/Ezreal-byte/GoIM" target="_blank" rel="noopener noreferrer"><img src="https://atomgit.com/Ezreal-byte/GoIM/star/new_badge.svg" alt="AtomGit G-Star" width="250" height="54" /></a>
  </p>
  <a href="website/assets/screenshots/chat-dark.png">
    <img src="website/assets/screenshots/chat-dark.png" alt="GoIM group chat in dark mode with group announcement, pinned messages, emoji reactions, @mentions, quote reply, and chat files" width="100%" />
  </a>
</div>

GoIM is a native desktop messenger and file-sharing app built with Go and [Viva](https://github.com/vivaui/viva). Devices on the same LAN (or across routed private subnets) discover each other directly, exchange messages, voice calls and files, and keep chat history locally. Recipients can browse or upload to LAN file shares in any browser without installing a client.

<table>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/contacts-light.png"><img src="website/assets/screenshots/contacts-light.png" alt="Grouped contacts and profile details with one-click voice call, video call, remote desktop, and chat" /></a><strong>Contacts &amp; quick actions</strong></td>
    <td width="50%"><a href="website/assets/screenshots/transfers-dark.png"><img src="website/assets/screenshots/transfers-dark.png" alt="Transfer list showing progress and status for chat, file share, and web uploads" /></a><strong>Transfers</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/shares-light.png"><img src="website/assets/screenshots/shares-light.png" alt="Member shares with file and folder selection, access modes and downloads" /></a><strong>Desktop file sharing</strong></td>
    <td width="50%"><a href="website/assets/screenshots/lan-share-directory.png"><img src="website/assets/screenshots/lan-share-directory.png" alt="Shared folder in a browser with file type icons, sizes and download links" /></a><strong>LAN file sharing in a browser</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/print-sharing.png"><img src="website/assets/screenshots/print-sharing.png" alt="Three shared printers with availability, paper sizes, color and duplex options, followed by recent jobs" /></a><strong>Printer sharing</strong></td>
    <td width="50%"><a href="website/assets/screenshots/localsend.png"><img src="website/assets/screenshots/localsend.png" alt="LocalSend send page listing an iPhone, an Android tablet and a MacBook on the LAN, with one device selected" /></a><strong>LocalSend transfers</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/settings-network.png"><img src="website/assets/screenshots/settings-network.png" alt="Network & Interoperability settings with protocol toggles and Cross-Subnet IP Scan" /></a><strong>Interoperability &amp; Cross-Subnet Scan</strong></td>
    <td width="50%"><a href="website/assets/screenshots/update-mirror.png"><img src="website/assets/screenshots/update-mirror.png" alt="LAN Update Mirror admin console with cached versions, platform packages, and distribution stats" /></a><strong>LAN Update Mirror</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/robot-cards.png"><img src="website/assets/screenshots/robot-cards.png" alt="Group robot Webhook messages showing Markdown, interactive ActionCard, and Link cards" /></a><strong>Group Robots &amp; Rich Cards</strong></td>
    <td width="50%"><a href="website/assets/screenshots/robot-modal.png"><img src="website/assets/screenshots/robot-modal.png" alt="Owner-hosted Group Robot manager modal showing local port 47843, access token, and HMAC signing settings" /></a><strong>Robot Manager &amp; Security</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/chat-light.png"><img src="website/assets/screenshots/chat-light.png" alt="Group chat in light mode with Feishu-style left-aligned layout, emoji reactions, quote reply, and file panel" /></a><strong>Light theme &amp; Left-aligned chat</strong></td>
    <td width="50%"><a href="website/assets/screenshots/contacts-dark.png"><img src="website/assets/screenshots/contacts-dark.png" alt="Dark-mode contacts with 2x2 mosaic group avatars and direct voice, video, and remote desktop actions" /></a><strong>Contacts in dark mode</strong></td>
  </tr>
</table>

## Features

| Messaging &amp; Collaboration | Transfers, Sharing &amp; Operations |
| --- | --- |
| Direct and group chats, quote replies, group announcements, pinned messages, emoji reactions, `@mention` alerts, and typing indicators | Receive prompts, Save As, cancel, retry, resume, and native in-app video playback |
| Text, emoji, images, files, 2×2 circular mosaic group avatars, recall re-edit, and split or left-aligned chat layouts | End-to-end mTLS and SHA-256 verification; owner-hosted LAN Group Robot Webhooks ([API Docs](https://ytltt.cn/goim/en/docs/robots/)) |
| Local history, centered `Ctrl+K` global &amp; message search, unread counts, pinned chats, and offline redelivery | File/folder links, QR codes, per-project passwords, and browser uploads |
| Contact groups, department auto-grouping, 6 standalone themes, profile popovers, and Chinese/English UI | Cross-subnet IP scan / DNS-SD discovery, printer sharing, LocalSend, and LAN update mirror |

Direct chats support two-way voice calls with incoming-call acceptance, hang-up, microphone mute, speaker toggle, echo cancellation, and noise suppression. Configure audio devices and volume under **Settings → Calls**.

**Print Sharing** lets members share local printers and submit print jobs in a separate window. Pin frequently used printers from their cards, and set, change, or remove an optional password under **My shares → Edit share**. Protected printers store a local per-printer authorization after first verification and re-verify if the password changes. Files are never accepted or submitted to the system print queue before authorization succeeds.

Enable LocalSend under **Settings → Network** to add a **LocalSend** entry to the sidebar and exchange files, folders, and text with LocalSend clients on phones, tablets, and desktops, with per-file selection and receive PIN support.

Use `Alt+A` or the scissors in the composer to capture your screen. Windows and macOS 13.3+ use the bundled Shotlet helper for annotation, scrolling capture, OCR, and pinning (plus screen recording on Windows and macOS 15+). Linux and macOS 13.0–13.2 use GoIM's built-in tool. On macOS, grant screen recording permission for Shotlet on first use.

## Install

Choose your platform and architecture from [GitHub Releases](https://github.com/Ezreal-byte/GoIM/releases/latest).

| Platform | Architecture | Package formats |
| --- | --- | --- |
| Windows | x64, ARM64 | `Setup.exe`, `.zip` (portable) |
| macOS 13 or later | Intel, Apple silicon | `.dmg`, `.zip` |
| Linux (X11 or XWayland) | x64, ARM64 | `.deb`, `.tar.gz` |

Linux packages use Viva's pure-Go build path and do not require GLIBC 2.32 or 2.34. Release validation permits only baseline libc, libpthread, and libdl and rejects symbol requirements newer than GLIBC 2.28, so the `.deb` installs on UOS V20, Kylin V10, Debian 10, and newer systems. Runtime libraries for libc, X11, XKB, Vulkan, and ALSA (`libasound2`) are still required.

Chat videos use Viva's native player. Linux loads GStreamer 1.10+ on demand; on Debian/Ubuntu with portable archives, run `sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav`.

Linux file dialogs prefer XDG Portal or zenity/kdialog and automatically fall back to the bundled helper (`lib/goim/file-dialog`) with no network access required. Under **Settings → Security & Data**, you can copy or export a redacted diagnostic report.

Windows `Setup.exe` installs for the current user; portable `.zip` archives run directly from any writable folder. Extract archives completely so GoIM can locate its bundled screenshot helper. Windows builds have no commercial Authenticode signature and macOS builds are ad-hoc signed. Verify downloads with `SHA256SUMS`.

### Software updates &amp; LAN Update Mirror

Automatic update checks run at startup and every 6 hours (retrying after 30 minutes on failure) and can be toggled under **Settings → Updates & About**. Windows per-user `Setup.exe` installs, writable **Windows portable (`.zip`)** installs, and writable macOS `GoIM.app` bundles support signed in-app self-update with Ed25519 signature and SHA-256 verification. Linux `.deb` installs download the matching package for the system package manager.

**Air-gapped LAN upgrades**: An administrator can enable **Serve as LAN update mirror** under **Settings → Updates & About** (with an optional fixed listening port such as `18080`), then open the **Update Mirror** sidebar console to pull official signed releases from GitHub or offline-import packages and mark one as `Latest`. LAN clients switch their update source to that admin peer (or a manual LAN URL) to detect and download updates with automatic `503` staggered queuing, full official Ed25519 signature verification, and a built-in `/u/` browser fallback download page.

### Clear local data

**Settings → Security & Data → Clear all user data** asks for confirmation, stops networking and background tasks, closes the database, and wipes the local identity key, contacts, chats, passwords, settings, and app-data caches. Downloaded files, shared originals, and screenshots are preserved.

## Quick start

1. Run GoIM on two devices on the same LAN (or routed private network).
2. Use the search field at the top of **Contacts** to find devices, or click **Connect by IP** at the bottom of the sidebar and enter an IP or `IP:47842` (GoIM, Neiwangtong, and FeiQ/IPMSG are detected automatically).
3. Send text, images, videos, or files; right-click any bubble to quote-reply or recall. Chat videos under 500 MiB download automatically for instant playback.
4. Add files or folders under **File sharing** to copy LAN links/QR codes or enable **Device share homepage** for browser-based browsing, downloads, and uploads.
5. Open **Print sharing** to choose a shared printer and submit print jobs, then track status under **Recent prints**.

### Discover devices across routed subnets

When VLANs or offices are routable at L3 but block broadcast/multicast, GoIM supports two cross-subnet discovery mechanisms:

#### Option 1: Cross-Subnet IP Scan (DNS-free, FeiQ-style)

Expand **Cross-Subnet IP Scan** under **Settings → Network**, enable it, and add private IPv4 ranges (`172.16.10.1 - 172.16.10.254`), CIDR blocks (`172.16.10.0/24`), single IPs, or import a text list. GoIM probes **GoIM, Neiwangtong, and FeiQ/IPMSG** peers in rate-limited unicast batches (configurable batch size and interval), automatically skipping local and already-online IPs, with an optional 5-minute background refresh. Only private IPv4 ranges are allowed (up to 1,024 IPs per range and 4,096 IPs total).

#### Option 2: Internal DNS-SD discovery (for large GoIM-native deployments)

Publish a DNS SRV record for an always-on GoIM entry point and an A/AAAA record for its host:

```dns
_goim._tcp.office.example.  60 IN SRV 0 0 47842 entry.office.example.
entry.office.example.       60 IN A   10.10.1.20
```

Configure the same internal DNS server (default port `53`) and discovery domain (default `goim.internal`) under **Settings → Network → Advanced network settings · Cross-subnet DNS-SD discovery** on the entry point and clients. The entry point only introduces peer addresses; messages and files stay direct over mTLS.

## Firewall ports

When using host firewalls (Windows Defender Firewall, UFW, firewalld) or inter-VLAN ACLs, allow the ports below according to the features you enable (you can also check active rules via the built-in firewall inspector under **Settings → Network**):

| Feature | Port | Protocol | Direction | Default | Purpose |
| --- | --- | --- | --- | --- | --- |
| **GoIM native transport** | `47842` | TCP | Inbound / Outbound | Enabled | mTLS channel for chats, files, groups, voice calls, remote desktop, print sharing, and update mirror announcements (configurable via `--listen`) |
| **GoIM discovery** | `47841` | UDP | Inbound / Outbound | Enabled | LAN IPv4 multicast discovery (`239.192.77.77:47841`) and cross-subnet unicast IP scan discovery |
| **Group Robot Webhook** | `47843` (configurable) | TCP | Inbound | On demand | Local HTTP Webhook server on the group owner's client; listens only while at least one owned robot is enabled ([API Docs](https://ytltt.cn/goim/en/docs/robots/)) |
| **Web file share / LAN Update Mirror** | Ephemeral (fixed optional) | TCP | Inbound | On demand | Browser file sharing and `/u/` LAN update mirror HTTP distribution; admins can pin a fixed port (e.g. `18080`) in mirror settings for ACLs |
| **Cross-subnet DNS-SD** | `53` (configurable) | UDP / TCP | Outbound | Disabled | Queries `_goim._tcp.<domain>` SRV and A/AAAA records on the configured internal DNS server |
| **Neiwangtong discovery** | `9011` (configurable) | UDP | Inbound / Outbound | Enabled | Broadcast discovery and cross-subnet unicast probes for Neiwangtong |
| **Neiwangtong control** | `9012` | UDP | Inbound / Outbound | Enabled | ENet profile handshake, direct and group chat control session |
| **Neiwangtong files &amp; avatars** | `9013` | TCP | Inbound / Outbound | Enabled | File and avatar transfers (folder sends and reverse media may open an ephemeral TCP listener) |
| **FeiQ / IP Messenger (IPMSG)** | `2425` (configurable) | UDP + TCP | Inbound / Outbound | Enabled | UDP for discovery, cross-subnet keepalive, messages, nudges, and inline images; TCP on the same port for file and folder downloads |
| **LocalSend** | `53317` | UDP + TCP | Inbound / Outbound | Disabled | UDP multicast discovery (`224.0.0.167` / `ff02::114`); TCP HTTPS/HTTP transfers for files and text |

> For GoIM-only deployments (with `--no-compatibility` or legacy protocols disabled in settings), only **TCP `47842`** and **UDP `47841`** are required (plus the HTTP port if browser sharing or the LAN update mirror is enabled).

## Interoperability and compatibility

GoIM automatically selects the right protocol per peer. Manage adapters under **Settings → Network**, or pass `--no-compatibility` to run GoIM-only.

| Client | Verified capabilities | Details |
| --- | --- | --- |
| **Neiwangtong `3.4.3055`** | Auto discovery and cross-subnet unicast scan; two-way direct and group text, emoji, images, files, folders, recall, offline delivery, profile/group avatars, optional auto-accept group invites, and >4 GiB direct files. | [Neiwangtong compatibility](docs/neiwangtong-compatibility-progress.md) |
| **FeiQ 2013 (`3.0.0.2`)** | End-to-end verified on stock Windows and WSL Wine 10.0: auto discovery and cross-subnet keepalive, extended header negotiation, two-way Chinese text &amp; 80+ emoji, window nudge, inline images (including LZW), files, nested folders, rejection sync, and basic group text. | [FeiQ compatibility](docs/ipmsg-compatibility-progress.md) |
| **IP Messenger `5.9.1`** | 12 automated stock checks passed: auto discovery, two-way Chinese text, file transfers, resume/retry, and offline text delivery. | [IP Messenger compatibility](docs/ipmsg-compatibility-progress.md) |
| **LocalSend `v2.2`** | Two-way file, folder, and text transfers with Android, iOS, macOS, Windows, and Linux LocalSend clients, including per-file approval and receive PIN. | Built-in (Settings → Network) |

## Build from source

Use the Go version pinned by CI (currently 1.27.3). Go downloads the exact Viva revision from [`go.mod`](go.mod). When working on Viva itself, you can make a local Go workspace that includes both repositories.

```sh
go test ./... -count=1
go vet ./...
go run ./cmd/goim
```

On Windows, `pwsh -File scripts/start-temp-dev.ps1` builds and starts a client with its own profile and download directory. Add `-Loopback` to disable LAN discovery and legacy adapters, or run `scripts/start-dual.ps1` for two clients connected over loopback.

Windows and macOS packaging builds the Shotlet capture SDK helper from pinned revisions with CMake 3.20 or later. Windows needs Visual Studio C++ tools for the target architecture and the Windows SDK. Visual Studio 2026 requires CMake 4.2 or later. macOS needs the Xcode Command Line Tools. Install NSIS to build Windows Setup with `go run ./cmd/package --windows-setup`. Linux builds use the existing GoIM toolchain because Shotlet's Wayland capture and native selection overlay are incomplete. [Shotlet source](https://github.com/Ezreal-byte/shotlet)

`pwsh -File scripts/smoke-headless.ps1` tests messaging, file transfer and browser sharing across three processes. Use `scripts/build.ps1` to build the desktop app and screenshot companion. See [Actions](https://github.com/Ezreal-byte/GoIM/actions/workflows/release.yml) for platform packaging and validation.

See the [release guidelines](docs/releases/README.md) for the release notes format.

## Acknowledgements

Thanks to [t8y2 / Viva](https://github.com/vivaui/viva) for the native Go desktop framework that powers GoIM’s chat windows and desktop controls.

Thanks to [imjakey / Shotlet](https://github.com/imjakey/shotlet) for the open-source screenshot tool. GoIM integrates a Shotlet-based capture helper on Windows and macOS.

## Star History

<a href="https://www.star-history.com/#Ezreal-byte/GoIM&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date" />
  </picture>
</a>

## License

[Apache License 2.0](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
