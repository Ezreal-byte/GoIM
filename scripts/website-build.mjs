import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO_URL = "https://github.com/Ezreal-byte/GoIM";
const SITE_ORIGIN = "https://ytltt.cn/goim";
const ASSET_VER = "7";
const SCREENSHOT_VER = "0.4.1";
const ROBOT_SHOT_VER = "0.4.0";
const TAG_ONLY_VERSIONS = new Set(["0.2.22"]);
const PORTABLE_ONLY_VERSIONS = new Set(["0.1.0"]);

function esc(str = "") {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function codeBlock(label, code, copyLabel = "复制") {
  return `<div class="code-block"><div class="code-head"><span>${esc(label)}</span><button class="code-copy" type="button">${esc(copyLabel)}</button></div><pre><code>${esc(code)}</code></pre></div>`;
}

function prefixFor(route) {
  const depth = route ? route.split("/").filter(Boolean).length : 0;
  return depth === 0 ? "" : "../".repeat(depth);
}

function relHref(fromRoute, toRoute) {
  const prefix = prefixFor(fromRoute);
  if (!toRoute) return prefix || "./";
  return prefix + toRoute;
}

function semverKey(version) {
  return version.split(".").map((n) => Number.parseInt(n, 10) || 0);
}

function compareSemverDesc(a, b) {
  const pa = semverKey(a);
  const pb = semverKey(b);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const diff = (pb[i] || 0) - (pa[i] || 0);
    if (diff !== 0) return diff;
  }
  return 0;
}

function renderInlineMarkdown(text) {
  const codeSlots = [];
  let s = text.replace(/`([^`]+)`/g, (_, code) => {
    const idx = codeSlots.length;
    codeSlots.push(`<code>${esc(code)}</code>`);
    return `\u0000CODE${idx}\u0000`;
  });
  s = esc(s);
  // Markdown links [label](url)
  s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^)]+)\)/g, (_, label, url) => {
    return `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`;
  });
  // Bold **text**
  s = s.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  // Restore code spans
  s = s.replace(/\u0000CODE(\d+)\u0000/g, (_, idx) => codeSlots[Number(idx)]);
  return s;
}

function parseReleaseNotesMarkdown(version, md) {
  const lines = md.replace(/\r\n/g, "\n").split("\n");
  const sections = [];
  let current = null;
  let compareUrl = "";
  let compareLabel = "";

  const skipSections = new Set(["安装", "构建信息", "测试重点", "Installation"]);
  for (const raw of lines) {
    const line = raw.trim();
    if (!line || line.startsWith("# ")) continue;
    if (line.startsWith("## ")) {
      const heading = line.slice(3).trim();
      if (skipSections.has(heading)) {
        current = null;
        continue;
      }
      current = { heading, items: [], paragraphs: [] };
      sections.push(current);
      continue;
    }
    const cmp = line.match(/^\[([^\]]+)\]\((https:\/\/github\.com\/Ezreal-byte\/GoIM\/compare\/[^)]+)\)$/);
    if (cmp) {
      compareLabel = cmp[1];
      compareUrl = cmp[2];
      continue;
    }
    if (!current) continue;
    if (line.startsWith("- ")) {
      current.items.push(line.slice(2).trim());
    } else if (line !== "本版无。" && line !== "本版无" && !line.startsWith("|") && !line.startsWith(">")) {
      current.paragraphs.push(line);
    }
  }

  const nonEmptySections = sections.filter((s) => s.items.length > 0 || s.paragraphs.length > 0);
  return {
    version,
    tag: `v${version}`,
    id: `v${version.replace(/\./g, "-")}`,
    sections: nonEmptySections,
    compareUrl,
    compareLabel,
  };
}

async function loadStableReleases(repoRoot) {
  const dir = new URL("docs/releases/", repoRoot);
  const files = await readdir(dir);
  const versions = files
    .map((f) => f.match(/^(\d+\.\d+\.\d+)\.md$/)?.[1])
    .filter(Boolean)
    .sort(compareSemverDesc);

  const releases = [];
  for (const version of versions) {
    const md = await readFile(new URL(`${version}.md`, dir), "utf8");
    releases.push(parseReleaseNotesMarkdown(version, md));
  }
  return releases;
}

function searchEntries(lang, route) {
  const base = lang === "en" ? "en/" : "";
  const link = (sub) => relHref(route, base + sub);
  if (lang === "en") {
    return [
      { kw: "download install windows macos linux x64 arm64 deb dmg exe zip", title: "Download GoIM", href: link("download/") },
      { kw: "docs documentation quick start guide chat voice share", title: "Docs · Quick start & overview", href: link("docs/") },
      { kw: "install windows setup portable macos linux deb kylin uos glibc gstreamer", title: "Docs · Installation & requirements", href: link("docs/install/") },
      { kw: "network subnet ip scan dns srv firewall ports 47842 47841 47843 9011 2425 53317", title: "Docs · Cross-subnet & firewall ports", href: link("docs/networking/") },
      { kw: "update online self-update lan mirror offline upgrade ed25519", title: "Docs · Online updates & LAN mirror", href: link("docs/updates/") },
      { kw: "security privacy tls sha256 app lock windows hello touch id clear data", title: "Docs · Privacy & security lock", href: link("docs/security/") },
      { kw: "robot webhook bot api 47843 access_token hmac sha256 sign timestamp nonce markdown actioncard link card idempotent alert ci", title: "Docs · Group Robot Webhook API", href: link("docs/robots/") },
      { kw: "build source go viva shotlet apache license", title: "Docs · Build from source & license", href: link("docs/building/") },
      { kw: "changelog release notes history versions 0.3.6 0.3.5", title: "Changelog · All stable releases", href: link("changelog/") },
      { kw: "compatibility interoperability neiwangtong feiq ipmsg localsend kylin uos", title: "Compatibility · Clients & OS matrix", href: link("compatibility/") },
    ];
  }
  return [
    { kw: "下载 安装 Windows macOS Linux x64 ARM64 deb dmg exe zip 便携版", title: "下载 GoIM", href: link("download/") },
    { kw: "文档 快速开始 入门 聊天 语音 文件共享 打印机共享 截图 主题 动物头像", title: "文档 · 快速开始与核心功能", href: link("docs/") },
    { kw: "安装 运行条件 银河麒麟 统信 UOS Linux GLIBC GStreamer 便携包", title: "文档 · 安装与系统运行条件", href: link("docs/install/") },
    { kw: "跨网段 IP 扫描 DNS SRV 防火墙 放行端口 47842 47841 47843 9011 2425 53317", title: "文档 · 跨网段发现与防火墙端口", href: link("docs/networking/") },
    { kw: "在线更新 自动更新 局域网更新源 内网升级 离线导入 Ed25519", title: "文档 · 在线更新与局域网更新源", href: link("docs/updates/") },
    { kw: "安全 隐私 TLS 加密 SHA-256 应用锁 Windows Hello Touch ID 清除本机数据", title: "文档 · 隐私安全与应用锁", href: link("docs/security/") },
    { kw: "群机器人 机器人 Webhook 开放接口 API 47843 access_token HMAC SHA256 加签 关键词 IP白名单 actionCard markdown link 卡片 告警 幂等", title: "文档 · 群机器人 Webhook 接口", href: link("docs/robots/") },
    { kw: "源码 构建 编译 Go Viva Shotlet 开源协议 Apache", title: "文档 · 从源码构建与开源许可", href: link("docs/building/") },
    { kw: "更新日志 版本历史 发布说明 0.3.6 0.3.5", title: "更新日志 · 全部稳定版本", href: link("changelog/") },
    { kw: "兼容性 互通 内网通 3.4.3055 飞秋 飞鸽 IPMSG LocalSend 麒麟 统信", title: "兼容性 · 跨客户端互通与系统矩阵", href: link("compatibility/") },
  ];
}

function renderShell({ lang, route, altRoute, activeNav, title, description, mainHtml }) {
  const isEn = lang === "en";
  const prefix = prefixFor(route);
  const base = isEn ? "en/" : "";
  const homeHref = relHref(route, base);
  const docsHref = relHref(route, base + "docs/");
  const downloadHref = relHref(route, base + "download/");
  const changelogHref = relHref(route, base + "changelog/");
  const compatHref = relHref(route, base + "compatibility/");
  const zhHref = relHref(route, isEn ? altRoute : route);
  const enHref = relHref(route, isEn ? route : altRoute);
  const canonical = `${SITE_ORIGIN}/${route}`;
  const zhCanonical = `${SITE_ORIGIN}/${isEn ? altRoute : route}`;
  const enCanonical = `${SITE_ORIGIN}/${isEn ? route : altRoute}`;
  const icons = `${prefix}assets/icons.svg`;
  const entries = searchEntries(lang, route);

  const navLabels = isEn
    ? { docs: "Documentation", download: "Download", changelog: "Changelog", compatibility: "Compatibility" }
    : { docs: "文档", download: "下载", changelog: "更新日志", compatibility: "兼容性" };
  const navLink = (key, href) =>
    `<a href="${href}"${activeNav === key ? ' aria-current="page"' : ""}>${navLabels[key]}</a>`;

  const searchItemsHtml = entries
    .map((e) => `      <li data-keywords="${esc(e.kw)}"><a href="${e.href}">${esc(e.title)}</a></li>`)
    .join("\n");

  return `<!doctype html>
<html lang="${isEn ? "en" : "zh-CN"}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>${esc(title)}</title>
  <meta name="description" content="${esc(description)}">
  <meta name="theme-color" content="#1a1a1a">
  <meta property="og:type" content="website">
  <meta property="og:title" content="${esc(title)}">
  <meta property="og:description" content="${esc(description)}">
  <meta property="og:image" content="${SITE_ORIGIN}/assets/screenshots/chat-dark.png?v=${SCREENSHOT_VER}">
  <meta property="og:url" content="${canonical}">
  <link rel="canonical" href="${canonical}">
  <link rel="alternate" hreflang="zh-CN" href="${zhCanonical}">
  <link rel="alternate" hreflang="en" href="${enCanonical}">
  <link rel="icon" href="${prefix}assets/goim.png">
  <link rel="preload" as="font" type="font/woff2" crossorigin href="${prefix}assets/fonts/inter-latin.woff2">
  <script>try { if (localStorage.getItem("goim-theme") === "light") document.documentElement.dataset.theme = "light" } catch {} document.documentElement.classList.add("js")</script>
  <link rel="stylesheet" href="${prefix}style.css?v=${ASSET_VER}">
  <script defer src="${prefix}site.js?v=${ASSET_VER}"></script>
</head>
<body>
  <a class="skip" href="#main">${isEn ? "Skip to content" : "跳到正文"}</a>
  <header>
    <div class="nav-inner">
      <a class="brand" href="${homeHref}" aria-label="${isEn ? "GoIM Home" : "GoIM 首页"}"><img src="${prefix}assets/goim.png" width="26" height="26" alt="">GoIM</a>
      <nav class="nav-links" aria-label="${isEn ? "Navigation" : "主导航"}">
        ${navLink("docs", docsHref)}
        ${navLink("download", downloadHref)}
        ${navLink("changelog", changelogHref)}
        ${navLink("compatibility", compatHref)}
      </nav>
      <div class="tools">
        <button class="search-open js-only" type="button" aria-label="${isEn ? "Search the site" : "搜索网站"}"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#search"></use></svg><span>${isEn ? "Search" : "搜索"}</span><kbd>Ctrl K</kbd></button>
        <button class="theme js-only" type="button" aria-label="${isEn ? "Toggle theme" : "切换主题"}" aria-pressed="true"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#sun"></use></svg><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#moon"></use></svg></button>
        <details class="language"><summary aria-label="${isEn ? "Choose language" : "选择语言"}"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#languages"></use></svg></summary>
          <div class="popover"><a hreflang="zh-CN" lang="zh-CN" href="${zhHref}"${!isEn ? ' aria-current="page"' : ""}>简体中文</a><a hreflang="en" lang="en" href="${enHref}"${isEn ? ' aria-current="page"' : ""}>English</a></div>
        </details>
        <a class="github" href="${REPO_URL}" aria-label="${isEn ? "GitHub repository" : "GitHub 仓库"}"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#github"></use></svg></a>
        <details class="mobile-menu"><summary aria-label="${isEn ? "Menu" : "菜单"}"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#chevron-down"></use></svg></summary>
          <nav class="popover">
            ${navLink("docs", docsHref)}
            ${navLink("download", downloadHref)}
            ${navLink("changelog", changelogHref)}
            ${navLink("compatibility", compatHref)}
            <a href="${isEn ? zhHref : enHref}" lang="${isEn ? "zh-CN" : "en"}">${isEn ? "简体中文" : "English"}</a>
            <a href="${REPO_URL}">GitHub</a>
            <button class="theme js-only" type="button" aria-label="${isEn ? "Toggle theme" : "切换主题"}" aria-pressed="true"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#sun"></use></svg><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#moon"></use></svg></button>
          </nav>
        </details>
      </div>
    </div>
  </header>
  <main id="main">
${mainHtml}
  </main>
  <footer class="narrow"><div><span>${isEn ? "GoIM · Windows, macOS and Linux" : "GoIM · Windows、macOS 与 Linux"}</span><a rel="license" href="${REPO_URL}/blob/main/LICENSE">${isEn ? "Apache License 2.0" : "Apache 许可证 2.0"}</a></div></footer>
  <dialog id="search-dialog" aria-label="${isEn ? "Search the site" : "搜索网站"}">
    <div class="search-field"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#search"></use></svg><input type="search" aria-label="${isEn ? "Search the site" : "搜索网站"}" placeholder="${isEn ? "Search the site" : "搜索网站"}" autocomplete="off"><button type="button" aria-label="${isEn ? "Close search" : "关闭搜索"}"><svg class="icon" aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><use href="${icons}#x"></use></svg></button></div>
    <ul class="results">
${searchItemsHtml}
    </ul>
    <p class="empty" role="status" hidden>${isEn ? "No results. Try “Kylin”, “Neiwangtong”, “ports” or “download”." : "没有找到结果。可试试「麒麟」「内网通」「端口」或「下载」。"}</p>
  </dialog>
