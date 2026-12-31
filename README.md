<div align="center">
  <p>简体中文 · <a href="README.en.md">English</a></p>
  <img src="website/assets/goim.png" width="84" height="84" alt="GoIM 标志" />
  <h1>GoIM</h1>
  <p><strong>局域网里的即时通讯与文件共享</strong></p>
  <p>
    <a href="https://ytltt.cn/goim/">官网</a> ·
    <a href="https://ytltt.cn/goim/docs/robots/">群机器人 API</a> ·
    <a href="https://github.com/Ezreal-byte/GoIM/releases/latest">下载</a> ·
    <a href="#快速开始">快速开始</a> ·
    <a href="#防火墙放行端口清单">放行端口</a> ·
    <a href="#跨客户端互通与兼容">兼容进度</a>
  </p>
  <p>
    <a href="https://qm.qq.com/cgi-bin/qm/qr?k=&amp;group_code=1084364974"><img src="docs/assets/community/qq.svg" alt="QQ 群 1084364974" /></a>
    <a href="https://www.kdocs.cn/l/cdcdb0XI3TTt"><img src="docs/assets/community/wechat.svg" alt="微信群" /></a>
    <a href="https://linux.do/"><img src="docs/assets/community/linuxdo.svg" alt="LINUX DO 首页" /></a>
  </p>
  <p>
    <a href="https://atomgit.com/Ezreal-byte/GoIM" target="_blank" rel="noopener noreferrer"><img src="https://atomgit.com/Ezreal-byte/GoIM/star/new_badge.svg" alt="AtomGit G-Star" width="250" height="54" /></a>
  </p>
  <a href="website/assets/screenshots/chat-dark.png">
    <img src="website/assets/screenshots/chat-dark.png" alt="暗色外观下的 GoIM 群聊、群公告与置顶消息、表情回应、@ 提醒、引用回复与聊天文件" width="100%" />
  </a>
</div>

