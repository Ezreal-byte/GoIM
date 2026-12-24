# 远程桌面集成与验证

远程桌面从私聊工具栏、语音通话按钮右侧发起。两端需要能通过 GoIM 原生 TLS 直连。被控端可在右下角浮窗拒绝或允许控制；允许后共享屏幕和键鼠控制，系统声音默认保持关闭。共享期间可通过右下角的状态卡或托盘菜单随时停止共享。控制窗口的顶栏提供快捷键、全屏和结束协助，协助结束后需要重新邀请。

## 助手构建与发布绑定

GoIM 与 RustDesk 助手（`goim-rd`）独立构建并按版本锁定：

- 助手由独立流水线生成六个平台／架构的可执行文件、清单、AGPL-3.0 许可证、`NOTICE` 与对应源码归档，当前在 [`packaging/remote-desktop/release.lock.json`](../packaging/remote-desktop/release.lock.json) 中锁定为 `0.1.1`（tag `goim-rd-v0.1.1`，协议版本 `1`）。
- 自 `v0.3.2` 起，正式版安装包已默认集成经 SHA-256 核验的 `goim-rd` 助手及完整 `licenses/rustdesk/` 合规材料；助手仅在发起或接受远程协助时按需启动，流量经由 GoIM 原生 TLS 直连传输。
- 如需在正式版之前单独验证新版助手，可使用带 `-rd-preview.N` 后缀的版本号构建预览包；预览构建与稳定更新通道隔离，不注入 `GOIM_UPDATE_PUBLIC_KEY`。

## 本机验证

1. 在同平台和架构上构建 RustDesk fork 的 `goim-rd`（Windows 文件名为 `goim-rd.exe`）。Linux 验证使用 `goim-remote,linux-pkg-config`；macOS 启用 `goim-remote,screencapturekit`，被控端需要屏幕录制权限，控制模式还需辅助功能权限。
2. 开发时可将 `GOIM_REMOTE_DESKTOP_HELPER` 设为该助手的绝对路径，再启动本地 GoIM，两端使用独立的数据目录进行测试。
3. 使用 fork 的 `res/goim-stage-helper.py` 生成助手打包目录，核对清单摘要后在同平台的 GoIM 仓库执行：

```sh
go run ./cmd/package --version 0.3.5 \
  --remote-desktop-bundle /absolute/path/to/goim-rd-bundle \
  --remote-desktop-manifest-sha256 <manifest-sha256>
```

Linux 安装包要求助手兼容 GLIBC 2.28（覆盖统信 UOS V20／银河麒麟等发行版基线）。助手在 Debian 10 构建，静态链接 VPX、AV1、YUV 和 Opus，运行期依赖系统的 PulseAudio、GStreamer 等运行库；Release CI 会自动在 `debian:10` 容器中执行 GLIBC 2.28 安装与动态库加载校验。Wayland 环境还需桌面的 ScreenCast 和 RemoteDesktop Portal。

在安装了 Xvfb、`xev` 和 `xdotool` 的测试环境中，可用真实助手跑通端到端授权、画面和键鼠回归：

```sh
env -u WAYLAND_DISPLAY XDG_SESSION_TYPE=x11 RUSTDESK_FORCED_DISPLAY_SERVER=x11 \
  GOIM_REMOTE_DESKTOP_HELPER=/absolute/path/to/goim-rd GOIM_TEST_REMOTE_DESKTOP_X11=1 \
  dbus-run-session -- xvfb-run -a -s '-screen 0 1280x720x24 -noreset' \
  go test ./internal/core -run '^TestRemoteDesktopNativeX11$' -v -count=1 -timeout=60s
```

升级助手版本验证完成时，应记录实际系统、架构和桌面版本，以及画面、键鼠、系统声音、权限撤销、进程退出、压缩包增量和 30 分钟会话的内存变化。Xvfb 验证覆盖 X11 基础链路，Linux 系统声音可用隔离的 PulseAudio 虚拟输出验证；实体桌面上的输入法、系统权限和音频设备需分别实测。