</body>
</html>
`;
}

function getDocsSpec(lang) {
  const isEn = lang === "en";
  if (isEn) {
    return [
      {
        slug: "",
        group: "Getting started",
        title: "Quick start & overview",
        description: "Start chatting, sharing files and using printers on your local network without a central server.",
        toc: [
          { id: "quick-start", label: "Quick start" },
          { id: "chat-and-calls", label: "Chat, voice & remote desktop" },
          { id: "file-sharing", label: "Browser file sharing" },
          { id: "print-sharing", label: "Printer sharing & screenshots" },
        ],
        body: (r) => `
          <h2 id="quick-start">Quick start</h2>
          <ol>
            <li>Install and open GoIM on two devices connected to the same LAN (or routed private subnets).</li>
            <li>Search for teammates in <strong>Contacts</strong>. If broadcast/multicast discovery is blocked, click <strong>Connect by IP</strong> and enter <code>IP</code> or <code>IP:47842</code>.</li>
            <li>Send text, emoji, pictures, videos or files. Right-click any message bubble to quote-reply, copy or recall.</li>
            <li>Track all incoming, active and completed transfers in <strong>Transfers</strong>, with automatic SHA-256 verification between GoIM peers.</li>
          </ol>
          <div class="callout"><p>No account or cloud server is required. All chat history, contacts and settings stay on your own computer. <a href="${relHref(r, "en/download/")}">Download GoIM</a></p></div>

          <h2 id="chat-and-calls">Chat, voice &amp; remote desktop</h2>
          <ul>
            <li><strong>Direct &amp; group chat</strong>: Text, emoji, pictures, videos, quote replies, message search, pinned/muted chats, quick conversation filters (All / Unread / Direct / Groups), draft badges, and owner-hosted <a href="${relHref(r, "en/docs/robots/")}">Group Robot Webhooks</a> for LAN CI/CD &amp; monitoring alerts.</li>
            <li><strong>Appearance &amp; avatars</strong>: 6 standalone themes (Light, Dark, Cobalt, Pine, Crimson, Warm) switchable in one click from the top-right palette button, split or left-aligned chat layouts, plus 24 built-in animal avatars.</li>
            <li><strong>Voice, video &amp; remote desktop</strong>: Direct chats support two-way voice and video calls with selectable input/output devices, plus authorized peer-to-peer remote desktop assistance.</li>
          </ul>

          <h2 id="file-sharing">Browser file sharing</h2>
          <p>Add any file or folder in <strong>File sharing</strong> to generate a LAN link and QR code, optionally protected by a password. Teammates without GoIM installed can browse and download directly from their browser; enable <strong>Device sharing page</strong> to also accept browser uploads.</p>
          <p>For mobile phones and tablets on the same Wi-Fi, enable <strong>LocalSend</strong> in <strong>Settings → Network &amp; Interoperability</strong> to exchange files, folders and text directly with LocalSend apps.</p>

          <h2 id="print-sharing">Printer sharing &amp; screenshots</h2>
          <ul>
            <li><strong>Shared printers</strong>: Share a local printer with optional password authorization. Teammates choose paper size, color and duplex options in a dedicated print window and track jobs in Recent prints.</li>
            <li><strong>Screenshots &amp; recording</strong>: Press <code>Alt+A</code> or click the scissors icon in the composer. Windows and macOS 13.3+ ship with the bundled Shotlet helper for annotations, scrolling capture, OCR, pinning and screen recording.</li>
          </ul>
        `,
      },
      {
        slug: "install",
        group: "Getting started",
        title: "Installation & requirements",
        description: "Installers, portable archives and runtime requirements for Windows, macOS, Linux, Kylin and UnionTech UOS.",
        toc: [
          { id: "packages", label: "Platforms & packages" },
          { id: "windows", label: "Windows" },
          { id: "macos", label: "macOS" },
          { id: "linux", label: "Linux, Kylin & UOS" },
        ],
        body: (r) => `
          <h2 id="packages">Platforms &amp; packages</h2>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Operating system</th><th>Architectures</th><th>Formats</th><th>Notes</th></tr></thead>
            <tbody>
              <tr><th>Windows 10 / 11</th><td>x64, ARM64</td><td><code>Setup.exe</code>, <code>.zip</code></td><td>Both per-user Setup and writable portable ZIP support signed in-app self-update.</td></tr>
              <tr><th>macOS 13+</th><td>Apple silicon, Intel</td><td><code>.dmg</code>, <code>.zip</code></td><td>Drag <code>GoIM.app</code> into a writable Applications folder to enable in-app updates.</td></tr>
              <tr><th>Linux (X11 / XWayland)</th><td>x64, ARM64</td><td><code>.deb</code>, <code>.tar.gz</code></td><td>Pure-Go GLIBC 2.28 baseline build; works on Ubuntu, Debian, Kylin and UOS V20.</td></tr>
            </tbody>
          </table></div>
          <p>Get the latest stable installers on the <a href="${relHref(r, "en/download/")}">Download page</a> and verify downloads with <code>SHA256SUMS</code>.</p>

          <h2 id="windows">Windows</h2>
          <p><code>Setup.exe</code> installs for the current user without requiring administrator privileges. If you are moving from a legacy MSI install, uninstall the old MSI first. For portable use, extract the entire <code>.zip</code> archive into a writable folder and keep <code>GoIM.exe</code> alongside its <code>shotlet/</code> and <code>remote/</code> helpers.</p>

          <h2 id="macos">macOS</h2>
          <p>Open the <code>.dmg</code> disk image and drag <code>GoIM.app</code> into <code>/Applications</code> or <code>~/Applications</code>. Releases are ad-hoc signed without Apple notarization. Grant Screen Recording permission on first use of Shotlet or Remote Desktop.</p>

          <h2 id="linux">Linux, Kylin &amp; UOS</h2>
          <p>Check your CPU architecture with <code>uname -m</code>: pick <code>amd64</code> for <code>x86_64</code> or <code>arm64</code> for <code>aarch64</code>. The <code>.deb</code> package uses <code>xz</code> compression and a GLIBC 2.28 ceiling for compatibility with UnionTech UOS V20 and Kylin V10.</p>
          <ul>
            <li><strong>Video playback</strong>: Uses system GStreamer 1.10+. If using the tarball or skipping recommended packages, run:</li>
          </ul>
          <pre><code>sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav</code></pre>
          <ul>
            <li><strong>Offline file picker</strong>: GoIM prefers XDG Desktop Portal or zenity/kdialog, and bundles an offline fallback runtime under <code>lib/goim/file-dialog</code> so no internet access is needed.</li>
          </ul>
        `,
      },
      {
        slug: "networking",
        group: "Networking & admin",
        title: "Cross-subnet & firewall ports",
        description: "Discover peers across routed private subnets via IP scan or internal DNS-SD, and configure firewall rules.",
        toc: [
          { id: "ip-scan", label: "Cross-subnet IP scan" },
          { id: "dns-sd", label: "Internal DNS-SD discovery" },
          { id: "firewall-ports", label: "Firewall port reference" },
        ],
        body: () => `
          <h2 id="ip-scan">Cross-subnet IP scan (no DNS required)</h2>
          <p>When routed private subnets block multicast/broadcast, open <strong>Settings → Network &amp; Interoperability → Cross-Subnet IP Scan</strong> and add private IPv4 ranges:</p>
          <ul>
            <li>Supports start–end ranges (e.g. <code>172.16.10.1 - 172.16.10.254</code>), CIDR blocks (<code>172.16.10.0/24</code>), single IPs, and multi-line import/export.</li>
            <li>Probes GoIM, Neiwangtong and IP Messenger / FeiQ peers in rate-limited unicast batches, skipping self and already-online peers.</li>
            <li>Supports optional silent background re-scan every 5 minutes and maintains unicast keepalives for cross-subnet FeiQ contacts.</li>
          </ul>

          <h2 id="dns-sd">Internal DNS-SD discovery</h2>
          <p>For larger GoIM deployments, designate one always-on GoIM node as the discovery entry and publish two records on your internal DNS server:</p>
          <pre><code>_goim._tcp.office.example.  60 IN SRV 0 0 47842 entry.office.example.