GoIM 是基于 Go 和 [Viva](https://github.com/vivaui/viva) 的原生桌面即时通讯与文件共享工具。同一局域网（或互通跨网段）内的设备可直接发现彼此、聊天、语音通话和传输文件，聊天记录保存在本机；浏览器无需安装客户端即可打开局域网分享目录或上传文件。

<table>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/contacts-light.png"><img src="website/assets/screenshots/contacts-light.png" alt="联系人分组、企业资料，支持一键发起语音通话、视频通话、远程桌面与会话" /></a><strong>联系人资料与快捷操作</strong></td>
    <td width="50%"><a href="website/assets/screenshots/transfers-dark.png"><img src="website/assets/screenshots/transfers-dark.png" alt="文件传输列表显示聊天、文件分享和网页接收的来源、进度与状态" /></a><strong>文件传输</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/shares-light.png"><img src="website/assets/screenshots/shares-light.png" alt="成员共享中的文件和文件夹，可多选下载，列表显示访问方式" /></a><strong>桌面端文件共享</strong></td>
    <td width="50%"><a href="website/assets/screenshots/lan-share-directory.png"><img src="website/assets/screenshots/lan-share-directory.png" alt="浏览器中的共享目录，按文件类型显示图标、大小和下载入口" /></a><strong>局域网 Web 文件分享</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/print-sharing.png"><img src="website/assets/screenshots/print-sharing.png" alt="三台共享打印机的可用状态、纸张规格、彩色与双面能力，以及最近打印记录" /></a><strong>打印机共享</strong></td>
    <td width="50%"><a href="website/assets/screenshots/localsend.png"><img src="website/assets/screenshots/localsend.png" alt="LocalSend 发送页列出局域网内的 iPhone、Android 平板和 MacBook，已选中一台设备" /></a><strong>LocalSend 互传</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/settings-network.png"><img src="website/assets/screenshots/settings-network.png" alt="网络与互通设置页：跨客户端互通协议与跨网段 IP 扫描配置" /></a><strong>跨客户端互通与跨网段 IP 扫描</strong></td>
    <td width="50%"><a href="website/assets/screenshots/update-mirror.png"><img src="website/assets/screenshots/update-mirror.png" alt="局域网内网更新源管理控制台，展示版本缓存、平台安装包与内网分发统计" /></a><strong>局域网内网更新源</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/robot-cards.png"><img src="website/assets/screenshots/robot-cards.png" alt="群机器人 Webhook 推送的 Markdown、交互通知卡片与图文链接卡片" /></a><strong>群机器人与通知卡片</strong></td>
    <td width="50%"><a href="website/assets/screenshots/robot-modal.png"><img src="website/assets/screenshots/robot-modal.png" alt="群主客户端本地群机器人管理弹窗、端口 47843、调用 ID 与 HMAC 加签配置" /></a><strong>群机器人管理与安全配置</strong></td>
  </tr>
  <tr>
    <td width="50%"><a href="website/assets/screenshots/chat-light.png"><img src="website/assets/screenshots/chat-light.png" alt="浅色外观与飞书风全左侧消息布局下的群聊、表情回应、引用回复和聊天文件" /></a><strong>浅色外观与左对齐聊天模式</strong></td>
    <td width="50%"><a href="website/assets/screenshots/contacts-dark.png"><img src="website/assets/screenshots/contacts-dark.png" alt="暗色外观下的联系人分组、2×2 宫格群头像，支持直接发起语音、视频与远程桌面" /></a><strong>暗色联系人与资料</strong></td>
  </tr>
</table>

## 功能

| 聊天与协作 | 传输、共享与运维 |
| --- | --- |
| 单聊、群聊、引用回复、群公告、消息置顶、表情回应、`[有人@我]` 提醒与正在输入提示 | 附件支持确认接收、另存、取消、重试与断点续传，聊天视频内置原生播放 |
| 文字、表情、图片与文件、2×2 宫格群头像，支持撤回重新编辑与左右／全左侧布局 | GoIM 节点间全程 mTLS 加密，并校验文件 SHA-256；支持群主客户端 Webhook 机器人（[接口文档](https://ytltt.cn/goim/docs/robots/)） |
| 本地记录、居中 `Ctrl+K` 全局检索（含聊天记录）、未读统计、会话置顶与离线补发 | 文件和文件夹可生成局域网链接与二维码，支持独立访问密码与浏览器上传 |
| 联系人分组、按部门自动分组、6 套独立主题风格、头像资料浮层与中英界面 | 跨网段 IP 扫描 / DNS-SD 发现、打印共享、LocalSend 互传与局域网内网更新源 |

单聊支持双向语音通话，包括来电接听、挂断、麦克风静音、扬声器开关、回声消除与智能降噪；可在「设置 → 音视频通话」选择默认麦克风与扬声器并调节音量。

「打印共享」可分享本机打印机，其他成员在独立打印窗口选择文件和打印参数。常用打印机可在卡片上置顶；共享人可在「我的共享 → 编辑共享」设置、更换或关闭打印密码。受保护的打印机首次验证通过后在本地保存专用授权，改密后需重新验证。双方均保留打印记录，验证通过前不会接收打印文件或提交系统打印队列。

在「设置 → 网络与互通」开启 LocalSend 后，左侧会出现「LocalSend」入口，可与同一局域网内的 LocalSend 客户端（手机、平板、电脑）互传文件、文件夹和文字，接收时支持按文件勾选与接收 PIN。

使用 `Alt+A` 或聊天输入框里的剪刀截图。Windows 和 macOS 13.3 及以上使用随包提供的 Shotlet，支持标注、滚动截图、OCR 和贴图，确认后可直接粘贴到聊天；Shotlet 在 Windows 和 macOS 15 及以上还提供录屏功能。Linux 和 macOS 13.0–13.2 使用 GoIM 内置截图工具。macOS 首次使用 Shotlet 需允许屏幕录制。

## 安装

从 [GitHub Releases](https://github.com/Ezreal-byte/GoIM/releases/latest) 选择系统和架构。

| 系统 | 架构 | 下载格式 |
| --- | --- | --- |
| Windows | x64、ARM64 | `Setup.exe`、`.zip`（便携版） |
| macOS 13 或更新版本 | Intel、Apple 芯片 | `.dmg`、`.zip` |
| Linux（X11 或 XWayland） | x64、ARM64 | `.deb`、`.tar.gz` |

Linux 安装包使用 Viva 的纯 Go 构建路径，不要求 GLIBC 2.32 或 2.34。发布校验只允许基础 libc、libpthread 和 libdl，并拒绝高于 GLIBC 2.28 的符号要求，统信 UOS V20、银河麒麟 V10、Debian 10 及更新的系统可以直接安装 `.deb`。系统仍需要提供 DEB 依赖中列出的 libc、X11、XKB、Vulkan 和 ALSA（`libasound2`）运行库。

聊天视频使用 Viva 原生播放器。Linux 按需加载系统 GStreamer 1.10 及以上版本；`.deb` 推荐安装 Base、Good 和 Libav 插件。使用便携包或关闭了推荐依赖时，Debian/Ubuntu 可执行 `sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav`。可播放的格式取决于系统提供的解码器，视频声音使用系统默认输出设备。

Linux 文件选择器优先使用桌面的 XDG Portal 或已安装的 zenity/kdialog。`.deb` 和 `.tar.gz` 均随包提供文件选择器及其运行库，系统未安装时会自动回退使用，无需联网补装。便携包请完整解压并保留 `lib/goim/file-dialog` 目录。遇到问题可在 **设置 → 安全与数据** 中复制或导出脱敏诊断报告；导出时若选择器不可用，会自动保存到默认下载目录并提示路径。

Windows 使用 Viva 安装向导 `Setup.exe`，默认只给当前用户安装；便携版 `.zip` 解压到可写目录即可直接运行。压缩包需完整解压并保留 GoIM 与截图工具的相对位置。Windows 包未使用商业证书签名，macOS 应用使用 ad-hoc 签名且未经 Apple 公证。可用发布附带的 `SHA256SUMS` 校验下载。

### 软件更新与局域网内网更新源

GoIM 默认在启动时及每 6 小时检查稳定版（检查失败后 30 分钟重试），可在「设置 → 更新与关于」关闭自动检查或手动检查。Windows 当前用户 `Setup.exe` 安装版、可写目录内的 **Windows 便携版（`.zip`）**，以及可写目录内的 macOS `GoIM.app`，均支持在应用内下载经官方 Ed25519 签名与 SHA-256 校验的更新包并在确认后原地安装重启；Linux `.deb` 可在提示更新后下载对应架构安装包交由系统包管理器升级。

**无外网局域网批量升级**：管理员可在「设置 → 更新与关于」开启「将本机作为局域网更新源」（支持指定固定监听端口，如 `18080`），在左侧新出现的「更新源」控制台里从 GitHub 按平台拉取或离线导入官方签名安装包并设为 `Latest`。其他内网成员只需在「设置 → 更新与关于 → 更新源」选择该管理员节点（或手填内网地址），即可完全脱离外网检测并错峰排队下载更新；所有安装包依然强制通过官方 Ed25519 公钥签名与 SHA-256 校验，不支持原地自更新的形态亦可直接打开更新源内置的 `/u/` 网页下载对应安装包。

### 清除本机数据

「设置 → 安全与数据 → 清除所有用户数据」会再次确认。选择「清除并退出」后，GoIM 先停止网络和后台任务、关闭数据库，再清除本机身份密钥、联系人、聊天记录、密码、设置和应用数据目录内的缓存。已下载、分享的原始文件及截图文件不会删除，不影响其他设备的数据。

## 快速开始

1. 两台设备连入同一局域网（或互通内网）并运行 GoIM。
2. 在「联系人」顶部搜索框筛选设备。自动发现受限时，点击侧栏底部的「手动连接」，输入对方 IP 或 `IP:47842`（自动识别 GoIM／内网通／飞秋协议）。
3. 发送文字、图片、视频或文件，右键消息气泡可引用回复或撤回。普通文件可在聊天或「传输」中接收，小于 500 MiB 的聊天视频默认自动接收并可直接点击播放。
4. 在「文件共享」添加文件或文件夹后，可复制局域网链接或二维码，或开启「局域网 Web 共享」供局域网浏览器免客户端浏览、下载与上传文件。
5. 需要跨机打印时，打开「打印共享」按纸张、彩色和双面能力选择打印机提交文件，并在「最近打印」查看状态。

### 跨网段发现

当办公网划分了多个可互访的子网（路由可达但组播／广播无法跨网段）时，GoIM 提供两种跨网段发现方式，可按需任选或同时启用：

#### 方式一：跨网段 IP 扫描（免 DNS，飞秋风格）

在「设置 → 网络与互通 → 跨网段 IP 扫描」展开卡片，开启开关并添加需要探测的私网段（支持起止 IP 如 `172.16.10.1 - 172.16.10.254`、CIDR 如 `172.16.10.0/24`、单个 IP 及多行文本导入导出），点击「保存」即可按批次限速单播探测目标网段内的 **GoIM、内网通与飞鸽／飞秋** 设备。支持自定义每批 IP 数与批次间隔、自动跳过本机及已在线设备，并可开启每 5 分钟定时后台静默补扫。仅允许私网 IPv4 地址（单段上限 1024 IP，总计上限 4096 IP）。

#### 方式二：通过内网 DNS-SD 跨网段发现（适合大规模 GoIM 原生部署）

指定一台常在线的 GoIM 作为发现入口，管理员只需在内网 DNS 维护以下记录（地址换成入口的实际 IP）：

```dns
_goim._tcp.office.example.  60 IN SRV 0 0 47842 entry.office.example.
entry.office.example.       60 IN A   10.10.1.20
```

在入口和各客户端的「设置 → 网络与互通 → 高级网络设置 · 跨网段 DNS-SD 发现」填写相同发现域与内网 DNS 地址（默认端口 53，默认域名 `goim.internal`）并保存。入口仅负责介绍在线地址，聊天与文件仍在设备间直连传输。

## 防火墙放行端口清单

在启用了主机防火墙（Windows Defender 防火墙、UFW、firewalld）或跨网段 ACL 策略的内网环境中，请按实际启用的功能放行下表端口（亦可在「设置 → 网络与互通」使用内置防火墙检查查看本机监听状态）：

| 功能模块 | 端口 | 协议 | 方向 | 默认状态 | 说明 |
| --- | --- | --- | --- | --- | --- |
| **GoIM 主通信** | `47842` | TCP | 入站 / 出站 | 默认启用 | mTLS 加密通道，承载聊天、文件、群聊、语音通话、远程桌面、打印共享与更新源广播（可通过 `--listen` 修改） |
| **GoIM 自动发现** | `47841` | UDP | 入站 / 出站 | 默认启用 | 同网段 IPv4 组播发现（`239.192.77.77:47841`）及跨网段 IP 单播扫描发现 |
| **群机器人 Webhook** | `47843`（可修改） | TCP | 入站 | 按需启动 | 运行在群主客户端的局域网 HTTP Webhook 服务，仅在至少启用 1 个群机器人时监听（[接口文档](https://ytltt.cn/goim/docs/robots/)） |
| **Web 文件分享 / 局域网更新源** | 随机高端口（可固定） | TCP | 入站 | 按需启动 | 局域网浏览器文件共享与内网更新源 `/u/` HTTP 分发；管理员可在更新源「服务设置」中为更新源指定固定端口（如 `18080`）以便跨网段放行 |
| **跨网段 DNS-SD 发现** | `53`（可自定义） | UDP / TCP | 出站 | 默认关闭 | 仅在配置了内网 DNS 跨网段发现时访问所填 DNS 服务器 |
| **内网通互通** | `9011`（可配置） | UDP | 入站 / 出站 | 默认启用 | 内网通广播发现与跨网段单播探测 |
| **内网通控制通道** | `9012` | UDP | 入站 / 出站 | 默认启用 | 内网通 ENet 资料握手、单聊与群聊消息控制连接 |
| **内网通文件与头像** | `9013` | TCP | 入站 / 出站 | 默认启用 | 内网通单聊／群聊文件与头像传输（发送目录或反向媒体时会另起临时 TCP 端口） |
| **飞鸽／飞秋（IPMSG）互通** | `2425`（可配置） | UDP + TCP | 入站 / 出站 | 默认启用 | UDP 用于发现、跨网段保活、消息、抖动与内联图片；TCP 同端口用于普通文件与文件夹下载 |
| **LocalSend 互通** | `53317` | UDP + TCP | 入站 / 出站 | 默认关闭 | UDP 用于组播发现（`224.0.0.167` / `ff02::114`）；TCP 用于 HTTPS/HTTP 互传文件与文字 |

> 仅使用 GoIM 原生客户端（通过 `--no-compatibility` 或在设置中关闭旧协议互通）时，只需放行 **TCP `47842`** 与 **UDP `47841`**（如开启 Web 分享或更新源，再放行对应 HTTP 端口）。

## 跨客户端互通与兼容

GoIM 会按对端自动选择协议，支持与主流局域网客户端无缝互通，可在「设置 → 网络与互通」按需开关或调整端口，也可用 `--no-compatibility` 启动仅使用 GoIM 协议的实例。

| 客户端 | 已验证的能力 | 详细进度 |
| --- | --- | --- |
| **内网通 `3.4.3055`** | 自动发现与跨网段扫描发现；单聊与群聊双向文字、内置表情、图片、普通文件、文件夹、撤回、离线补投、个人/群头像同步与可选自动同意入群；单聊普通文件已实测突破 4 GiB。 | [内网通适配进度](docs/neiwangtong-compatibility-progress.md) |
| **飞秋 2013（`3.0.0.2`）** | Windows 原版与 WSL Wine 10.0 全项端到端通过：自动发现与跨网段单播保活、扩展头协商、双向中文与 80+ 表情、窗口抖动、双向内联图片（含 LZW 大图）、普通文件与嵌套文件夹直传、拒收同步与基础群消息。 | [飞秋适配与实测](docs/ipmsg-compatibility-progress.md) |
| **飞鸽 IP Messenger `5.9.1`** | 12 项原版自动验收通过：自动发现、双向中文消息、普通文件收发、中断恢复与离线文字补投。 | [飞鸽适配进度](docs/ipmsg-compatibility-progress.md) |
| **LocalSend `v2.2`** | 与 Android / iOS / macOS / Windows / Linux 版 LocalSend 双向互传文件、文件夹与文字，支持按文件勾选和接收 PIN。 | 内置启用（设置 → 网络与互通） |

## 从源码构建

使用 CI 固定的 Go 工具链（当前为 1.27.3）。Go 会按 [`go.mod`](go.mod) 下载固定版本的 Viva。如果需要同时修改 Viva，可在本地创建包含两个仓库的 Go 工作区。

```sh
go test ./... -count=1
go vet ./...
go run ./cmd/goim
```

Linux 使用桌面的 StatusNotifier 托盘。悬停时由桌面显示未读摘要，点击图标或菜单中的「查看未读消息」可进入未读列表。

Windows 上，运行 `pwsh -File scripts/start-temp-dev.ps1` 可构建并启动使用独立配置和下载目录的开发客户端。加上 `-Loopback` 可关闭局域网发现和旧协议互通；运行 `scripts/start-dual.ps1` 可启动通过本机回环连接的两个客户端。

Windows 和 macOS 打包时，使用 CMake 3.20+ 从固定提交构建 Shotlet 的截图 SDK 助手。Windows 需要 Visual Studio 对应架构的 C++ 工具和 Windows SDK，使用 Visual Studio 2026 时需要 CMake 4.2+。macOS 需 Xcode 命令行工具。Windows Setup 另需 NSIS，可以用 `go run ./cmd/package --windows-setup` 构建。Linux 构建只需 GoIM 原有工具链，Shotlet 的 Wayland 捕获和原生选区窗口仍待实现。[Shotlet 源码](https://github.com/Ezreal-byte/shotlet)

`pwsh -File scripts/smoke-headless.ps1` 使用三个独立进程验证消息、文件传输和网页分享。`scripts/build.ps1` 可构建桌面程序和截图工具。各平台的打包与校验见 [Actions](https://github.com/Ezreal-byte/GoIM/actions/workflows/release.yml)。

版本说明按[发布规范](docs/releases/README.md)编写。

## 致谢

感谢 [t8y2 / Viva](https://github.com/vivaui/viva) 提供原生 Go 桌面框架。GoIM 的聊天窗口和桌面控件均基于 Viva 构建。

感谢 [imjakey / Shotlet](https://github.com/imjakey/shotlet) 提供开源截图工具。GoIM 在 Windows 和 macOS 上集成了基于 Shotlet 的截图助手。

## Star History

<a href="https://www.star-history.com/#Ezreal-byte/GoIM&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date&theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date" />
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=Ezreal-byte/GoIM&type=Date" />
  </picture>
</a>

## 许可证

[Apache License 2.0](LICENSE) · [第三方许可](THIRD_PARTY_NOTICES.md)
