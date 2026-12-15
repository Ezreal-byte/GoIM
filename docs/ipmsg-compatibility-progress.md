# 飞鸽／飞秋适配进度

更新于 2026-12-15。原版 IP Messenger `5.9.1` 12 项自动验收与飞秋 2013（`3.0.0.2`）WSL Wine 10.0 端到端实测均已通过。

本轮验收覆盖联系人自动发现、双向文字、飞秋扩展协议能力（扩展头、分组/签名/状态、窗口抖动、表情映射、双向内联图片含 LZW 解压、双向文件夹传输、拒收/取消通知、跨网段保活、基础群消息）和标准 IPMSG 文件传输。[内网通官方兼容说明](https://51nwt.com/help/g2.htm)

| 功能 | 进度 | 验证范围 |
| --- | --- | --- |
| 自动发现、协议选择 | 原版 IP Messenger 与飞秋通过 | 无需手输地址，真实 GoIM 后端发现原版；原版命令行也列出 GoIM。GoIM 对端仍走自身协议，内网通仍走原生协议；飞秋扩展头识别为 `ClientFeiQ`（`飞秋`）。 |
| 双向中文文字与字体清理 | 原版 IP Messenger 与飞秋通过 | 原版 `5.9.1` 与飞秋 2013 双向中文已逐字核对；自动剥离飞秋尾随 `{/font;...;}` 字体描述，保留原文前后空白与换行。 |
| GBK、GB18030、UTF-8 和飞秋扩展头 | 飞秋原版与协议回归通过 | 对飞秋对端协商 `1_lbt6_0#128#<MAC>#0#0#0#4001#9` 扩展头（不通告加密位 `ENCRYPTOPT`），同步对方 MAC、分组、主机与登录信息。 |
| 文字送达回执 | 原版回执、丢包及重启回归通过 | 收到对应设备、端口和报文号的 `RECVMSG` 才标为已发送。重发沿用原号和相同内容；其他设备、端口或报文号不能误完成。回执不是已读。 |
| 关闭客户端时的待发送消息 | 回归通过 | 回执到来前关闭，消息仍在持久发件箱；重启后用原报文号补投并等待确认。 |
| 昵称、分组、签名与状态 | 飞秋原版与回归通过 | 解析 `BR_ENTRY`/`ANSENTRY`/`BR_ABSENCE` 里的分组名与 `[忙碌]`/`[暂离]`/`[离开]` 状态后缀，支持 `GETABSENCEINFO` 签名与 `GETINFO` 版本查询。 |
| 窗口抖动 | 飞秋原版与回归通过 | 支持飞秋 `0xD1` 窗口抖动发送与 `0xD2` 回执确认，入站抖动接入 GoIM 原生提醒流程。 |
| 飞秋内置表情 | 飞秋原版与回归通过 | 内置 80+ 飞秋 3.0 表情码（`/:)`、`/:strong`、`/:bye` 等）与 Unicode Emoji 双向转换。 |
| 双向内联图片（含 LZW 大图） | 飞秋原版与回归通过 | 兼容 `/~#><id><B~` 占位符、UDP `0x2000C0` 分片与 `0xC1` 分片确认，支持飞秋 `LZW!` + CRC-32 压缩大图解压与 Windows DIB ↔ PNG 编解码。 |
| 普通文件双向收发与拒收同步 | 原版 IP Messenger 与飞秋通过 | 两个方向均保存 98,321 字节中文文件名并核对 SHA-256；双方拒收/取消通过 `RELEASEFILES (0x61)` 同步。Linux 落盘已修复非 `RENAME_NOREPLACE` 文件系统（如银河麒麟 V10 / 9p / FUSE / NTFS-3G）报 `invalid argument` 留 `.part` 的问题。 |
| 文件夹双向直传 | 飞秋原版与回归通过 | 支持 `IPMSG_FILE_DIR (0x02)` 与 TCP `IPMSG_GETDIRFILES (0x62)` 嵌套目录流式收发，在 9p `EINVAL` 挂载点落盘并逐文件核对 SHA-256。 |
| 普通文件中断恢复 | 标准非零偏移通过，原版 IP Messenger 可重传 | 标准测试对端按非零偏移继续。IP Messenger 5.9.1 拒绝 32,768 字节的偏移时，GoIM 自动用同一邀请从零重试。原版测试用 8 MiB 样本，最终 SHA-256 一致。 |
| 跨网段单播保活 | 回归通过 | 对手动指定或跨网段在线的 IPMSG/飞秋对端定期发送单播 `BR_ENTRY` 刷新在线态，避免跨网段广播不可达导致的静默断连。 |
| 飞秋基础群消息 | 协议与后端回归通过 | 解析并收发飞秋 `QUNMSGMARK#<qunID>#` 基础群文本消息（`0x268`/`0xAC`），自动映射为本地 `group:feiq-<qunID>` 会话。 |
| 离线文字补投 | GoIM→原版 IP Messenger 通过 | 关闭接收端后发送中文，GoIM 重启仍保留待发送消息。原版重开后自动发现、收到对应回执，同一会话内保留一条已发送消息。 |
| 飞秋 2013（3.0.0.2） | Windows 原版与 WSL Wine 10.0 通过 | Windows 原版与 WSL Debian 13 + Wine 10.0（独立 `veth` + `ip netns`）均通过真实飞秋 3.0.0.2 联调，涵盖扩展头发现、双向中文/表情、抖动、双向内联图（含 LZW 大图）、双向 98,321 字节文件与双向嵌套文件夹（目标目录直接位于 9p `EINVAL` 挂载点，零 `.part` 残留）。[Windows 原版验收记录](https://github.com/Ezreal-byte/GoIM/actions/runs/44756249204) |
| 其他中文飞鸽版本 | 待原版验收 | 当前原版结果覆盖 IP Messenger 5.9.1 和飞秋 2013（3.0.0.2）。 |

## 0.1.16 之后的兼容修复

- 普通文件邀请会按原报文号和文件号重发，收到匹配回执或对方实际取件后结束重发。发送端重启后，对方仍可从聊天里的原邀请接收。补发和恢复登记会核对最初选择的文件内容，源文件已变化时提示重新选择。
- GoIM 对收到后拒绝或取消的普通文件使用原邀请重试下载。原邀请已失效时，需要对方重发。
- 各联系人的消息分别按序投递。一个联系人迟迟不回执时，其他会话可以继续发送。切换离开或恢复在线时，已发现的 IPMSG 联系人也会收到状态通知。
- 仅保留历史的旧身份会话会提示切换联系人。发送未获本机接受时，聊天输入框保留原文。

丢包、进程重启和源文件修改由协议及 GoIM 后端回归覆盖。原版客户端的实测范围见上表。

## 自动验收

普通回归：

```powershell
pwsh -File scripts/test-ipmsg.ps1
```

原版沙箱复用[内网通测试文档](neiwangtong-testing.md)中的专用 WSL 发行版及 Wine／Xvfb 环境，使用独立的临时网络命名空间、Wine 档案和 GoIM 数据目录。两个参与者只有一条私有虚拟链路，没有连接宿主机或外网的路由，不操作 Windows 用户桌面。

当前参考程序来自 [IP Messenger 官网](https://ipmsg.org/)的 `5.9.1` 安装程序，安装包的 Authenticode 签名为 FastCopy Lab, LLC。使用安装程序的 `/SILENT /EXTRACT32 /NOSUBDIR /DIR=...` 在上述隔离环境中提取到 `/opt/goim-lab/ipmsg5.9.1`；目录中需要 `IPMsg.exe`、`ipcmd.exe` 及随附依赖。不要在沙箱中启用 Windows 驱动器挂载或 Windows interop。

```powershell
pwsh -File scripts/test-ipmsg.ps1 -Mode Sandbox
```

非默认程序位置可以传 `-SandboxOriginalDir`。每次使用全新档案，报告保存在忽略的 `artifacts/ipmsg/sandbox.json`。测试通过原版 `ipcmd` 收发和读取正文、切换状态以及关闭原版，随后用同一个临时档案重开。临时原版的自动保存目录用于核对 GoIM 发出的文件。GoIM 侧仍需明确接受文件。

## Windows 与 WSL 飞秋联调

可在 GitHub Actions 手动运行 `Windows FeiQ interoperability`。任务在一次性 Windows 环境中校验原版安装包和程序摘要，通过生产 GoIM 后端和飞秋窗口验证中文与文件收发。

在 WSL2 Debian 13 + Wine 10.0（32 位 prefix + `Xvfb` + `openbox` + 独立 `ip netns`）环境中，飞秋启动时弹出的加密自检对话框（`CryptDecrypt test512 error = 80090005`）可直接回车忽略，忽略后飞秋 2013（`3.0.0.2`）即可完整运行并与真实 Linux GoIM 后端完成全部协议联调。

[IPMSG 通信规范](https://github.com/shirouzu/ipmsg/blob/master/protocol.txt) · [原版命令行帮助](https://ipmsg.org/help/ipmsghlp_eng.htm)