entry.office.example.       60 IN A   10.10.1.20</code></pre>
          <p>Enter the same discovery domain and internal DNS server address on both the entry node and clients under <strong>Settings → Network &amp; Interoperability → Advanced Network Settings</strong>. The entry only introduces peer addresses; messages and files still flow peer-to-peer over TLS.</p>

          <h2 id="firewall-ports">Firewall port reference</h2>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Feature</th><th>Port</th><th>Protocol</th><th>Direction</th><th>Default</th><th>Purpose</th></tr></thead>
            <tbody>
              <tr><th>GoIM core</th><td><code>47842</code></td><td>TCP</td><td>In / Out</td><td>Enabled</td><td>mTLS channel for chat, files, groups, calls, remote desktop, printing &amp; update mirror announcements.</td></tr>
              <tr><th>GoIM discovery</th><td><code>47841</code></td><td>UDP</td><td>In / Out</td><td>Enabled</td><td>LAN IPv4 multicast (<code>239.192.77.77:47841</code>) and cross-subnet unicast probes.</td></tr>
              <tr><th>Group Robot Webhook</th><td><code>47843</code> (configurable)</td><td>TCP</td><td>Inbound</td><td>On demand</td><td>Local HTTP Webhook server on the group owner’s client; listens only while at least one owned robot is enabled.</td></tr>
              <tr><th>Web share / Update mirror</th><td>Ephemeral (or fixed)</td><td>TCP</td><td>Inbound</td><td>On demand</td><td>Browser file sharing and LAN update mirror <code>/u/</code> HTTP server (fixed port configurable, e.g. <code>18080</code>).</td></tr>
              <tr><th>DNS-SD discovery</th><td><code>53</code></td><td>UDP / TCP</td><td>Outbound</td><td>Off</td><td>Queries the configured internal DNS server only when enabled.</td></tr>
              <tr><th>Neiwangtong</th><td><code>9011 / 9012 / 9013</code></td><td>UDP / UDP / TCP</td><td>In / Out</td><td>Enabled</td><td>9011 discovery, 9012 ENet control &amp; chat, 9013 file/avatar transfer.</td></tr>
              <tr><th>IPMSG / FeiQ</th><td><code>2425</code></td><td>UDP + TCP</td><td>In / Out</td><td>Enabled</td><td>UDP discovery, messaging, nudges &amp; inline images; TCP file and folder transfers.</td></tr>
              <tr><th>LocalSend</th><td><code>53317</code></td><td>UDP + TCP</td><td>In / Out</td><td>Off</td><td>Multicast discovery and HTTPS/HTTP file transfers with LocalSend devices.</td></tr>
            </tbody>
          </table></div>
        `,
      },
      {
        slug: "updates",
        group: "Networking & admin",
        title: "Online updates & LAN mirror",
        description: "Signed automatic updates and zero-internet LAN update mirrors for enterprise rollouts.",
        toc: [
          { id: "self-update", label: "In-app signed self-update" },
          { id: "lan-mirror", label: "LAN update mirror" },
          { id: "schedule", label: "Check schedule & safety" },
        ],
        body: () => `
          <h2 id="self-update">In-app signed self-update</h2>
          <p>Stable releases check for updates in <strong>Settings → Updates &amp; About</strong>. Every downloaded package is verified against GoIM’s embedded Ed25519 public key and SHA-256 digest before installation:</p>
          <ul>
            <li><strong>Windows Setup (<code>-Setup.exe</code>) &amp; Portable (<code>.zip</code>)</strong>: Verifies and updates in place while preserving your user data directory, then relaunches automatically.</li>
            <li><strong>macOS <code>GoIM.app</code></strong>: Supported when installed in a writable directory such as <code>/Applications</code> or <code>~/Applications</code>.</li>
            <li><strong>Linux <code>.deb</code></strong>: Upgrades via the bundled helper after system authorization, or downloads the package for manual upgrade.</li>
          </ul>

          <h2 id="lan-mirror">LAN update mirror (offline upgrade)</h2>
          <p>Since <code>v0.3.5</code>, teams operating on air-gapped or restricted networks can host signed releases internally without external internet access on every workstation:</p>
          <ol>
            <li>On an admin workstation, enable <strong>Use this computer as a LAN update mirror</strong> in <strong>Settings → Updates &amp; About</strong> (optionally set a fixed port such as <code>18080</code>).</li>
            <li>Open the new <strong>Update Mirror</strong> section in the left rail to pull official packages from GitHub (respects Windows system proxy) or import offline release files, then mark the version as <code>Latest</code>.</li>
            <li>On employee machines, switch the update source to the discovered admin node or enter the internal URL manually. Clients stagger downloads gracefully on <code>HTTP 503</code> rate limits and still enforce official Ed25519 signatures.</li>
          </ol>

          <h2 id="schedule">Check schedule &amp; safety</h2>
          <p>Automatic checks run on startup and every 6 hours (retrying after 30 minutes on error), and can be disabled at any time. Before replacing binaries, the updater waits for running GoIM instances to exit cleanly.</p>
        `,
      },
      {
        slug: "security",
        group: "Security & dev",
        title: "Privacy & security lock",
        description: "End-to-end LAN mTLS transport, SHA-256 integrity checks, app lock with Windows Hello / Touch ID and local data reset.",
        toc: [
          { id: "local-first", label: "Local storage & mTLS" },
          { id: "app-lock", label: "App lock & biometric unlock" },
          { id: "clear-data", label: "Clearing local data" },
        ],
        body: () => `
          <h2 id="local-first">Local storage &amp; mTLS</h2>
          <ul>
            <li>GoIM stores identity keys, contacts, chat history and settings strictly on your own device.</li>
            <li>Connections between native GoIM clients use mutual TLS (mTLS), and every file transfer is verified with SHA-256.</li>
            <li>Diagnostic exports in <strong>Settings → Security &amp; Data</strong> are sanitized to strip personal message contents and credentials.</li>
          </ul>

          <h2 id="app-lock">App lock &amp; biometric unlock</h2>
          <p>Set a GoIM lock password in <strong>Settings → Security &amp; Data → App Lock</strong>, then optionally enable system authentication:</p>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Platform</th><th>System authentication</th></tr></thead>
            <tbody>
              <tr><th>Windows 11</th><td>Windows Hello (PIN, fingerprint or face recognition configured in Windows).</td></tr>
              <tr><th>Windows 10</th><td>Falls back to your GoIM lock password.</td></tr>
              <tr><th>macOS</th><td>Touch ID, or your macOS login password when Touch ID is unavailable.</td></tr>
              <tr><th>Linux</th><td>Uses your GoIM lock password.</td></tr>
            </tbody>
          </table></div>
          <p>GoIM only receives a pass/fail result from the OS and never reads or stores system passwords or biometric data.</p>

          <h2 id="clear-data">Clearing local data</h2>
          <p><strong>Settings → Security &amp; Data → Clear all user data</strong> stops network services, closes the local database and removes your identity key, contacts, chat history, passwords and caches. Downloaded or shared original files are never deleted.</p>
        `,
      },
      {
        slug: "robots",
        group: "Security & dev",
        title: "Group Robot Webhook API",
        description: "Push automated CI/CD, monitoring and ops notifications into native GoIM groups through the group owner’s local HTTP Webhook endpoint.",
        toc: [
          { id: "overview", label: "Overview & quotas" },
          { id: "quick-start", label: "Quick start" },
          { id: "protocol", label: "Endpoints & response" },
          { id: "security", label: "Security & HMAC signing" },
          { id: "messages", label: "Message formats & @mentions" },
          { id: "errors", label: "Error codes & FAQ" },
        ],
        body: (r) => {
          const p = prefixFor(r);
          return `
          <h2 id="overview">Overview &amp; quotas</h2>
          <p>GoIM has no central server. When a <strong>group owner</strong> adds a custom robot in a native GoIM group, GoIM automatically starts a lightweight local HTTP Webhook server directly inside the owner’s desktop client (default port <code>47843</code>, configurable). Internal monitoring tools, CI/CD pipelines and scripts can send HTTP <code>POST</code> requests directly to the owner’s LAN IP to deliver rich notifications into the group.</p>
          <div class="callout"><p><strong>Client-hosted architecture:</strong> Messages are delivered from the group owner’s identity over P2P mTLS with a dedicated <code>Sent by robot</code> source banner and badge. The owner’s GoIM client must be online when external systems push; offline group members automatically receive messages via durable outbox redelivery when they reconnect. Older GoIM peers automatically receive a readable plain-text fallback.</p></div>

          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Capability</th><th>Specification</th></tr></thead>
            <tbody>
              <tr><th>Supported groups</th><td>Native GoIM groups only (managed by the group owner; members see a read-only directory without tokens or secrets).</td></tr>
              <tr><th>Robots per group</th><td>Up to <strong>20</strong> robots per group.</td></tr>
              <tr><th>Rate limits</th><td>Default <strong>20 messages / min</strong> per robot (configurable <code>1–120</code>); pre-auth source IP cap <strong>240 req / min</strong>.</td></tr>
              <tr><th>Payload size</th><td>Maximum HTTP request body size <strong>256 KiB</strong> (<code>Content-Type: application/json</code>).</td></tr>
              <tr><th>Message types</th><td><code>text</code>, <code>markdown</code>, <code>actionCard</code> (alias <code>card</code>), and <code>link</code>; all support unified <code>at</code> mentions.</td></tr>
              <tr><th>Idempotency</th><td>Optional <code>clientMsgId</code> (alias <code>msgKey</code>, max 64 chars); retains the latest <strong>256</strong> keys per robot across restarts.</td></tr>
              <tr><th>Webhook listener</th><td>Listens on <code>0.0.0.0:47843</code> (configurable) on demand only while at least one owned robot is enabled.</td></tr>
            </tbody>
          </table></div>

          <h2 id="quick-start">Quick start</h2>
          <ol>
            <li>Open a native GoIM group as the <strong>group owner</strong>, open the right-side <strong>Group Info</strong> drawer, and click <strong>Group Robots → Add Robot</strong>.</li>
            <li>Set the robot name, description, icon/color, rate limit, and security rules (<strong>HMAC-SHA256 signing</strong> is strongly recommended).</li>
            <li>Copy the generated <strong>Access Token</strong> (<code>goimbot_...</code>), <strong>LAN / Localhost Webhook URL</strong>, and optional <strong>Signing Secret</strong> (<code>SEC...</code>).</li>
            <li>Verify reachability with <code>GET /api/v1/robot/health</code> and send your first message:</li>
          </ol>

          <figure class="doc-figure">
            <div class="doc-figure-bar">
              <span>Group Robot Manager (Owner View)</span>
              <span class="doc-figure-meta">Port 47843 · LAN / Localhost Webhook · Token &amp; Secret management</span>
            </div>
            <img src="${p}assets/screenshots/robot-modal.png?v=${ROBOT_SHOT_VER}" alt="GoIM Group Robot management modal showing local port 47843, access token, webhook URLs and security badges" loading="lazy">
            <figcaption>Manage up to 20 robots per group, adjust the local Webhook listening port, toggle robots on/off, or rotate tokens and signing secrets at any time.</figcaption>
          </figure>

          ${codeBlock("Quick test (cURL · without signing)", `curl -X POST "http://192.168.1.20:47843/api/v1/robot/send?access_token=goimbot_YOUR_TOKEN" \\
  -H "Content-Type: application/json; charset=utf-8" \\
  -d '{
    "msgtype": "text",
    "text": {
      "content": "Hello GoIM! Test alert from LAN group robot."
    }
  }'`, "Copy")}

          <h2 id="protocol">Endpoints &amp; response envelope</h2>
          <p>Both <strong>Query</strong> (recommended) and <strong>Path</strong> token styles are supported, plus a lightweight health endpoint. <code>Content-Type</code> must begin with <code>application/json</code>.</p>
          ${codeBlock("HTTP Endpoints", `# Health check (GET / HEAD)
GET  http://<owner-lan-ip>:47843/api/v1/robot/health

# Send message — Query form (recommended; append timestamp & sign when signing is enabled)
POST http://<owner-lan-ip>:47843/api/v1/robot/send?access_token={access_token}&timestamp={timestamp}&sign={urlEncodedSign}

# Send message — Path form (equivalent)
POST http://<owner-lan-ip>:47843/api/v1/robot/send/{access_token}?timestamp={timestamp}&sign={urlEncodedSign}`, "Copy")}

          <h3>Top-level request fields</h3>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Field</th><th>Type</th><th>Required</th><th>Description</th></tr></thead>
            <tbody>
              <tr><th><code>msgtype</code></th><td><code>string</code></td><td>Yes</td><td>Case-insensitive (alias <code>msgType</code>): <code>text</code> / <code>markdown</code> / <code>actionCard</code> (or <code>card</code>) / <code>link</code>.</td></tr>
              <tr><th><code>clientMsgId</code></th><td><code>string</code></td><td>No</td><td>Idempotency key (alias <code>msgKey</code>, max 64 chars) to deduplicate network retries.</td></tr>
              <tr><th><code>at</code></th><td><code>object</code></td><td>No</td><td>Mention configuration shared across all 4 message types.</td></tr>
            </tbody>
          </table></div>

          <h3>Unified JSON response</h3>
          ${codeBlock("Success Response (HTTP 200)", `{
  "code": 0,
  "message": "ok",
  "data": {
    "msgId": "7f3a9c1b2e4d...",
    "convId": "group:9a18e4f0...",
    "msgType": "MARKDOWN",
    "robotId": "rob_2bac7b98...",
    "robotName": "Release Helper",
    "createdAt": "2026-12-28T16:45:12.345123+08:00"
  },
  "requestId": "req_8c1a2e4f9b01",
  "timestamp": "1798447512345"
}`, "Copy")}
          <p>When a duplicate <code>clientMsgId</code> matches a previously sent message for the same robot, GoIM skips redelivery and returns the original <code>msgId</code> with <code>"idempotent": true</code>.</p>

          <h2 id="security">Security &amp; HMAC-SHA256 signing</h2>
          <h3>Built-in LAN boundary protections</h3>
          <ul>
            <li><strong>LAN / loopback source enforcement</strong>: Only accepts loopback, private (RFC 1918 / ULA), link-local or host-subnet source IPs; public internet callers are rejected with <code>403 / 40301</code>.</li>
            <li><strong>Anti-CSRF &amp; anti-DNS-rebinding</strong>: Requests with a non-empty browser <code>Origin</code> header or an untrusted <code>Host</code> header (must match <code>localhost:&lt;port&gt;</code> or a LAN IP:<code>&lt;port&gt;</code>) are rejected with <code>403 / 40301</code>. Call Webhooks from backend services, CI runners or scripts rather than directly from browser JavaScript.</li>
          </ul>

          <h3>Combinable per-robot security policies</h3>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Policy</th><th>Verification rule</th><th>Best for</th></tr></thead>
            <tbody>
              <tr><th><strong>HMAC-SHA256 Signing</strong></th><td>Validates 13-digit ms <code>timestamp</code> (<strong>&plusmn;5 min</strong> window) and <code>sign</code>; optionally binds nonce &amp; body hash (v2).</td><td><strong>Recommended</strong> for CI/CD, ops scripts and internal services.</td></tr>
              <tr><th><strong>Custom Keywords</strong></th><td>Up to <strong>10</strong> keywords (max 32 chars each); title, body, card fields or button labels must include at least one.</td><td>Third-party tools that only support static Webhook URLs.</td></tr>
              <tr><th><strong>IP / CIDR Whitelist</strong></th><td>Up to <strong>20</strong> IPv4, IPv6 or CIDR entries (e.g. <code>192.168.1.0/24</code>, <code>10.0.2.15</code>).</td><td>Dedicated monitoring hosts or fixed build servers.</td></tr>
            </tbody>
          </table></div>

          <h3>HMAC-SHA256 algorithms (v1 &amp; v2)</h3>
          <ol>
            <li><strong>v1 (standard compatible)</strong>: Compute <code>stringToSign = timestamp + "\\n" + secret</code>, sign with <code>HMAC-SHA256(secret, stringToSign)</code>, Base64-encode, then UTF-8 URL-encode as query parameter <code>sign</code>.</li>
            <li><strong>v2 (anti-replay + body-hash binding)</strong>: Send a unique <code>nonce</code> (8–128 chars via <code>X-GoIM-Nonce</code>, <code>X-Synergy-Nonce</code> or query <code>nonce</code>; single-use 6-minute TTL) and optional <code>X-GoIM-Body-SHA256</code> (lowercase hex SHA-256 of the raw JSON body). Compute <code>stringToSign = timestamp + "\\n" + nonce + "\\n" + lower(bodySha256Hex) + "\\n" + secret</code>. Whenever a <code>Body-SHA256</code> header is sent, v2 verification is strictly required.</li>
          </ol>

          <details class="doc-details" open>
            <summary>Node.js (18+) · Signed Markdown push</summary>
            ${codeBlock("Node.js (ESM)", `import crypto from 'node:crypto';

const BASE_URL = 'http://192.168.1.20:47843';
const ACCESS_TOKEN = 'goimbot_YOUR_TOKEN';
const SECRET = 'SEC_YOUR_SECRET';

const timestamp = Date.now().toString();
const sign = crypto
  .createHmac('sha256', SECRET)
  .update(\`\${timestamp}\\n\${SECRET}\`, 'utf8')
  .digest('base64');

const qs = new URLSearchParams({ access_token: ACCESS_TOKEN, timestamp, sign });
const res = await fetch(\`\${BASE_URL}/api/v1/robot/send?\${qs}\`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json; charset=utf-8' },
  body: JSON.stringify({
    msgtype: 'markdown',
    clientMsgId: \`deploy-\${timestamp}\`,
    markdown: {
      title: 'Production CPU Alert',
      text: '### Production CPU Alert\\n> Severity: **P1**\\n- Service: \`goim-gateway\`\\n- CPU: **93.4%** for 5m\\n[Open Grafana](https://grafana.internal/d/prod)'
    },
    at: { isAtAll: false, atUsernames: ['Alice'] }
  })
});
console.log(await res.json());`, "Copy")}
          </details>

          <details class="doc-details">
            <summary>Python 3 · Signed text alert (standard library)</summary>
            ${codeBlock("Python 3", `import base64, hashlib, hmac, json, time, urllib.parse, urllib.request

BASE_URL = "http://192.168.1.20:47843"
ACCESS_TOKEN = "goimbot_YOUR_TOKEN"
SECRET = "SEC_YOUR_SECRET"

ts = str(int(time.time() * 1000))
digest = hmac.new(SECRET.encode(), f"{ts}\\n{SECRET}".encode(), hashlib.sha256).digest()
sign = urllib.parse.quote_plus(base64.b64encode(digest))

url = f"{BASE_URL}/api/v1/robot/send?access_token={ACCESS_TOKEN}&timestamp={ts}&sign={sign}"
payload = {
    "msgtype": "text",
    "text": {"content": "[Alert] Payment DB connection pool reached 92%."},
    "at": {"isAtAll": True},
}
req = urllib.request.Request(
    url,
    data=json.dumps(payload).encode("utf-8"),
    headers={"Content-Type": "application/json; charset=utf-8"},
)
with urllib.request.urlopen(req, timeout=10) as resp:
    print(resp.read().decode("utf-8"))`, "Copy")}
          </details>

          <details class="doc-details">
            <summary>Go · Signed request with v2 anti-replay headers</summary>
            ${codeBlock("Go", `package main

import (
\t"bytes"
\t"crypto/hmac"
\t"crypto/rand"
\t"crypto/sha256"
\t"encoding/base64"
\t"encoding/hex"
\t"fmt"
\t"io"
\t"net/http"
\t"net/url"
\t"time"
)

func main() {
\tbaseURL := "http://192.168.1.20:47843"
\ttoken := "goimbot_YOUR_TOKEN"
\tsecret := "SEC_YOUR_SECRET"
\tbody := []byte(\`{"msgtype":"text","text":{"content":"[Monitor] All LAN nodes healthy"}}\`)

\tts := fmt.Sprintf("%d", time.Now().UnixMilli())
\tvar nb [8]byte
\t_, _ = rand.Read(nb[:])
\tnonce := hex.EncodeToString(nb[:])
\tbodyHash := sha256.Sum256(body)
\tbodySHA := hex.EncodeToString(bodyHash[:])

\tmac := hmac.New(sha256.New, []byte(secret))
\tmac.Write([]byte(ts + "\\n" + nonce + "\\n" + bodySHA + "\\n" + secret))
\tsign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))

\tendpoint := fmt.Sprintf("%s/api/v1/robot/send?access_token=%s&timestamp=%s&sign=%s", baseURL, token, ts, sign)
\treq, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
\treq.Header.Set("Content-Type", "application/json; charset=utf-8")
\treq.Header.Set("X-GoIM-Nonce", nonce)
\treq.Header.Set("X-GoIM-Body-SHA256", bodySHA)

\tresp, err := http.DefaultClient.Do(req)
\tif err != nil {
\t\tpanic(err)
\t}
\tdefer resp.Body.Close()
\tout, _ := io.ReadAll(resp.Body)
\tfmt.Println(resp.StatusCode, string(out))
}`, "Copy")}
          </details>

          <details class="doc-details">
            <summary>PowerShell · Windows signed push</summary>
            ${codeBlock("PowerShell", `$BaseUrl = "http://127.0.0.1:47843"
$Token   = "goimbot_YOUR_TOKEN"
$Secret  = "SEC_YOUR_SECRET"
$Ts      = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds().ToString()

$Hmac = New-Object System.Security.Cryptography.HMACSHA256
$Hmac.Key = [Text.Encoding]::UTF8.GetBytes($Secret)
$SignRaw  = [Convert]::ToBase64String($Hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$Ts\`n$Secret")))
$Sign     = [Uri]::EscapeDataString($SignRaw)

$Body = @{
  msgtype = "text"
  text    = @{ content = "[Ops] Nightly backup completed successfully." }
} | ConvertTo-Json -Depth 4 -Compress

Invoke-RestMethod -Method Post \`
  -Uri "$BaseUrl/api/v1/robot/send?access_token=$Token&timestamp=$Ts&sign=$Sign" \`
  -ContentType "application/json; charset=utf-8" \`
  -Body ([Text.Encoding]::UTF8.GetBytes($Body))`, "Copy")}
          </details>

          <details class="doc-details">
            <summary>Shell / Bash (openssl + curl)</summary>
            ${codeBlock("Bash", `BASE_URL="http://192.168.1.20:47843"
TOKEN="goimbot_YOUR_TOKEN"
SECRET="SEC_YOUR_SECRET"
TS=$(($(date +%s%N)/1000000))

SIGN=$(printf "%s\\n%s" "$TS" "$SECRET" \\
  | openssl dgst -sha256 -hmac "$SECRET" -binary \\
  | openssl base64 -A \\
  | jq -sRr @uri)

curl -X POST "\${BASE_URL}/api/v1/robot/send?access_token=\${TOKEN}&timestamp=\${TS}&sign=\${SIGN}" \\
  -H "Content-Type: application/json; charset=utf-8" \\
  -d '{"msgtype":"text","text":{"content":"[Alert] Signed webhook test"}}'`, "Copy")}
          </details>

          <h2 id="messages">Message formats &amp; @mentions</h2>
          <p>GoIM natively renders four robot message formats, all carrying a top source banner and supporting unified <code>at</code> mention badges.</p>

          <figure class="doc-figure">
            <div class="doc-figure-bar">
              <span>Rich Robot Cards · Client Rendering Preview</span>
              <span class="doc-figure-meta">actionCard (status accent, 2-column KV grid, buttons) &amp; link card</span>
            </div>
            <img src="${p}assets/screenshots/robot-cards.png?v=${ROBOT_SHOT_VER}" alt="GoIM group robot actionCard and link message cards rendered in dark theme" loading="lazy">
            <figcaption>Top: <code>actionCard</code> release summary with green status bar, 2-column KV fields and primary/danger buttons. Bottom: <code>link</code> card with thumbnail and <code>@All</code> mention badge.</figcaption>
          </figure>

          <h3>1. Plain text (<code>text</code>)</h3>
          <p>Requires <code>text.content</code> (or top-level shorthand <code>content</code>), up to 4,000 characters.</p>
          ${codeBlock("text example", `{
  "msgtype": "text",
  "clientMsgId": "alert-20261228-001",
  "text": {
    "content": "[On-call] Database backup starts at 22:00. Please stand by."
  },
  "at": {
    "isAtAll": false,
    "atUsernames": ["Alice"]
  }
}`, "Copy")}

          <h3>2. Rich Markdown (<code>markdown</code>)</h3>
          <p>Requires <code>markdown.title</code> (max 128 chars) and <code>markdown.text</code> (max 8,000 chars). Supported safe subset: headings (<code>#</code>–<code>######</code>), <code>**bold**</code>, <code>*italic*</code>, <code>~~strike~~</code>, blockquotes (<code>&gt;</code>), ordered/unordered lists, inline &amp; fenced code blocks, dividers (<code>---</code>), and <code>http://</code> / <code>https://</code> links and images.</p>
          ${codeBlock("markdown example", `{
  "msgtype": "markdown",
  "markdown": {
    "title": "Production CPU Alert",
    "text": "### Production Alert\\n> Level: **P1 Critical**\\n\\n- Cluster: \`prod-cn-east\`\\n- Service: \`goim-gateway\`\\n- Metric: CPU **93.4%** for 5 min\\n\\n[Open Monitoring Dashboard](https://grafana.internal/d/prod)"
  },
  "at": { "isAtAll": true }
}`, "Copy")}

          <h3>3. Interactive card (<code>actionCard</code> / <code>card</code>)</h3>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Field</th><th>Type</th><th>Required</th><th>Description</th></tr></thead>
            <tbody>
              <tr><th><code>title</code></th><td><code>string</code></td><td>Yes</td><td>Card title &amp; conversation preview (max 128 chars).</td></tr>
              <tr><th><code>text</code></th><td><code>string</code></td><td>Yes</td><td>Card body supporting Markdown (max 8,000 chars).</td></tr>
              <tr><th><code>headerTheme</code></th><td><code>string</code></td><td>No</td><td>Top accent bar: <code>default</code> / <code>info</code> / <code>success</code> / <code>warning</code> / <code>danger</code>.</td></tr>
              <tr><th><code>fields</code></th><td><code>array</code></td><td>No</td><td>Up to 12 structured KV items: <code>{"label": "...", "value": "..."}</code> (40 / 120 chars).</td></tr>
              <tr><th><code>singleTitle</code> / <code>singleURL</code></th><td><code>string</code></td><td>No</td><td>Single full-action button pair (must specify both; takes precedence over <code>btns</code>).</td></tr>
              <tr><th><code>btns</code></th><td><code>array</code></td><td>No</td><td>Up to 6 buttons: <code>{"title", "actionURL", "style": "default|primary|danger"}</code> (<code>http/https</code> only).</td></tr>
              <tr><th><code>btnOrientation</code></th><td><code>string</code></td><td>No</td><td><code>"1"</code> horizontal (default) or <code>"0"</code> vertical stack.</td></tr>
            </tbody>
          </table></div>
          ${codeBlock("actionCard example", `{
  "msgtype": "actionCard",
  "actionCard": {
    "title": "Release v0.4.0 Deployed",
    "text": "Smoke suite passed. Core API P99 latency is **21ms**.",
    "headerTheme": "success",
    "btnOrientation": "1",
    "fields": [
      { "label": "Environment", "value": "Production (cn-east)" },
      { "label": "Triggered by", "value": "Chen Mo" },
      { "label": "Branch", "value": "main @ 9f2a1c0" },
      { "label": "Duration", "value": "38s" }
    ],
    "btns": [
      { "title": "Build Logs", "actionURL": "https://ci.internal/pipelines/1024", "style": "primary" },
      { "title": "Rollback", "actionURL": "https://ci.internal/rollback/1024", "style": "danger" }
    ]
  },
  "at": { "atUsernames": ["Alice"] }
}`, "Copy")}

          <h3>4. Link card (<code>link</code>)</h3>
          <p>Requires <code>link.title</code> (≤ 128 chars), <code>link.text</code> (≤ 1,000 chars), and <code>link.messageUrl</code> (<code>http://</code> or <code>https://</code>); optional <code>link.picUrl</code> renders a right-side thumbnail.</p>
          ${codeBlock("link example", `{
  "msgtype": "link",
  "link": {
    "title": "2026 Q4 Capacity Benchmark Report",
    "text": "Review LAN multi-node group messaging and file transfer benchmark metrics.",
    "messageUrl": "https://docs.internal/reports/q4-capacity",
    "picUrl": "https://docs.internal/assets/report-thumb.png"
  },
  "at": { "isAtAll": true }
}`, "Copy")}

          <h3>5. Unified <code>at</code> mention object</h3>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Field</th><th>Type</th><th>Matching rule</th></tr></thead>
            <tbody>
              <tr><th><code>isAtAll</code></th><td><code>boolean</code></td><td>Mention everyone in the group (renders <code>@所有人</code> badge and triggers mention alerts).</td></tr>
              <tr><th><code>atUserIds</code> / <code>atPeerIds</code></th><td><code>string[]</code></td><td>Matches group members by GoIM peer ID.</td></tr>
              <tr><th><code>atUsernames</code> / <code>atNames</code></th><td><code>string[]</code></td><td>Case-insensitive match against member display name or group nickname.</td></tr>
              <tr><th><code>atMobiles</code></th><td><code>string[]</code></td><td>Matches member profile <code>Mobile</code> or <code>Phone</code> field.</td></tr>
            </tbody>
          </table></div>

          <h2 id="errors">Error codes &amp; FAQ</h2>
          <div class="table-wrap"><table class="data-table">
            <thead><tr><th>Business <code>code</code></th><th>HTTP Status</th><th>Meaning &amp; troubleshooting</th></tr></thead>
            <tbody>
              <tr><th><code>0</code></th><td><code>200</code></td><td>Success (includes <code>data.idempotent: true</code> on deduplicated retries).</td></tr>
              <tr><th><code>40001</code></th><td><code>200</code> / <code>405</code></td><td>Invalid JSON, missing/unsupported <code>msgtype</code>, wrong HTTP method, missing <code>application/json</code> header, body &gt; 256 KiB, field limit exceeded, invalid URL scheme, or malformed timestamp/nonce.</td></tr>
              <tr><th><code>40100</code></th><td><code>401</code></td><td>Missing <code>timestamp</code>/<code>sign</code>, clock skew &gt; &plusmn;5 minutes, HMAC mismatch, <code>Body-SHA256</code> mismatch, or replayed nonce.</td></tr>
              <tr><th><code>40301</code></th><td><code>403</code></td><td>Non-LAN caller, browser <code>Origin</code> header present, invalid <code>Host</code> header, robot disabled, group dissolved/not owner, keyword missed, or IP not whitelisted.</td></tr>
              <tr><th><code>40401</code></th><td><code>404</code></td><td>Unknown route or invalid <code>access_token</code>.</td></tr>
              <tr><th><code>42901</code></th><td><code>429</code></td><td>Exceeded per-robot rate limit (<code>1–120/min</code>), pre-auth IP limit (<code>240/min</code>), or replay-cache capacity.</td></tr>
              <tr><th><code>50000</code></th><td><code>500</code></td><td>Local storage or P2P dispatch error on the owner’s client.</td></tr>
            </tbody>
          </table></div>

          <h3>FAQ</h3>
          <ul>
            <li><strong>Why does browser <code>fetch()</code> fail with HTTP 403?</strong> GoIM explicitly rejects requests carrying an <code>Origin</code> header to prevent websites visited in a browser from triggering CSRF against your local Webhook port. Send requests from backend services, CI jobs, <code>curl</code>, Python, Go, Node.js or PowerShell.</li>
            <li><strong>What if the group owner or a member is offline?</strong> Because the Webhook listens on the group owner’s machine, the owner’s GoIM must be running to accept HTTP calls. For long-running production alerts, keep GoIM running on a dedicated ops/admin machine. Offline group members receive queued messages automatically once they reconnect.</li>
            <li><strong>Does rotating a token or secret affect historical messages?</strong> No. Sent messages store an immutable snapshot of the robot name and icon; rotating credentials immediately revokes old keys without altering history.</li>
            <li><strong>Why did signature verification fail?</strong> Verify: (1) single <code>\\n</code> between fields, (2) URL-encode Base64 output (<code>+</code>, <code>/</code>, <code>=</code>), (3) system clock within &plusmn;5 minutes of the owner’s PC, and (4) if sending <code>X-GoIM-Body-SHA256</code>, use the v2 signing string.</li>
          </ul>
          `;
        },
      },
      {
        slug: "building",
        group: "Security & dev",
        title: "Build from source & license",
        description: "Build GoIM locally with Go and Viva, run headless tests, and view license terms.",
        toc: [
          { id: "toolchain", label: "Quick build & test" },
          { id: "packaging", label: "Helpers & packaging" },
          { id: "license", label: "Credits & license" },
        ],
        body: () => `
          <h2 id="toolchain">Quick build &amp; test</h2>
          <p>GoIM builds with the pinned Go toolchain in CI (currently Go 1.27.3) and automatically fetches its pinned <a href="https://github.com/vivaui/viva" target="_blank" rel="noopener noreferrer">Viva</a> native desktop framework from <code>go.mod</code>:</p>
          <pre><code>go test ./... -count=1
go vet ./...
go run ./cmd/goim</code></pre>
          <p>On Windows, run <code>pwsh -File scripts/start-temp-dev.ps1 -Loopback</code> to launch an isolated development client, or <code>pwsh -File scripts/smoke-headless.ps1</code> to run the three-process headless smoke suite.</p>

          <h2 id="packaging">Helpers &amp; packaging</h2>
          <ul>
            <li>Windows and macOS builds compile the bundled <a href="https://github.com/Ezreal-byte/shotlet" target="_blank" rel="noopener noreferrer">Shotlet</a> screenshot helper using CMake 3.20+ (Visual Studio C++ tools on Windows, Xcode CLT on macOS).</li>
            <li>Windows Setup installers are packaged with NSIS via <code>go run ./cmd/package --windows-setup</code>.</li>
            <li>Linux releases use Viva’s pure-Go path (<code>CGO_ENABLED=0</code>) to keep the GLIBC 2.28 compatibility ceiling.</li>
          </ul>

          <h2 id="license">Credits &amp; license</h2>
          <p>GoIM is open-source software licensed under the <a href="${REPO_URL}/blob/main/LICENSE" target="_blank" rel="noopener noreferrer">Apache License 2.0</a>. Built with <a href="https://github.com/vivaui/viva" target="_blank" rel="noopener noreferrer">Viva</a> and <a href="https://github.com/imjakey/shotlet" target="_blank" rel="noopener noreferrer">Shotlet</a>.</p>
        `,
      },
    ];
  }

  return [
    {
      slug: "",
      group: "快速入门",
      title: "快速开始与核心功能",
      description: "两台电脑接入同一局域网即可开始聊天、语音、传文件、网页分享和共享打印机，无需中心服务器。",
      toc: [
        { id: "quick-start", label: "三步快速开始" },
        { id: "chat-and-calls", label: "聊天、主题与音视频" },
        { id: "file-sharing", label: "浏览器文件共享与 LocalSend" },
        { id: "print-sharing", label: "打印机共享与截图标注" },
      ],
      body: (r) => `
        <h2 id="quick-start">三步快速开始</h2>
        <ol>
          <li>在两台处于同一局域网（或互通内网）的电脑上安装并打开 GoIM。</li>
          <li>在「联系人」顶部搜索框筛选设备；自动发现受限时点击「手动连接」，输入对方 IP 或 <code>IP:47842</code>（自动识别 GoIM／内网通／飞秋协议）。</li>
          <li>发送文字、图片、视频或文件，右键气泡即可引用回复、复制或撤回；所有普通文件均在对方确认后传输并通过 SHA-256 校验。</li>
        </ol>
        <div class="callout"><p>无需注册账号，也无需外网或中心服务器，聊天记录全部保存在各自电脑本机。<a href="${relHref(r, "download/")}">前往下载 GoIM</a></p></div>

        <h2 id="chat-and-calls">聊天、主题与音视频</h2>
        <ul>
          <li><strong>单聊与群聊</strong>：支持文字、表情、图片、视频（小于 500 MiB 默认自动接收并可独立播放）、引用回复、会话搜索、消息撤回、未读与置顶管理；侧栏支持「全部／未读／单聊／群聊」快捷筛选及 <code>[草稿]</code> 提示；原生群聊还支持由群主客户端承载的 <a href="${relHref(r, "docs/robots/")}">群机器人 Webhook 通知接口</a>。</li>
          <li><strong>6 套独立主题与 24 款内置头像</strong>：顶栏右上角调色板一键切换浅色、深色、企业蓝、青松绿、中国红、暖玉纸 6 套独立主题，支持左右分布或飞书风全左侧会话布局；个人资料内置 24 款小动物头像，点选保存后同步给所有联系人。</li>
          <li><strong>语音、视频通话与远程桌面</strong>：单聊支持双向语音／视频通话（可在设置中单独选择麦克风与扬声器），并支持经双方授权的局域网远程桌面协助。</li>
        </ul>

        <h2 id="file-sharing">浏览器文件共享与 LocalSend</h2>
        <p>在「文件共享」中添加文件或文件夹即可生成局域网链接与二维码，支持按项目设置访问密码。未安装客户端的同事用浏览器即可直接浏览和下载；开启「设备分享主页」后，访问者还可以在网页中点击上传或拖入文件发送给你。</p>
        <p>在「设置 → 网络与互通」开启 <strong>LocalSend</strong> 后，可直接与同一局域网内安装 LocalSend 的手机、平板和电脑双向互传文件、文件夹与文本。</p>

        <h2 id="print-sharing">打印机共享与截图标注</h2>
        <ul>
          <li><strong>打印机共享</strong>：可分享本机打印机并按需设置打印密码，其他成员在独立打印窗口选择纸张、彩色与双面参数后提交，双方保留打印记录。</li>
          <li><strong>截图标注与录屏</strong>：按 <code>Alt+A</code> 或点击输入框剪刀按钮截图。Windows 与 macOS 13.3+ 随包集成 Shotlet，支持标注、滚动截图、OCR、贴图与录屏；Linux 与较早 macOS 使用内置截图工具。</li>
        </ul>
      `,
    },
    {
      slug: "install",
      group: "快速入门",
      title: "安装与系统运行条件",
      description: "Windows、macOS、Linux 以及银河麒麟／统信 UOS 的安装包选择、依赖说明与更新条件。",
      toc: [
        { id: "packages", label: "平台与安装包格式" },
        { id: "windows", label: "Windows 安装说明" },
        { id: "macos", label: "macOS 安装说明" },
        { id: "linux", label: "Linux、银河麒麟与统信 UOS" },
      ],
      body: (r) => `
        <h2 id="packages">平台与安装包格式</h2>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>操作系统</th><th>处理器架构</th><th>安装包格式</th><th>说明</th></tr></thead>
          <tbody>
            <tr><th>Windows 10 / 11</th><td>x64、ARM64</td><td><code>Setup.exe</code>、<code>.zip</code></td><td>当前用户安装版与可写目录便携版均支持应用内签名自更新。</td></tr>
            <tr><th>macOS 13+</th><td>Apple 芯片、Intel</td><td><code>.dmg</code>、<code>.zip</code></td><td>拖入可写的「应用程序」目录后支持应用内签名自更新。</td></tr>
            <tr><th>Linux（X11 / XWayland）</th><td>x64、ARM64</td><td><code>.deb</code>、<code>.tar.gz</code></td><td>纯 Go 构建并兼容 GLIBC 2.28，覆盖 Debian／Ubuntu／银河麒麟／统信 UOS V20。</td></tr>
          </tbody>
        </table></div>
        <p>前往 <a href="${relHref(r, "download/")}">下载页面</a> 获取对应版本，并使用发布附带的 <code>SHA256SUMS</code> 校验文件完整性。</p>

        <h2 id="windows">Windows 安装说明</h2>
        <p><code>Setup.exe</code> 默认仅给当前用户安装，无需管理员权限；若此前安装过旧版独立 MSI，请先卸载旧程序。便携版 <code>.zip</code> 请完整解压到可写目录并保留 <code>GoIM.exe</code> 与 <code>shotlet/</code>、<code>remote/</code> 助手的相对位置。手动覆盖安装前请先从系统托盘完全退出 GoIM。</p>

        <h2 id="macos">macOS 安装说明</h2>
        <p>打开 <code>.dmg</code> 后请先将 <code>GoIM.app</code> 拖到可写的「应用程序」目录（如 <code>/Applications</code> 或 <code>~/Applications</code>）。应用采用 ad-hoc 签名且未经 Apple 公证；首次使用 Shotlet 截图或远程协助时请在系统设置中授予「屏幕录制」与「辅助功能」权限。</p>

        <h2 id="linux">Linux、银河麒麟与统信 UOS</h2>
        <p>先在终端运行 <code>uname -m</code> 确认架构：<code>x86_64</code> 选 <code>amd64</code>，<code>aarch64</code> 选 <code>arm64</code>。<code>.deb</code> 安装包采用 <code>xz</code> 压缩并严格限制在 GLIBC 2.28 基线内，确保可在统信 UOS V20 与银河麒麟桌面直接安装运行。</p>
        <ul>
          <li><strong>聊天视频播放</strong>：按需加载系统 GStreamer 1.10+。使用便携包或关闭推荐依赖时，Debian／Ubuntu 可执行：</li>
        </ul>
        <pre><code>sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav</code></pre>
        <ul>
          <li><strong>离线文件选择器</strong>：优先调用系统 XDG Portal 或 zenity／kdialog；未安装时自动回退使用随包附带的 <code>lib/goim/file-dialog</code> 离线运行库，无需联网补装。</li>
        </ul>
      `,
    },
    {
      slug: "networking",
      group: "网络与部署",
      title: "跨网段发现与防火墙端口",
      description: "跨网段 IP 扫描、内网 DNS-SD 发现配置，以及企业主机防火墙和 ACL 放行端口清单。",
      toc: [
        { id: "ip-scan", label: "跨网段 IP 扫描（免 DNS）" },
        { id: "dns-sd", label: "内网 DNS-SD 跨网段发现" },
        { id: "firewall-ports", label: "防火墙放行端口清单" },
      ],
      body: () => `
        <h2 id="ip-scan">跨网段 IP 扫描（免 DNS，飞秋风格）</h2>
        <p>当企业内网划分了多个可互访的子网，但路由器隔离了广播和组播时，打开 <strong>设置 → 网络与互通 → 跨网段 IP 扫描</strong> 即可免 DNS 发现跨网段同事：</p>
        <ul>
          <li>支持添加起止 IP（如 <code>172.16.10.1 - 172.16.10.254</code>）、CIDR（如 <code>172.16.10.0/24</code>）、单个 IP 以及多行文本批量导入导出。</li>
          <li>按批次限速单播探测目标网段内的 <strong>GoIM、内网通与飞鸽／飞秋</strong> 设备，自动跳过本机与已在线设备。</li>
          <li>可开启每 5 分钟后台静默补扫，并自动维持跨网段飞秋联系人的周期单播保活。仅允许私网 IPv4 地址（单段上限 1024 IP，总计上限 4096 IP）。</li>
        </ul>

        <h2 id="dns-sd">内网 DNS-SD 跨网段发现</h2>
        <p>面向大规模 GoIM 原生部署，可指定一台常在线的 GoIM 作为发现入口，管理员在内网 DNS 区域文件中添加以下两条记录（替换为入口实际 IP）：</p>
        <pre><code>_goim._tcp.office.example.  60 IN SRV 0 0 47842 entry.office.example.
entry.office.example.       60 IN A   10.10.1.20</code></pre>
        <p>在入口与各客户端的 <strong>设置 → 网络与互通 → 高级网络设置 · 跨网段 DNS-SD 发现</strong> 中填写相同发现域和内网 DNS 地址并保存。入口仅介绍在线地址，聊天与文件仍在设备间通过 TLS 直连传输。</p>

        <h2 id="firewall-ports">防火墙放行端口清单</h2>
        <p>在启用了 Windows Defender 防火墙、UFW、firewalld 或跨网段 ACL 的环境中，请按需放行下表端口（也可在「设置 → 网络与互通」点击内置防火墙检查查看监听状态）：</p>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>功能模块</th><th>端口</th><th>协议</th><th>方向</th><th>默认状态</th><th>说明</th></tr></thead>
          <tbody>
            <tr><th>GoIM 主通信</th><td><code>47842</code></td><td>TCP</td><td>入站 / 出站</td><td>默认启用</td><td>mTLS 加密通道，承载聊天、文件、群聊、语音、远程桌面、打印与更新源广播。</td></tr>
            <tr><th>GoIM 自动发现</th><td><code>47841</code></td><td>UDP</td><td>入站 / 出站</td><td>默认启用</td><td>同网段组播发现（<code>239.192.77.77:47841</code>）及跨网段单播扫描。</td></tr>
            <tr><th>群机器人 Webhook</th><td><code>47843</code>（可修改）</td><td>TCP</td><td>入站</td><td>按需启动</td><td>运行在群主客户端的局域网 HTTP Webhook 服务，仅在至少启用 1 个群机器人时监听。</td></tr>
            <tr><th>Web 分享 / 更新源</th><td>随机（可固定）</td><td>TCP</td><td>入站</td><td>按需启动</td><td>浏览器文件分享与局域网更新源 <code>/u/</code> 分发，更新源支持固定端口（如 <code>18080</code>）。</td></tr>
            <tr><th>跨网段 DNS-SD</th><td><code>53</code></td><td>UDP / TCP</td><td>出站</td><td>默认关闭</td><td>仅在启用 DNS-SD 跨网段发现时查询所填内网 DNS。</td></tr>
            <tr><th>内网通互通</th><td><code>9011 / 9012 / 9013</code></td><td>UDP / UDP / TCP</td><td>入站 / 出站</td><td>默认启用</td><td>9011 发现，9012 ENet 控制与聊天，9013 文件与头像传输。</td></tr>
            <tr><th>飞鸽／飞秋（IPMSG）</th><td><code>2425</code></td><td>UDP + TCP</td><td>入站 / 出站</td><td>默认启用</td><td>UDP 发现、消息、抖动与内联图；TCP 普通文件与文件夹传输。</td></tr>
            <tr><th>LocalSend 互通</th><td><code>53317</code></td><td>UDP + TCP</td><td>入站 / 出站</td><td>默认关闭</td><td>与局域网内手机、平板、电脑上的 LocalSend 互传文件。</td></tr>
          </tbody>
        </table></div>
        <div class="callout"><p>如通过 <code>--no-compatibility</code> 或在设置中关闭旧协议互通，仅使用 GoIM 原生客户端时只需放行 <strong>TCP 47842</strong> 与 <strong>UDP 47841</strong>。</p></div>
      `,
    },
    {
      slug: "updates",
      group: "网络与部署",
      title: "在线更新与局域网更新源",
      description: "签名自动升级支持范围，以及无外网环境下的企业局域网更新源部署指南。",
      toc: [
        { id: "self-update", label: "应用内签名自更新" },
        { id: "lan-mirror", label: "局域网内网更新源" },
        { id: "schedule", label: "检查周期与退出保护" },
      ],
      body: () => `
        <h2 id="self-update">应用内签名自更新</h2>
        <p>正式版可在「设置 → 更新与关于」检查更新。所有更新包均强制通过官方内置 Ed25519 公钥签名与 SHA-256 双重校验：</p>
        <ul>
          <li><strong>Windows Setup 安装版与便携版（<code>.zip</code>）</strong>：均支持在应用内下载、校验并原地替换重启，自动保留用户数据目录 <code>data/</code>。</li>
          <li><strong>macOS 应用</strong>：拖入可写「应用程序」目录后，在线自动下载对应架构 ZIP 校验升级并重启。</li>
          <li><strong>Linux DEB 版</strong>：安装带更新助手的 <code>.deb</code> 后可在系统授权后升级，也可直接下载新包通过系统包管理器更新。</li>
        </ul>

        <h2 id="lan-mirror">局域网内网更新源（无外网批量升级）</h2>
        <p>自 <code>v0.3.5</code> 起，无外网办公网可由一台节点统一向内网分发官方签名更新包：</p>
        <ol>
          <li><strong>管理员端</strong>：在「设置 → 更新与关于」开启「将本机作为局域网更新源」（支持固定监听端口如 <code>18080</code>），在左侧「更新源」控制台从 GitHub 按平台拉取（自动遵循系统代理并显示实时速率）或离线导入官方包，设为 <code>Latest</code>。</li>
          <li><strong>成员客户端</strong>：在「设置 → 更新与关于 → 更新源」切换到该管理员节点或手动填写内网地址，即可脱离外网检测升级。</li>
          <li><strong>限流与安全</strong>：并发达上限时服务端返回 <code>HTTP 503</code> 引导客户端错峰重试；所有内网包仍强制校验官方 Ed25519 签名，防篡改；不支持原地升级的形态可直接打开内置 <code>/u/</code> 页面下载安装包。</li>
        </ol>

        <h2 id="schedule">检查周期与退出保护</h2>
        <p>默认启动时及每 6 小时后台检查一次稳定版（失败后 30 分钟重试），可随时关闭自动检查。应用内安装更新前会等待主进程安全退出，避免文件占用冲突。</p>
      `,
    },
    {
      slug: "security",
      group: "安全与开发",
      title: "隐私安全与应用锁",
      description: "本地优先存储、mTLS 加密传输、Windows Hello / Touch ID 系统验证锁屏与清除本机数据。",
      toc: [
        { id: "local-first", label: "本地存储与 mTLS 加密" },
        { id: "app-lock", label: "应用锁与系统生物验证" },
        { id: "clear-data", label: "清除本机数据" },
      ],
      body: () => `
        <h2 id="local-first">本地存储与 mTLS 加密</h2>
        <ul>
          <li>身份密钥、联系人、聊天记录与设置全部保存在各自电脑的独立用户数据目录中，不上传云端。</li>
          <li>GoIM 原生设备之间采用 mTLS 双向加密通信，传输文件自动校验 SHA-256。</li>
          <li>排障时可在「设置 → 安全与数据」复制或导出<strong>脱敏诊断报告</strong>，不包含私人聊天正文与凭据。</li>
        </ul>

        <h2 id="app-lock">应用锁与系统生物验证</h2>
        <p>在「设置 → 安全与数据 → 应用锁定」设置 GoIM 锁定密码后，可开启「使用系统验证解锁」：</p>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>系统</th><th>可用的系统验证方式</th></tr></thead>
          <tbody>
            <tr><th>Windows 11</th><td>Windows Hello（已配置的 PIN、指纹或人脸）。</td></tr>
            <tr><th>Windows 10</th><td>桌面 Hello 需 Windows 11，自动使用 GoIM 锁定密码。</td></tr>
            <tr><th>macOS</th><td>Touch ID；无 Touch ID 时使用当前 macOS 登录密码。</td></tr>
            <tr><th>Linux</th><td>使用 GoIM 锁定密码。</td></tr>
          </tbody>
        </table></div>
        <p>GoIM 仅接收系统验证通过或失败的结果，不读取、保存或传输系统密码与生物特征。</p>

        <h2 id="clear-data">清除本机数据</h2>
        <p>在「设置 → 安全与数据 → 清除所有用户数据」确认后，GoIM 会停止网络与后台任务并清除本机身份密钥、联系人、聊天记录、密码、设置与缓存。已下载、分享的原始文件及截图文件不会删除，也不影响其他设备的数据。</p>
      `,
    },
    {
      slug: "robots",
      group: "安全与开发",
      title: "群机器人 Webhook 接口",
      description: "通过群主 GoIM 客户端本地 HTTP Webhook 开放接口向原生群聊推送监控告警、CI/CD 构建与运维卡片通知。",
      toc: [
        { id: "overview", label: "原理与能力配额" },
        { id: "quick-start", label: "5 分钟快速接入" },
        { id: "protocol", label: "接口地址与响应封包" },
        { id: "security", label: "安全机制与加签示例" },
        { id: "messages", label: "4 种消息格式与 @ 提及" },
        { id: "errors", label: "错误码与常见问题" },
      ],
      body: (r) => {
        const p = prefixFor(r);
        return `
        <h2 id="overview">原理与能力配额</h2>
        <p>与依赖中心服务器的传统 IM 不同，GoIM 保持无中心化设计：<strong>群主</strong>在任意 GoIM 原生群聊中添加「群机器人」后，GoIM 会在群主客户端本地按需启动轻量 HTTP Webhook 服务（默认端口 <code>47843</code>，可在管理弹窗中修改）。企业内网监控（Prometheus / Alertmanager / Zabbix）、CI/CD（Jenkins / GitLab / GitHub Actions）与各类脚本无需登录态，直接向群主局域网地址发起 HTTP <code>POST</code> 请求即可实时推送富文本与卡片消息。</p>
        <div class="callout"><p><strong>客户端托管说明：</strong>机器人消息以群主身份经 P2P mTLS 加密分发至群成员，并在消息顶部醒目标注<code>此消息由机器人「名称」发出</code>。外部系统推送时需保证群主 GoIM 客户端在线；离线群成员会在重新上线后通过持久化发件箱自动补收；暂未升级的旧版 GoIM 客户端会自动收到可读的纯文本降级消息。</p></div>

        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>能力项</th><th>规格说明</th></tr></thead>
          <tbody>
            <tr><th>适用群聊</th><td>仅支持 <strong>GoIM 原生群聊</strong>（由群主创建与管理；普通成员可在群资料抽屉只读查看机器人列表，不会同步调用 ID 或加签密钥）。</td></tr>
            <tr><th>单群机器人上限</th><td>每个群最多 <strong>20</strong> 个机器人。</td></tr>
            <tr><th>频率限制</th><td>单机器人默认 <strong>20 条 / 分钟</strong>（可在 <code>1 ~ 120</code> 间调整）；鉴权前按来源 IP 上限 <strong>240 次 / 分钟</strong>，超限返回 <code>42901</code>。</td></tr>
            <tr><th>请求体上限</th><td>单次 HTTP 请求体最大 <strong>256 KiB</strong>，<code>Content-Type</code> 须为 <code>application/json</code>。</td></tr>
            <tr><th>支持消息类型</th><td><code>text</code>（纯文本）、<code>markdown</code>（富文本）、<code>actionCard</code>（交互卡片，兼容 <code>card</code>）、<code>link</code>（图文外链），均支持统一 <code>at</code> 提及。</td></tr>
            <tr><th>幂等去重</th><td>支持顶层传入 <code>clientMsgId</code>（别名 <code>msgKey</code>，最长 64 字符），单机器人持久化保留最近 <strong>256</strong> 条去重记录，网络重试不重复刷屏。</td></tr>
            <tr><th>本地监听策略</th><td>仅当群主至少启用 1 个群机器人时才监听 <code>0.0.0.0:47843</code>（可修改端口），全部停用或删除后自动关闭监听。</td></tr>
          </tbody>
        </table></div>

        <h2 id="quick-start">5 分钟快速接入</h2>
        <ol>
          <li>以<strong>群主</strong>身份打开目标 GoIM 群聊，展开右侧「群聊信息」抽屉，点击 <strong>群机器人 → 添加机器人</strong>。</li>
          <li>填写机器人名称、用途说明、图标与配色、每分钟限流阈值，并配置安全策略（<strong>强烈建议开启「加签 (HMAC-SHA256)」</strong>）。</li>
          <li>创建完成后，在机器人卡片中一键复制 <strong>调用 ID（<code>goimbot_...</code>）</strong>、<strong>局域网地址 / 本机地址</strong> 以及 <strong>加签密钥（<code>SEC...</code>）</strong>。</li>
          <li>可先用 <code>GET /api/v1/robot/health</code> 探测端口连通性，随后发送首条消息：</li>
        </ol>

        <figure class="doc-figure">
          <div class="doc-figure-bar">
            <span>客户端群设置 · 群机器人管理与凭证弹窗</span>
            <span class="doc-figure-meta">本地端口 47843 · 局域网/本机 Webhook · 一键复制与重置密钥</span>
          </div>
          <img src="${p}assets/screenshots/robot-modal.png?v=${ROBOT_SHOT_VER}" alt="GoIM 群机器人管理弹窗，展示端口 47843、调用 ID、局域网与本机 Webhook 地址及安全策略" loading="lazy">
          <figcaption>群主可在群设置中管理最多 20 个机器人，随时修改本地监听端口、启停单个机器人、调整限流阈值或重置调用 ID 与加签密钥。</figcaption>
        </figure>

        ${codeBlock("快速测试（cURL · 未开启加签模式）", `curl -X POST "http://192.168.1.20:47843/api/v1/robot/send?access_token=goimbot_替换为你的调用ID" \\
  -H "Content-Type: application/json; charset=utf-8" \\
  -d '{
    "msgtype": "text",
    "text": {
      "content": "Hello GoIM！这是一条来自局域网群机器人的测试通知。"
    }
  }'`)}

        <h2 id="protocol">接口地址与响应封包</h2>
        <p>支持 <strong>Query 参数（推荐）</strong> 与 <strong>Path 路径</strong> 两种等价调用方式，并提供无鉴权健康检查接口；发送接口的 <code>Content-Type</code> 必须以 <code>application/json</code> 开头。</p>
        ${codeBlock("HTTP Endpoint", `# 健康检查（支持 GET / HEAD）
GET  http://<群主局域网IP>:47843/api/v1/robot/health

# 1. Query 形式（推荐，开启加签时追加 timestamp 与 sign）
POST http://<群主局域网IP>:47843/api/v1/robot/send?access_token={access_token}&timestamp={timestamp}&sign={urlEncodedSign}

# 2. Path 形式（等价）
POST http://<群主局域网IP>:47843/api/v1/robot/send/{access_token}?timestamp={timestamp}&sign={urlEncodedSign}`)}

        <h3>通用请求顶层字段</h3>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>字段</th><th>类型</th><th>必填</th><th>说明</th></tr></thead>
          <tbody>
            <tr><th><code>msgtype</code></th><td><code>string</code></td><td>是</td><td>消息类型（大小写不敏感，兼容 <code>msgType</code>）：<code>text</code> / <code>markdown</code> / <code>actionCard</code>（或 <code>card</code>）/ <code>link</code>。</td></tr>
            <tr><th><code>clientMsgId</code></th><td><code>string</code></td><td>否</td><td>幂等键（别名 <code>msgKey</code>，最长 64 字符），用于避免网络重试导致群内重复推送。</td></tr>
            <tr><th><code>at</code></th><td><code>object</code></td><td>否</td><td>统一 <code>@</code> 提及配置，适用于全部 4 种消息类型。</td></tr>
          </tbody>
        </table></div>

        <h3>统一 JSON 响应示例</h3>
        ${codeBlock("JSON Response (HTTP 200)", `{
  "code": 0,
  "message": "ok",
  "data": {
    "msgId": "7f3a9c1b2e4d...",
    "convId": "group:9a18e4f0...",
    "msgType": "MARKDOWN",
    "robotId": "rob_2bac7b98...",
    "robotName": "发布通知助手",
    "createdAt": "2026-12-28T16:45:12.345123+08:00"
  },
  "requestId": "req_8c1a2e4f9b01",
  "timestamp": "1798447512345"
}`)}
        <p>若命中同机器人已入库的幂等键 <code>clientMsgId</code>，接口直接返回首次发送的 <code>msgId</code> 并附带 <code>"idempotent": true</code>，不会重复广播。</p>

        <h2 id="security">安全机制与加签示例</h2>
        <h3>内置局域网边界防护</h3>
        <ul>
          <li><strong>仅允许本机与局域网来源</strong>：仅接受回环、私网（RFC 1918 / ULA）、链路本地或宿主网卡所在子网的来源 IP，拒绝公网访问（返回 <code>403 / 40301</code>）。</li>
          <li><strong>防浏览器 CSRF 与 DNS 重绑定</strong>：任何携带非空 <code>Origin</code> 请求头的请求、或 <code>Host</code> 头非 <code>localhost:&lt;port&gt;</code> / 本机及私网 IP:<code>&lt;port&gt;</code> 的请求均会被直接拒绝（<code>403 / 40301</code>）。请从服务端、CI/CD 或命令行脚本调用，不要直接从网页浏览器 <code>fetch</code> 调用。</li>
        </ul>

        <h3>可自由组合的三重安全策略</h3>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>安全策略</th><th>校验规则</th><th>适用场景</th></tr></thead>
          <tbody>
            <tr><th><strong>加签（HMAC-SHA256）</strong></th><td>校验 13 位毫秒 <code>timestamp</code>（误差 <strong>&plusmn;5 分钟</strong>）与 <code>sign</code>，支持可选 v2 防重放与请求体摘要绑定。</td><td><strong>强烈推荐</strong>，适合自研服务、CI/CD 与监控告警脚本。</td></tr>
            <tr><th><strong>自定义关键词</strong></th><td>最多 <strong>10</strong> 个关键词（单个最长 32 字符），标题、正文、卡片字段或按钮中至少命中 1 个才允许发送。</td><td>适合仅支持填写静态 URL、无法编写加签代码的第三方系统。</td></tr>
            <tr><th><strong>IP / CIDR 白名单</strong></th><td>最多 <strong>20</strong> 条规则，支持单个 IPv4 / IPv6 与 CIDR 网段（如 <code>192.168.1.0/24</code>、<code>10.0.2.15</code>）。</td><td>适合固定内网监控机、跳板机或构建服务器。</td></tr>
          </tbody>
        </table></div>

        <h3>HMAC-SHA256 加签算法（v1 与 v2）</h3>
        <ol>
          <li><strong>v1 标准模式（兼容 Synergy IM / 钉钉风格）</strong>：取当前 13 位毫秒时间戳 <code>timestamp</code>，拼接 <code>stringToSign = timestamp + "\\n" + secret</code>，用 <code>secret</code> 计算 <code>HMAC-SHA256</code> 后先做标准 Base64 编码，再做 UTF-8 URL 编码作为查询参数 <code>sign</code>。</li>
          <li><strong>v2 增强模式（防重放 + 请求体完整性校验）</strong>：传入唯一随机串 <code>nonce</code>（8~128 字符，支持 <code>X-GoIM-Nonce</code> / <code>X-Synergy-Nonce</code> 请求头或 <code>nonce</code> 查询参数，6 分钟内单次有效），并可选传入 <code>X-GoIM-Body-SHA256</code>（或 <code>X-Synergy-Body-SHA256</code>，原始请求体的小写十六进制 SHA-256）；待签名串为 <code>timestamp + "\\n" + nonce + "\\n" + lower(bodySha256Hex) + "\\n" + secret</code>。当携带 <code>Body-SHA256</code> 请求头时强制按 v2 校验。</li>
        </ol>

        <details class="doc-details" open>
          <summary>Node.js (18+) · 加签发送 Markdown 通知</summary>
          ${codeBlock("Node.js (ESM)", `import crypto from 'node:crypto';

const BASE_URL = 'http://192.168.1.20:47843';
const ACCESS_TOKEN = 'goimbot_替换为你的调用ID';
const SECRET = 'SEC替换为你的加签密钥';

const timestamp = Date.now().toString();
const sign = crypto
  .createHmac('sha256', SECRET)
  .update(\`\${timestamp}\\n\${SECRET}\`, 'utf8')
  .digest('base64');

const qs = new URLSearchParams({ access_token: ACCESS_TOKEN, timestamp, sign });
const res = await fetch(\`\${BASE_URL}/api/v1/robot/send?\${qs}\`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json; charset=utf-8' },
  body: JSON.stringify({
    msgtype: 'markdown',
    clientMsgId: \`deploy-\${timestamp}\`,
    markdown: {
      title: '生产环境 CPU 告警汇总',
      text: '### 生产告警详情\\n> 告警级别：**P1 严重**\\n- 服务：\`goim-gateway\`\\n- 指标：CPU 持续 5 分钟 **93.4%**\\n- 处理人：请核查，[打开监控面板](https://grafana.internal/d/prod)'
    },
    at: { isAtAll: false, atUsernames: ['林晓'] }
  })
});
console.log(await res.json());`)}
        </details>

        <details class="doc-details">
          <summary>Python 3 · 零依赖加签发送告警</summary>
          ${codeBlock("Python 3", `import base64, hashlib, hmac, json, time, urllib.parse, urllib.request

BASE_URL = "http://192.168.1.20:47843"
ACCESS_TOKEN = "goimbot_替换为你的调用ID"
SECRET = "SEC替换为你的加签密钥"

ts = str(int(time.time() * 1000))
digest = hmac.new(SECRET.encode("utf-8"), f"{ts}\\n{SECRET}".encode("utf-8"), hashlib.sha256).digest()
sign = urllib.parse.quote_plus(base64.b64encode(digest))

url = f"{BASE_URL}/api/v1/robot/send?access_token={ACCESS_TOKEN}&timestamp={ts}&sign={sign}"
payload = {
    "msgtype": "text",
    "text": {"content": "【告警】支付网关连接池使用率达到 92%，请值班同学尽快排查！"},
    "at": {"isAtAll": True},
}
req = urllib.request.Request(
    url,
    data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
    headers={"Content-Type": "application/json; charset=utf-8"},
)
with urllib.request.urlopen(req, timeout=10) as resp:
    print(resp.read().decode("utf-8"))`)}
        </details>

        <details class="doc-details">
          <summary>Go · v2 防重放 + Body-SHA256 严格加签示例</summary>
          ${codeBlock("Go", `package main

import (
\t"bytes"
\t"crypto/hmac"
\t"crypto/rand"
\t"crypto/sha256"
\t"encoding/base64"
\t"encoding/hex"
\t"fmt"
\t"io"
\t"net/http"
\t"net/url"
\t"time"
)

func main() {
\tbaseURL := "http://192.168.1.20:47843"
\ttoken := "goimbot_替换为你的调用ID"
\tsecret := "SEC替换为你的加签密钥"
\tbody := []byte(\`{"msgtype":"text","text":{"content":"【监控】局域网核心节点健康检查全部通过"}}\`)

\tts := fmt.Sprintf("%d", time.Now().UnixMilli())
\tvar nb [8]byte
\t_, _ = rand.Read(nb[:])
\tnonce := hex.EncodeToString(nb[:])
\tsum := sha256.Sum256(body)
\tbodySHA := hex.EncodeToString(sum[:])

\tmac := hmac.New(sha256.New, []byte(secret))
\tmac.Write([]byte(ts + "\\n" + nonce + "\\n" + bodySHA + "\\n" + secret))
\tsign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))

\tendpoint := fmt.Sprintf("%s/api/v1/robot/send?access_token=%s&timestamp=%s&sign=%s", baseURL, token, ts, sign)
\treq, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
\treq.Header.Set("Content-Type", "application/json; charset=utf-8")
\treq.Header.Set("X-GoIM-Nonce", nonce)
\treq.Header.Set("X-GoIM-Body-SHA256", bodySHA)

\tresp, err := http.DefaultClient.Do(req)
\tif err != nil {
\t\tpanic(err)
\t}
\tdefer resp.Body.Close()
\tout, _ := io.ReadAll(resp.Body)
\tfmt.Println(resp.StatusCode, string(out))
}`)}
        </details>

        <details class="doc-details">
          <summary>PowerShell · Windows 原生加签推送</summary>
          ${codeBlock("PowerShell", `$BaseUrl = "http://127.0.0.1:47843"
$Token   = "goimbot_替换为你的调用ID"
$Secret  = "SEC替换为你的加签密钥"
$Ts      = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds().ToString()

$Hmac = New-Object System.Security.Cryptography.HMACSHA256
$Hmac.Key = [Text.Encoding]::UTF8.GetBytes($Secret)
$SignRaw  = [Convert]::ToBase64String($Hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$Ts\`n$Secret")))
$Sign     = [Uri]::EscapeDataString($SignRaw)

$Body = @{
  msgtype = "text"
  text    = @{ content = "【运维】夜间数据库例行备份已完成。" }
} | ConvertTo-Json -Depth 4 -Compress

Invoke-RestMethod -Method Post \`
  -Uri "$BaseUrl/api/v1/robot/send?access_token=$Token&timestamp=$Ts&sign=$Sign" \`
  -ContentType "application/json; charset=utf-8" \`
  -Body ([Text.Encoding]::UTF8.GetBytes($Body))`)}
        </details>

        <details class="doc-details">
          <summary>Shell / Bash（openssl + curl）</summary>
          ${codeBlock("Bash", `BASE_URL="http://192.168.1.20:47843"
TOKEN="goimbot_替换为你的调用ID"
SECRET="SEC替换为你的加签密钥"
TS=$(($(date +%s%N)/1000000))

SIGN=$(printf "%s\\n%s" "$TS" "$SECRET" \\
  | openssl dgst -sha256 -hmac "$SECRET" -binary \\
  | openssl base64 -A \\
  | jq -sRr @uri)

curl -X POST "\${BASE_URL}/api/v1/robot/send?access_token=\${TOKEN}&timestamp=\${TS}&sign=\${SIGN}" \\
  -H "Content-Type: application/json; charset=utf-8" \\
  -d '{"msgtype":"text","text":{"content":"【告警】测试加签通知"}}'`)}
        </details>

        <h2 id="messages">4 种消息格式与 @ 提及</h2>
        <p>GoIM 客户端原生渲染 4 种机器人消息形态，顶部均展示统一机器人来源横幅，并支持结构化 <code>@</code> 提及标签与强提醒。</p>

        <figure class="doc-figure">
          <div class="doc-figure-bar">
            <span>GoIM 群机器人卡片 · 桌面客户端实际渲染效果</span>
            <span class="doc-figure-meta">actionCard（状态色条 · 双列 KV 字段 · 动作按钮）与 link 图文外链卡片</span>
          </div>
          <img src="${p}assets/screenshots/robot-cards.png?v=${ROBOT_SHOT_VER}" alt="GoIM 群机器人 actionCard 通知卡片与 link 图文链接卡片在深色主题下的渲染效果" loading="lazy">
          <figcaption>上方为 <code>actionCard</code> 发布通知卡片（含绿色状态色条、双列属性字段与主/危险按钮）；下方为 <code>link</code> 图文外链播报卡片与 <code>@所有人</code> 标签。</figcaption>
        </figure>

        <h3>1. 纯文本消息（<code>text</code>）</h3>
        <p>使用 <code>text.content</code>（亦兼容顶层简写 <code>content</code>），支持 <code>\\n</code> 换行，最长 4000 字符。</p>
        ${codeBlock("text 请求示例", `{
  "msgtype": "text",
  "clientMsgId": "alert-20261228-001",
  "text": {
    "content": "【告警】支付网关连接池使用率达到 92%，请值班同学尽快排查数据库连接状态。"
  },
  "at": {
    "isAtAll": false,
    "atUsernames": ["林晓"]
  }
}`)}

        <h3>2. Markdown 富文本消息（<code>markdown</code>）</h3>
        <p>必填 <code>markdown.title</code>（最长 128 字符，用作卡片标题与会话预览）和 <code>markdown.text</code>（最长 8000 字符）。支持安全 Markdown 子集：<code>#</code>–<code>######</code> 标题、<code>**加粗**</code>、<code>*斜体*</code>、<code>~~删除线~~</code>、<code>&gt;</code> 引用、无序/有序列表、行内代码与围栏代码块、<code>---</code> 分割线，以及仅允许 <code>http://</code> 与 <code>https://</code> 协议的链接和图片。</p>
        ${codeBlock("markdown 请求示例", `{
  "msgtype": "markdown",
  "markdown": {
    "title": "生产环境 CPU 告警汇总",
    "text": "### 生产告警详情\\n> 告警级别：**P1 严重** · 触发集群 \`prod-cn-east\`\\n\\n- 服务：\`goim-gateway\`\\n- 指标：CPU 持续 5 分钟 **93.4%** ~~原阈值 80%~~\\n- 处理人：请核查，[打开监控面板](https://grafana.internal/d/prod)"
  },
  "at": { "isAtAll": true }
}`)}

        <h3>3. 交互式通知卡片（<code>actionCard</code> / <code>card</code>）</h3>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>字段</th><th>类型</th><th>必填</th><th>说明</th></tr></thead>
          <tbody>
            <tr><th><code>title</code></th><td><code>string</code></td><td>是</td><td>卡片标题与会话预览，最长 128 字符。</td></tr>
            <tr><th><code>text</code></th><td><code>string</code></td><td>是</td><td>卡片正文，支持 Markdown 语法，最长 8000 字符。</td></tr>
            <tr><th><code>headerTheme</code></th><td><code>string</code></td><td>否</td><td>顶部状态色条：<code>default</code> / <code>info</code>（蓝）/ <code>success</code>（绿）/ <code>warning</code>（琥珀）/ <code>danger</code>（红）。</td></tr>
            <tr><th><code>fields</code></th><td><code>array</code></td><td>否</td><td>双列 KV 属性网格，最多 12 项，每项 <code>{"label": "字段名", "value": "字段值"}</code>（最长 40 / 120 字符）。</td></tr>
            <tr><th><code>singleTitle</code> / <code>singleURL</code></th><td><code>string</code></td><td>否</td><td>单按钮标题与链接（须同时填写，优先级高于 <code>btns</code>）。</td></tr>
            <tr><th><code>btns</code></th><td><code>array</code></td><td>否</td><td>多按钮数组，最多 6 项：<code>{"title", "actionURL", "style"}</code>；<code>style</code> 可选 <code>default</code> / <code>primary</code> / <code>danger</code>，链接仅限 <code>http/https</code>。</td></tr>
            <tr><th><code>btnOrientation</code></th><td><code>string</code></td><td>否</td><td>按钮排列方向：<code>"1"</code> 横排（默认）、<code>"0"</code> 竖排。</td></tr>
          </tbody>
        </table></div>
        ${codeBlock("actionCard 请求示例", `{
  "msgtype": "actionCard",
  "actionCard": {
    "title": "版本 v0.4.0 生产发布完成",
    "text": "自动化冒烟测试全部通过，核心接口 P99 耗时 **21ms**。",
    "headerTheme": "success",
    "btnOrientation": "1",
    "fields": [
      { "label": "发布环境", "value": "生产集群 (cn-east)" },
      { "label": "触发人", "value": "陈默 (chen.mo)" },
      { "label": "代码分支", "value": "main @ 9f2a1c0" },
      { "label": "总耗时", "value": "38 秒" }
    ],
    "btns": [
      { "title": "查看构建日志", "actionURL": "https://ci.internal/pipelines/1024", "style": "primary" },
      { "title": "一键回滚", "actionURL": "https://ci.internal/rollback/1024", "style": "danger" }
    ]
  },
  "at": { "atUsernames": ["林晓"] }
}`)}

        <h3>4. 图文链接卡片（<code>link</code>）</h3>
        <p>必填 <code>link.title</code>（最长 128 字符）、<code>link.text</code>（最长 1000 字符）与 <code>link.messageUrl</code>（<code>http://</code> 或 <code>https://</code>），可选 <code>link.picUrl</code> 在右侧渲染缩略图。</p>
        ${codeBlock("link 请求示例", `{
  "msgtype": "link",
  "link": {
    "title": "2026 Q4 系统容量压测报告",
    "text": "点击查看局域网多节点群聊吞吐与文件直传压测完整指标与优化建议。",
    "messageUrl": "https://docs.internal/reports/q4-capacity",
    "picUrl": "https://docs.internal/assets/report-thumb.png"
  },
  "at": { "isAtAll": true }
}`)}

        <h3>5. 通用 <code>at</code> 提及参数</h3>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>字段</th><th>类型</th><th>匹配规则</th></tr></thead>
          <tbody>
            <tr><th><code>isAtAll</code></th><td><code>boolean</code></td><td>是否 <code>@所有人</code>（默认 <code>false</code>），为 <code>true</code> 时显示 <code>@所有人</code> 标签并触发群提醒。</td></tr>
            <tr><th><code>atUserIds</code> / <code>atPeerIds</code></th><td><code>string[]</code></td><td>按群成员的 GoIM Peer ID 精确匹配。</td></tr>
            <tr><th><code>atUsernames</code> / <code>atNames</code></th><td><code>string[]</code></td><td>按成员昵称或本群昵称匹配（不区分大小写）。</td></tr>
            <tr><th><code>atMobiles</code></th><td><code>string[]</code></td><td>按成员个人资料中的手机号或座机号匹配。</td></tr>
          </tbody>
        </table></div>
        <p>客户端会自动忽略非当前群成员的标识，避免产生无效提醒。</p>

        <h2 id="errors">错误码与常见问题</h2>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>业务码 <code>code</code></th><th>HTTP 状态</th><th>含义与排查建议</th></tr></thead>
          <tbody>
            <tr><th><code>0</code></th><td><code>200</code></td><td>发送成功（命中幂等去重时附带 <code>data.idempotent = true</code>）。</td></tr>
            <tr><th><code>40001</code></th><td><code>200</code> / <code>405</code></td><td>参数非法或缺失（如 JSON 语法错误、缺少/不支持的 <code>msgtype</code>、请求方法错误、未传 <code>application/json</code>、请求体超 256 KiB、字段超长、非 <code>http/https</code> 链接、时间戳或 Nonce 格式非法）。</td></tr>
            <tr><th><code>40100</code></th><td><code>401</code></td><td>加签校验失败（缺少 <code>timestamp</code>/<code>sign</code>、时间差超过 &plusmn;5 分钟、HMAC 不匹配、<code>Body-SHA256</code> 不匹配或 Nonce 重复使用）。</td></tr>
            <tr><th><code>40301</code></th><td><code>403</code></td><td>拒绝调用（非局域网来源 IP、携带浏览器 <code>Origin</code> 头、非法 <code>Host</code> 头、机器人已停用、群已解散或当前设备非群主、未命中关键词、来源 IP 不在白名单）。</td></tr>
            <tr><th><code>40401</code></th><td><code>404</code></td><td>接口路径不存在或 <code>access_token</code> 无效。</td></tr>
            <tr><th><code>42901</code></th><td><code>429</code></td><td>触发频率限制（超出单机器人 <code>1~120 条/分钟</code>、来源 IP 预鉴权 <code>240 次/分钟</code> 或防重放缓存上限）。</td></tr>
            <tr><th><code>50000</code></th><td><code>500</code></td><td>群主客户端本地持久化或分发异常，请结合 <code>requestId</code> 检查客户端日志。</td></tr>
          </tbody>
        </table></div>

        <h3>常见问题（FAQ）</h3>
        <ul>
          <li><strong>Q1：为什么浏览器里直接 <code>fetch</code> 调用返回 403？</strong> 为防止网页跨站请求伪造（CSRF）攻击本机 Webhook 端口，GoIM 会主动拒绝携带 <code>Origin</code> 请求头的请求。请通过服务端代码、CI/CD 任务、<code>curl</code>、Python、Go、Node.js 或 PowerShell 发起调用。</li>
          <li><strong>Q2：群主或群成员离线时会怎样？</strong> Webhook 服务运行在群主电脑上，因此推送时需保证群主 GoIM 在线（长期生产告警建议部署在常开机的运维/管理机上）。离线群成员的消息会自动进入群主发件箱，成员重连后立即补投。</li>
          <li><strong>Q3：为什么提示「签名校验失败」？</strong> 请依次检查：① 待签名串中间是否为单个换行符 <code>\\n</code>；② Base64 结果是否进行了 URL 编码（<code>+</code>、<code>/</code>、<code>=</code>）；③ 调用机与群主客户端时钟差是否在 &plusmn;5 分钟内；④ 若传入了 <code>X-GoIM-Body-SHA256</code>，必须使用 v2 待签名格式。</li>
          <li><strong>Q4：重置调用 ID 或加签密钥会影响历史消息吗？</strong> 不会。已发送消息保留了机器人名称与图标快照，重置仅吊销旧凭证并立即启用新凭证。</li>
          <li><strong>Q5：如何防止业务重试导致重复刷屏？</strong> 在顶层传入业务唯一幂等键 <code>clientMsgId</code>（或 <code>msgKey</code>），同一机器人重复提交将直接返回原 <code>msgId</code> 且不重复入群。</li>
        </ul>
        `;
      },
    },
    {
      slug: "building",
      group: "安全与开发",
      title: "从源码构建与开源许可",
      description: "使用 Go 与 Viva 从源码构建 GoIM、运行无头冒烟测试以及开源许可证说明。",
      toc: [
        { id: "toolchain", label: "快速构建与测试" },
        { id: "packaging", label: "跨平台助手与打包" },
        { id: "license", label: "致谢与开源许可" },
      ],
      body: () => `
        <h2 id="toolchain">快速构建与测试</h2>
        <p>使用 CI 固定的 Go 工具链（当前为 1.27.3），Go 会按 <code>go.mod</code> 自动下载对应版本的原生桌面框架 <a href="https://github.com/vivaui/viva" target="_blank" rel="noopener noreferrer">Viva</a>：</p>
        <pre><code>go test ./... -count=1
go vet ./...
go run ./cmd/goim</code></pre>
        <p>Windows 上运行 <code>pwsh -File scripts/start-temp-dev.ps1 -Loopback</code> 可启动使用独立配置目录的本地开发客户端；运行 <code>pwsh -File scripts/smoke-headless.ps1</code> 可启动三进程无头冒烟测试。</p>

        <h2 id="packaging">跨平台助手与打包</h2>
        <ul>
          <li>Windows 与 macOS 打包使用 CMake 3.20+ 编译随包集成的 <a href="https://github.com/Ezreal-byte/shotlet" target="_blank" rel="noopener noreferrer">Shotlet</a> 截图助手（Windows 需 VS C++ 工具链，macOS 需 Xcode 命令行工具）。</li>
          <li>Windows Setup 安装包借助 NSIS 通过 <code>go run ./cmd/package --windows-setup</code> 构建。</li>
          <li>Linux 发布采用纯 Go 构建路径（<code>CGO_ENABLED=0</code>），严格维持 GLIBC 2.28 运行基线。</li>
        </ul>

        <h2 id="license">致谢与开源许可</h2>
        <p>GoIM 采用 <a href="${REPO_URL}/blob/main/LICENSE" target="_blank" rel="noopener noreferrer">Apache License 2.0</a> 开源。感谢 <a href="https://github.com/vivaui/viva" target="_blank" rel="noopener noreferrer">t8y2 / Viva</a> 与 <a href="https://github.com/imjakey/shotlet" target="_blank" rel="noopener noreferrer">imjakey / Shotlet</a> 提供优秀的开源基础能力。</p>
      `,
    },
  ];
}

function renderDocsPage(lang, docs, index) {
  const isEn = lang === "en";
  const doc = docs[index];
  const base = isEn ? "en/" : "";
  const route = base + "docs/" + (doc.slug ? doc.slug + "/" : "");
  const altRoute = (isEn ? "" : "en/") + "docs/" + (doc.slug ? doc.slug + "/" : "");

  const groups = [];
  for (const item of docs) {
    let g = groups.find((x) => x.name === item.group);
    if (!g) {
      g = { name: item.group, items: [] };
      groups.push(g);
    }
    g.items.push(item);
  }

  const navHtml = groups
    .map((g) => {
      const links = g.items
        .map((item) => {
          const href = relHref(route, base + "docs/" + (item.slug ? item.slug + "/" : ""));
          const current = item.slug === doc.slug ? ' aria-current="page"' : "";
          return `<li><a href="${href}"${current}>${esc(item.title)}</a></li>`;
        })
        .join("");
      return `<div class="docs-nav-group"><div class="docs-nav-heading">${esc(g.name)}</div><ul class="docs-nav-list">${links}</ul></div>`;
    })
    .join("");

  const tocHtml = doc.toc
    .map((t, i) => `<a href="#${t.id}"${i === 0 ? ' class="is-active"' : ""}>${esc(t.label)}</a>`)
    .join("");

  const prev = docs[index - 1];
  const next = docs[index + 1];
  const pagerHtml = `<nav class="docs-pager" aria-label="${isEn ? "Pagination" : "上下篇"}">
    ${prev ? `<a href="${relHref(route, base + "docs/" + (prev.slug ? prev.slug + "/" : ""))}"><small>${isEn ? "Previous" : "上一篇"}</small><strong>← ${esc(prev.title)}</strong></a>` : ""}
    ${next ? `<a class="next" href="${relHref(route, base + "docs/" + (next.slug ? next.slug + "/" : ""))}"><small>${isEn ? "Next" : "下一篇"}</small><strong>${esc(next.title)} →</strong></a>` : ""}
  </nav>`;

  const mainHtml = `    <div class="page-wide">
      <div class="docs-shell">
        <aside class="docs-sidebar" aria-label="${isEn ? "Documentation navigation" : "文档导航"}">${navHtml}</aside>
        <article class="docs-article">
          <details class="docs-mobile-nav">
            <summary><span>${isEn ? "Documentation menu" : "文档目录"}</span><span>▾</span></summary>
            <div class="docs-mobile-body">${navHtml}</div>
          </details>
          <p class="docs-kicker">${esc(doc.group)}</p>
          <h1>${esc(doc.title)}</h1>
          <p class="docs-lead">${esc(doc.description)}</p>
          <div class="prose">${doc.body(route)}</div>
          ${pagerHtml}
        </article>
        <aside class="docs-toc" aria-label="${isEn ? "On this page" : "本页目录"}">
          <div class="docs-toc-title">${isEn ? "On this page" : "本页目录"}</div>
          <nav class="docs-toc-list">${tocHtml}</nav>
        </aside>
      </div>
    </div>`;

  return {
    route,
    html: renderShell({
      lang,
      route,
      altRoute,
      activeNav: "docs",
      title: `${doc.title} · GoIM ${isEn ? "Docs" : "文档"}`,
      description: doc.description,
      mainHtml,
    }),
  };
}

function renderReleaseDownloads(lang, rel, downloadHref) {
  const isEn = lang === "en";
  const baseUrl = `${REPO_URL}/releases/download/${rel.tag}`;
  const releaseUrl = `${REPO_URL}/releases/tag/${rel.tag}`;

  if (TAG_ONLY_VERSIONS.has(rel.version)) {
    return `<section class="changelog-downloads changelog-downloads-empty" aria-label="${isEn ? `Download ${rel.tag}` : `下载 ${rel.tag}`}">
      <div class="changelog-downloads-head">
        <h3 id="${rel.id}-downloads">${isEn ? `Downloads (${rel.tag})` : `下载 ${rel.tag}`}</h3>
        <div class="changelog-downloads-meta">
          <a href="${downloadHref}">${isEn ? "Latest download page" : "前往最新版下载页"}</a>
          <a href="${releaseUrl}" target="_blank" rel="noopener noreferrer">${isEn ? "GitHub Tag" : "GitHub 标签"}</a>
        </div>
      </div>
      <p class="changelog-downloads-note">${isEn ? "This version was published as a source tag without standalone installer binaries. Please use the latest stable download." : "该版本仅保留源码标签，未单独上传安装包，请前往下载页获取最新稳定版。"}</p>
    </section>`;
  }

  const portableOnly = PORTABLE_ONLY_VERSIONS.has(rel.version);
  const pkg = (suffix, label, ext) =>
    `<a class="changelog-dl-pill" href="${baseUrl}/GoIM_${rel.version}_${suffix}" target="_blank" rel="noopener noreferrer"><span>${esc(label)}</span><code>${ext}</code></a>`;

  const rows = portableOnly
    ? [
        {
          os: "Windows",
          links: [
            pkg("windows_amd64.zip", isEn ? "x64 Portable" : "x64 便携版", ".zip"),
            pkg("windows_arm64.zip", isEn ? "ARM64 Portable" : "ARM64 便携版", ".zip"),
          ],
        },
        {
          os: "macOS",
          links: [
            pkg("darwin_arm64.zip", isEn ? "Apple silicon" : "Apple 芯片", ".zip"),
            pkg("darwin_amd64.zip", "Intel", ".zip"),
          ],
        },
        {
          os: "Linux",
          links: [
            pkg("linux_amd64.tar.gz", "x64", ".tar.gz"),
            pkg("linux_arm64.tar.gz", "ARM64", ".tar.gz"),
          ],
        },
      ]
    : [
        {
          os: "Windows",
          links: [
            pkg("windows_amd64-Setup.exe", isEn ? "x64 Setup" : "x64 安装包", ".exe"),
            pkg("windows_amd64.zip", isEn ? "x64 Portable" : "x64 便携版", ".zip"),
            pkg("windows_arm64-Setup.exe", isEn ? "ARM64 Setup" : "ARM64 安装包", ".exe"),
            pkg("windows_arm64.zip", isEn ? "ARM64 Portable" : "ARM64 便携版", ".zip"),
          ],
        },
        {
          os: "macOS",
          links: [
            pkg("darwin_arm64.dmg", isEn ? "Apple silicon" : "Apple 芯片", ".dmg"),
            pkg("darwin_arm64.zip", isEn ? "Apple silicon" : "Apple 芯片", ".zip"),
            pkg("darwin_amd64.dmg", "Intel", ".dmg"),
            pkg("darwin_amd64.zip", "Intel", ".zip"),
          ],
        },
        {
          os: "Linux",
          links: [
            pkg("linux_amd64.deb", "x64", ".deb"),
            pkg("linux_amd64.tar.gz", "x64", ".tar.gz"),
            pkg("linux_arm64.deb", "ARM64", ".deb"),
            pkg("linux_arm64.tar.gz", "ARM64", ".tar.gz"),
          ],
        },
      ];

  const rowsHtml = rows
    .map(
      (r) =>
        `<div class="changelog-dl-row"><span class="changelog-dl-os">${r.os}</span><div class="changelog-dl-links">${r.links.join("")}</div></div>`
    )
    .join("");

  return `<section class="changelog-downloads" aria-label="${isEn ? `Download ${rel.tag}` : `下载 ${rel.tag}`}">
      <div class="changelog-downloads-head">
        <h3 id="${rel.id}-downloads">${isEn ? `Downloads (${rel.tag})` : `下载 ${rel.tag}`}</h3>
        <div class="changelog-downloads-meta">
          <a href="${baseUrl}/SHA256SUMS" target="_blank" rel="noopener noreferrer">SHA256SUMS</a>
          <a href="${releaseUrl}" target="_blank" rel="noopener noreferrer">GitHub Release</a>
        </div>
      </div>
      <div class="changelog-dl-grid">${rowsHtml}</div>
    </section>`;
}

function renderChangelogPage(lang, releases) {
  const isEn = lang === "en";
  const base = isEn ? "en/" : "";
  const route = base + "changelog/";
  const altRoute = (isEn ? "" : "en/") + "changelog/";
  const downloadHref = relHref(route, base + "download/");

  const versionListHtml = releases
    .map((rel, i) => {
      const latestTag = i === 0 ? `<small>${isEn ? "Latest" : "最新"}</small>` : "";
      return `<a class="changelog-version-link${i === 0 ? " is-active" : ""}" href="#${rel.id}"${i === 0 ? ' aria-current="true"' : ""}><span>${rel.tag}</span>${latestTag}</a>`;
    })
    .join("\n            ");

  const tocPanelsHtml = releases
    .map((rel, i) => {
      const links = rel.sections
        .map((s, si) => `<a href="#${rel.id}-s${si}">${esc(s.heading)}</a>`)
        .join("") + `<a href="#${rel.id}-downloads">${isEn ? "Downloads" : "下载安装包"}</a>`;
      return `<div data-changelog-toc="${rel.id}"${i === 0 ? "" : " hidden"}>
            <p class="changelog-toc-title">${rel.tag}</p>
            <p class="changelog-toc-subtitle">${isEn ? "In this release" : "本版本包含"}</p>
            <nav class="changelog-toc-list">${links}</nav>
          </div>`;
    })
    .join("\n          ");

  const releasesHtml = releases
    .map((rel, i) => {
      const sectionsHtml = rel.sections
        .map((s, si) => {
          const items = s.items.length
            ? `<ul>${s.items.map((item) => `<li>${renderInlineMarkdown(item)}</li>`).join("")}</ul>`
            : "";
          const paras = s.paragraphs.map((p) => `<p>${renderInlineMarkdown(p)}</p>`).join("");
          return `<section><h3 id="${rel.id}-s${si}">${esc(s.heading)}</h3>${items}${paras}</section>`;
        })
        .join("");
      const actionHref = i === 0 ? downloadHref : `#${rel.id}-downloads`;
      const actionLabel = i === 0 ? (isEn ? "Download latest" : "下载最新版") : (isEn ? "Download" : "下载该版本");
      const compareHtml = rel.compareUrl
        ? `<p class="changelog-compare"><a href="${rel.compareUrl}" target="_blank" rel="noopener noreferrer">${esc(rel.compareLabel)} →</a></p>`
        : "";
      const downloadsHtml = renderReleaseDownloads(lang, rel, downloadHref);
      return `<article class="changelog-release" id="${rel.id}" data-changelog-release="${rel.id}">
            <div class="changelog-release-head">
              <div class="changelog-release-meta">
                <span class="changelog-version-pill"><span class="dot"></span>${rel.tag}</span>
                ${i === 0 ? `<span class="changelog-release-date">${isEn ? "Current stable release" : "当前最新稳定版"}</span>` : ""}
              </div>
              <a class="changelog-download" href="${actionHref}">${actionLabel}</a>
            </div>
            <div class="changelog-body">${sectionsHtml}${compareHtml}${downloadsHtml}</div>
          </article>`;
    })
    .join("\n          ");

  const notice = isEn
    ? `<div class="callout" style="margin-bottom:28px"><p>Detailed release notes are authored in Simplified Chinese from GoIM’s repository history; download packages and version tags apply to both Chinese and English interfaces.</p></div>`
    : "";

  const mainHtml = `    <div class="page-wide">
      <div class="page-hero">
        <h1>${isEn ? "Changelog" : "更新日志"}</h1>
        <p>${isEn ? "Every published stable release of GoIM, generated directly from the repository release notes." : "记录 GoIM 每一个正式稳定版本的新功能、改进与问题修复，自动同步自仓库发布说明。"}</p>
      </div>
      <div class="changelog-shell">
        <aside class="changelog-sidebar changelog-sidebar-left" aria-label="${isEn ? "Versions" : "版本列表"}">
          <div class="changelog-sidebar-title"><span>${isEn ? "Releases" : "全部版本"} (${releases.length})</span></div>
          <nav class="changelog-version-list">
            ${versionListHtml}
          </nav>
        </aside>
        <div class="changelog-content">
          ${notice}
          ${releasesHtml}
        </div>
        <aside class="changelog-sidebar changelog-sidebar-right" aria-label="${isEn ? "Release contents" : "当前版本目录"}">
          ${tocPanelsHtml}
        </aside>
      </div>
    </div>`;

  return {
    route,
    html: renderShell({
      lang,
      route,
      altRoute,
      activeNav: "changelog",
      title: isEn ? "Changelog · GoIM" : "更新日志 · GoIM",
      description: isEn ? "Stable release history and user-visible changes for GoIM." : "GoIM 全部正式稳定版本的更新日志与变更记录。",
      mainHtml,
    }),
  };
}

