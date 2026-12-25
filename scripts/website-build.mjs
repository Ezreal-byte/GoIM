import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO_URL = "https://github.com/Ezreal-byte/GoIM";
const SITE_ORIGIN = "https://ytltt.cn/goim";
const ASSET_VER = "6";
const SCREENSHOT_VER = "0.3.6";
const TAG_ONLY_VERSIONS = new Set(["0.2.22"]);
const PORTABLE_ONLY_VERSIONS = new Set(["0.1.0"]);

function esc(str = "") {
  return String(str)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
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
      { kw: "network subnet ip scan dns srv firewall ports 47842 47841 9011 2425 53317", title: "Docs · Cross-subnet & firewall ports", href: link("docs/networking/") },
      { kw: "update online self-update lan mirror offline upgrade ed25519", title: "Docs · Online updates & LAN mirror", href: link("docs/updates/") },
      { kw: "security privacy tls sha256 app lock windows hello touch id clear data", title: "Docs · Privacy & security lock", href: link("docs/security/") },
      { kw: "build source go viva shotlet apache license", title: "Docs · Build from source & license", href: link("docs/building/") },
      { kw: "changelog release notes history versions 0.3.6 0.3.5", title: "Changelog · All stable releases", href: link("changelog/") },
      { kw: "compatibility interoperability neiwangtong feiq ipmsg localsend kylin uos", title: "Compatibility · Clients & OS matrix", href: link("compatibility/") },
    ];
  }
  return [
    { kw: "下载 安装 Windows macOS Linux x64 ARM64 deb dmg exe zip 便携版", title: "下载 GoIM", href: link("download/") },
    { kw: "文档 快速开始 入门 聊天 语音 文件共享 打印机共享 截图 主题 动物头像", title: "文档 · 快速开始与核心功能", href: link("docs/") },
    { kw: "安装 运行条件 银河麒麟 统信 UOS Linux GLIBC GStreamer 便携包", title: "文档 · 安装与系统运行条件", href: link("docs/install/") },
    { kw: "跨网段 IP 扫描 DNS SRV 防火墙 放行端口 47842 47841 9011 2425 53317", title: "文档 · 跨网段发现与防火墙端口", href: link("docs/networking/") },
    { kw: "在线更新 自动更新 局域网更新源 内网升级 离线导入 Ed25519", title: "文档 · 在线更新与局域网更新源", href: link("docs/updates/") },
    { kw: "安全 隐私 TLS 加密 SHA-256 应用锁 Windows Hello Touch ID 清除本机数据", title: "文档 · 隐私安全与应用锁", href: link("docs/security/") },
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
            <li><strong>Direct &amp; group chat</strong>: Text, emoji, pictures, videos, quote replies, message search, pinned/muted chats, quick conversation filters (All / Unread / Direct / Groups) and draft badges.</li>
            <li><strong>Appearance &amp; avatars</strong>: 5 color schemes (Classic, Slate, Pine, Crimson, Warm) in both Light and Dark modes (10 themes total) accessible from the top-right palette button, plus 24 built-in animal avatars.</li>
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
          <li><strong>单聊与群聊</strong>：支持文字、表情、图片、视频（小于 500 MiB 默认自动接收并可独立播放）、引用回复、会话搜索、消息撤回、未读与置顶管理；侧栏支持「全部／未读／单聊／群聊」快捷筛选及 <code>[草稿]</code> 提示。</li>
          <li><strong>10 套明暗主题与 24 款内置头像</strong>：顶栏右上角调色板一键切换经典、企业蓝、青松绿、中国红、暖玉纸 5 套配色的明亮与暗黑模式；个人资料内置 24 款小动物头像，点选保存后同步给所有联系人。</li>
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