function renderCompatibilityPage(lang) {
  const isEn = lang === "en";
  const base = isEn ? "en/" : "";
  const route = base + "compatibility/";
  const altRoute = (isEn ? "" : "en/") + "compatibility/";
  const downloadHref = relHref(route, base + "download/");
  const netHref = relHref(route, base + "docs/networking/");
  const installHref = relHref(route, base + "docs/install/");

  const mainHtml = isEn
    ? `    <div class="narrow compat-page">
      <h1>Compatibility &amp; Interoperability</h1>
      <p class="compat-intro">GoIM automatically detects the peer’s protocol on your LAN so teams can migrate smoothly from legacy intranet messengers while running across Windows, macOS, Linux, Kylin and UnionTech UOS.</p>

      <section class="compat-section" id="clients">
        <h2>Cross-client interoperability matrix</h2>
        <p>Toggle legacy compatibility or adjust ports in <strong>Settings → Network &amp; Interoperability</strong>, or launch with <code>--no-compatibility</code> for GoIM-only mode.</p>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>Client / Protocol</th><th>Verified version</th><th>Status</th><th>Verified capabilities</th></tr></thead>
          <tbody>
            <tr>
              <th>Neiwangtong (内网通)</th>
              <td><code>3.4.3055</code></td>
              <td><span class="status-pill">Verified</span></td>
              <td>Auto discovery &amp; cross-subnet IP scan; direct &amp; group text, 84 built-in emoji, inline images (PNG/JPEG/GIF), ordinary files (4 GiB+ direct), batched large folders (&gt;100 files / 100 MiB) with original mtime preservation, recall, offline delivery, profile &amp; group avatar sync, quote text fallback.</td>
            </tr>
            <tr>
              <th>FeiQ 2013 (飞秋)</th>
              <td><code>3.0.0.2</code></td>
              <td><span class="status-pill">Verified</span></td>
              <td>Auto discovery &amp; cross-subnet unicast keepalive, extended header negotiation, two-way Chinese text &amp; 80+ emoji, window nudge, inline images (including LZW), files &amp; nested folders, decline sync, basic group chat and quote text fallback.</td>
            </tr>
            <tr>
              <th>IP Messenger (飞鸽)</th>
              <td><code>5.9.1</code></td>
              <td><span class="status-pill">Verified</span></td>
              <td>12 automated stock checks passing: automatic discovery, two-way Chinese messages, file transfers, interrupted recovery, offline text redelivery and quote text fallback.</td>
            </tr>
            <tr>
              <th>LocalSend</th>
              <td><code>v2.2</code></td>
              <td><span class="status-pill">Built-in</span></td>
              <td>Two-way file, folder and text transfers with Android, iOS, macOS, Windows and Linux LocalSend apps, supporting per-file selection and PIN protection.</td>
            </tr>
          </tbody>
        </table></div>
      </section>

      <section class="compat-section" id="os">
        <h2>Operating systems &amp; domestic Linux desktops</h2>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>Platform</th><th>Architectures</th><th>Package</th><th>Key details</th></tr></thead>
          <tbody>
            <tr><th>Windows 10 / 11</th><td>x64, ARM64</td><td><code>Setup.exe</code>, <code>.zip</code></td><td>Native Direct2D/Viva UI, Shotlet screenshots &amp; recording, Windows Hello (Win 11), in-app signed update for both Setup and portable ZIP.</td></tr>
            <tr><th>macOS 13+</th><td>Apple silicon, Intel</td><td><code>.dmg</code>, <code>.zip</code></td><td>Native bundle, Shotlet helper, Touch ID unlock, in-app signed update in writable Applications folder.</td></tr>
            <tr><th>Ubuntu / Debian</th><td>x64, ARM64</td><td><code>.deb</code>, <code>.tar.gz</code></td><td>Pure-Go GLIBC 2.28 baseline; bundled offline file picker fallback; GStreamer 1.10+ video playback.</td></tr>
            <tr><th>Kylin &amp; UnionTech UOS V20</th><td>x64, ARM64</td><td><code>.deb</code>, <code>.tar.gz</code></td><td><code>xz</code>-compressed DEB verified on Debian 10 / GLIBC 2.28 baseline. Pick <code>amd64</code> for <code>x86_64</code> or <code>arm64</code> for <code>aarch64</code>.</td></tr>
          </tbody>
        </table></div>
        <p><a href="${downloadHref}">Download packages for your platform</a> · <a href="${installHref}">Installation requirements</a> · <a href="${netHref}">Firewall port reference</a></p>
      </section>

      <section class="compat-section" id="notes">
        <h2>Known boundaries &amp; migration notes</h2>
        <div class="faq-grid">
          <article class="card"><h3>Neiwangtong 4 GiB &amp; group folders</h3><p>Direct file transfers over 4 GiB are verified with stock Neiwangtong 3.4.3055 on Windows. Individual group files remain under 4 GiB. Batched directory transfers (&gt;100 items or &gt;100 MiB) and 500 ms progress ACKs are supported since v0.3.6.</p></article>
          <article class="card"><h3>Legacy quote replies</h3><p>Because Neiwangtong, IPMSG and FeiQ protocols do not carry structured quote blocks, GoIM displays rich quote bubbles locally and prepends a readable <code>[Quote Sender: summary]</code> text prefix when sending to legacy peers.</p></article>
          <article class="card"><h3>Linux desktop session</h3><p>Requires X11 or XWayland with X11, XKB, Vulkan and ALSA libraries. Remote desktop hosting on Wayland requires desktop portal support.</p></article>
          <article class="card"><h3>Air-gapped networks</h3><p>No internet is required for daily messaging, file sharing, printing or legacy interop. Administrators can deploy a LAN update mirror inside GoIM to upgrade offline workstations.</p></article>
        </div>
      </section>
    </div>`
    : `    <div class="narrow compat-page">
      <h1>兼容性与跨客户端互通</h1>
      <p class="compat-intro">GoIM 会按对端自动识别并选择协议，助力政企与办公团队从传统局域网工具平滑迁移，同时原生覆盖 Windows、macOS、Linux 以及银河麒麟、统信 UOS 桌面。</p>

      <section class="compat-section" id="clients">
        <h2>跨客户端互通矩阵</h2>
        <p>可在「设置 → 网络与互通」按需开关旧协议互通或修改监听端口，也可用 <code>--no-compatibility</code> 启动纯 GoIM 模式。</p>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>客户端 / 协议</th><th>已验证版本</th><th>状态</th><th>已验证的核心能力</th></tr></thead>
          <tbody>
            <tr>
              <th>内网通</th>
              <td><code>3.4.3055</code></td>
              <td><span class="status-pill">双向实测通过</span></td>
              <td>自动发现与跨网段 IP 扫描；单聊与群聊双向文字、84 个内置表情映射、内联图片（PNG／JPEG／GIF）、普通文件（单聊突破 4 GiB）、大文件夹／超百文件目录分批传输与时间戳还原、撤回、离线补投、个人与群头像同步、自动同意入群与引用回复纯文本降级。</td>
            </tr>
            <tr>
              <th>飞秋 2013</th>
              <td><code>3.0.0.2</code></td>
              <td><span class="status-pill">双向实测通过</span></td>
              <td>自动发现与跨网段单播保活、扩展头协商、双向中文与 80+ 表情、窗口抖动、双向内联图片（含 LZW 大图）、普通文件与嵌套文件夹直传、拒收同步、基础群消息与引用文本降级。</td>
            </tr>
            <tr>
              <th>飞鸽 IP Messenger</th>
              <td><code>5.9.1</code></td>
              <td><span class="status-pill">12 项自动验收通过</span></td>
              <td>自动发现、双向中文消息、普通文件收发、中断恢复、离线文字补投与引用回复纯文本降级。</td>
            </tr>
            <tr>
              <th>LocalSend</th>
              <td><code>v2.2</code></td>
              <td><span class="status-pill">内置支持</span></td>
              <td>与 Android、iOS、macOS、Windows、Linux 版 LocalSend 双向互传文件、文件夹与文本，支持按文件勾选和接收 PIN。</td>
            </tr>
          </tbody>
        </table></div>
      </section>

      <section class="compat-section" id="os">
        <h2>操作系统与信创桌面支持</h2>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>系统平台</th><th>支持架构</th><th>安装包</th><th>关键特性与运行条件</th></tr></thead>
          <tbody>
            <tr><th>Windows 10 / 11</th><td>x64、ARM64</td><td><code>Setup.exe</code>、<code>.zip</code></td><td>原生 Viva 渲染、Shotlet 截图标注与录屏、Windows Hello 解锁（Win 11）、安装版与便携版均支持签名自更新。</td></tr>
            <tr><th>macOS 13+</th><td>Apple 芯片、Intel</td><td><code>.dmg</code>、<code>.zip</code></td><td>原生应用包、Shotlet 截图助手、Touch ID 锁屏解锁、可写目录支持签名自更新。</td></tr>
            <tr><th>Ubuntu / Debian</th><td>x64、ARM64</td><td><code>.deb</code>、<code>.tar.gz</code></td><td>纯 Go 构建严格遵循 GLIBC 2.28 基线，内置离线文件选择器兜底，支持 GStreamer 1.10+ 视频播放。</td></tr>
            <tr><th>银河麒麟 / 统信 UOS V20</th><td>x64、ARM64</td><td><code>.deb</code>、<code>.tar.gz</code></td><td><code>xz</code> 压缩 DEB 包并在 Debian 10 / GLIBC 2.28 环境逐版自动校验。<code>uname -m</code> 为 <code>x86_64</code> 选 amd64，<code>aarch64</code> 选 arm64。</td></tr>
          </tbody>
        </table></div>
        <p><a href="${downloadHref}">前往选择对应安装包</a> · <a href="${installHref}">查看详细安装条件</a> · <a href="${netHref}">查看防火墙端口清单</a></p>
      </section>

      <section class="compat-section" id="notes">
        <h2>常见兼容边界与说明</h2>
        <div class="faq-grid">
          <article class="card"><h3>内网通大文件与大文件夹</h3><p>单聊普通文件已与 Windows 原版 3.4.3055 实测双向突破 4 GiB（群聊单文件仍须小于 4 GiB）。自 v0.3.6 起支持超 100 个文件／100 MiB 的分批目录清单、500 ms 进度确认与源文件修改时间还原。</p></article>
          <article class="card"><h3>旧协议引用回复兼容</h3><p>内网通、飞鸽与飞秋协议本身不支持结构化引用。GoIM 本地继续渲染引用气泡，发往旧协议对端时自动在消息前拼接 <code>[引用 发送者：原文摘要…]</code> 文本前缀，确保完整可读。</p></article>
          <article class="card"><h3>Linux 桌面与远程协助</h3><p>需要 X11 或 XWayland 会话及 X11、XKB、Vulkan、ALSA 运行库；Wayland 下使用远程桌面被协助端需桌面环境提供屏幕共享与远程桌面门户。</p></article>
          <article class="card"><h3>完全离线内网使用</h3><p>日常聊天、传文件、网页分享、打印共享与旧客户端互通均不依赖外网；管理员可开启内置「局域网更新源」完成全员离线签名升级。</p></article>
        </div>
      </section>
    </div>`;

  return {
    route,
    html: renderShell({
      lang,
      route,
      altRoute,
      activeNav: "compatibility",
      title: isEn ? "Compatibility · GoIM" : "兼容性 · GoIM",
      description: isEn ? "Cross-client interoperability and OS compatibility matrix for GoIM." : "GoIM 与内网通、飞秋、飞鸽、LocalSend 互通进度及信创操作系统兼容性说明。",
      mainHtml,
    }),
  };
}

function updateHomePage(html, lang) {
  const isEn = lang === "en";
  html = html.replace(/style\.css\?v=\d+/g, `style.css?v=${ASSET_VER}`);
  html = html.replace(/site\.js\?v=\d+/g, `site.js?v=${ASSET_VER}`);
  html = html.replace(/(assets\/screenshots\/[a-z0-9-]+\.png)(?:\?v=[0-9.]+)?/g, `$1?v=${SCREENSHOT_VER}`);
  if (isEn) {
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.en.md"', 'href="docs/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/releases"', 'href="changelog/"');
    html = html.replaceAll('href="#compatibility">Compatibility</a>', 'href="compatibility/">Compatibility</a>');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/neiwangtong-compatibility-progress.md"', 'href="compatibility/#clients"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/releases/0.1.16.md"', 'href="docs/install/#linux"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/ipmsg-compatibility-progress.md"', 'href="compatibility/#clients"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.en.md#discover-goim-across-routed-subnets"', 'href="docs/networking/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.en.md#quick-start"', 'href="docs/#file-sharing"');
  } else {
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.md"', 'href="docs/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/releases"', 'href="changelog/"');
    html = html.replaceAll('href="#compatibility">兼容性</a>', 'href="compatibility/">兼容性</a>');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/neiwangtong-compatibility-progress.md"', 'href="compatibility/#clients"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/releases/0.1.16.md"', 'href="docs/install/#linux"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/docs/ipmsg-compatibility-progress.md"', 'href="compatibility/#clients"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.md#通过内网-dns-跨网段发现-goim"', 'href="docs/networking/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.md#快速开始"', 'href="docs/#file-sharing"');
  }
  const route = isEn ? "en/" : "";
  const items = searchEntries(lang, route)
    .map((e) => `      <li data-keywords="${esc(e.kw)}"><a href="${e.href}">${esc(e.title)}</a></li>`)
    .join("\n");
  html = html.replace(/<ul class="results">[\s\S]*?<\/ul>/, `<ul class="results">\n${items}\n    </ul>`);
  return html;
}

function updateDownloadPage(html, lang) {
  const isEn = lang === "en";
  html = html.replace(/style\.css\?v=\d+/g, `style.css?v=${ASSET_VER}`);
  html = html.replace(/site\.js\?v=\d+/g, `site.js?v=${ASSET_VER}`);
  if (isEn) {
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.en.md"', 'href="../docs/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/releases"', 'href="../changelog/"');
    html = html.replaceAll('href="../#compatibility">Compatibility</a>', 'href="../compatibility/">Compatibility</a>');
    html = html.replaceAll('href="../#kylin">Kylin, UOS and Linux requirements</a>', 'href="../docs/install/#linux">Kylin, UOS and Linux requirements</a>');
    html = html.replace(
      /<p><a href="https:\/\/github\.com\/Ezreal-byte\/GoIM\/releases\/latest">All releases and SHA256 checksums<\/a><\/p>/,
      `<p class="download-meta-links"><a href="../changelog/">View changelog</a> · <a href="../docs/install/">Installation guide</a> · <a href="../compatibility/">Compatibility matrix</a> · <a href="https://github.com/Ezreal-byte/GoIM/releases/latest">GitHub Releases &amp; SHA256SUMS</a></p>`
    );
  } else {
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/blob/main/README.md"', 'href="../docs/"');
    html = html.replaceAll('href="https://github.com/Ezreal-byte/GoIM/releases"', 'href="../changelog/"');
    html = html.replaceAll('href="../#compatibility">兼容性</a>', 'href="../compatibility/">兼容性</a>');
    html = html.replaceAll('href="../#kylin">麒麟、统信与 Linux 运行条件</a>', 'href="../docs/install/#linux">麒麟、统信与 Linux 运行条件</a>');
    html = html.replace(
      /<p><a href="https:\/\/github\.com\/Ezreal-byte\/GoIM\/releases\/latest">全部版本与 SHA256 校验值<\/a><\/p>/,
      `<p class="download-meta-links"><a href="../changelog/">查看更新日志</a> · <a href="../docs/install/">安装与运行条件</a> · <a href="../compatibility/">兼容性矩阵</a> · <a href="https://github.com/Ezreal-byte/GoIM/releases/latest">GitHub Releases 与 SHA256 校验值</a></p>`
    );
  }
  const route = isEn ? "en/download/" : "download/";
  const items = searchEntries(lang, route)
    .map((e) => `      <li data-keywords="${esc(e.kw)}"><a href="${e.href}">${esc(e.title)}</a></li>`)
    .join("\n");
  html = html.replace(/<ul class="results">[\s\S]*?<\/ul>/, `<ul class="results">\n${items}\n    </ul>`);
  return html;
}

export async function buildWebsite(repoRoot = new URL("../", import.meta.url)) {
  const siteRoot = new URL("website/", repoRoot);
  const releases = await loadStableReleases(repoRoot);
  const written = [];

  async function writePage(route, html) {
    const dir = new URL(route, siteRoot);
    await mkdir(dir, { recursive: true });
    const file = new URL("index.html", dir);
    await writeFile(file, html, "utf8");
    written.push(route + "index.html");
  }

  for (const lang of ["zh", "en"]) {
    const docs = getDocsSpec(lang);
    for (let i = 0; i < docs.length; i++) {
      const page = renderDocsPage(lang, docs, i);
      await writePage(page.route, page.html);
    }
    const changelog = renderChangelogPage(lang, releases);
    await writePage(changelog.route, changelog.html);

    const compat = renderCompatibilityPage(lang);
    await writePage(compat.route, compat.html);
  }

  for (const [lang, file] of [["zh", "index.html"], ["en", "en/index.html"]]) {
    const target = new URL(file, siteRoot);
    const updated = updateHomePage(await readFile(target, "utf8"), lang);
    await writeFile(target, updated, "utf8");
    written.push(file);
  }

  for (const [lang, file] of [["zh", "download/index.html"], ["en", "en/download/index.html"]]) {
    const target = new URL(file, siteRoot);
    const updated = updateDownloadPage(await readFile(target, "utf8"), lang);
    await writeFile(target, updated, "utf8");
    written.push(file);
  }

  return { releases: releases.length, written };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const repoRoot = new URL("../", import.meta.url);
  const result = await buildWebsite(repoRoot);
  console.log(`Built ${result.written.length} GoIM website pages (${result.releases} stable releases) in ${fileURLToPath(new URL("website/", repoRoot))}`);
}
