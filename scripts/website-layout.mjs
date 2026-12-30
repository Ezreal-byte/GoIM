import { home } from './website-home.mjs'
import { download } from './website-download.mjs'

const icons = {
  globe: '<circle cx="12" cy="12" r="9.25"/><ellipse cx="12" cy="12" rx="4" ry="9.25"/><path d="M3 12h18"/>',
  book: '<path d="M12 6Q7 3 2 5v15q5-2 10 1 5-3 10-1V5q-5-2-10 1v15"/>',
  arrow: '<path d="M4 12h16m-6-6 6 6-6 6"/>',
  next: '<path d="m9 6 6 6-6 6"/>',
  menu: '<path d="M3 8h18M3 16h18"/>',
  launch: '<path d="M6 18 18 6M6 6h12v12"/>',
  expand: '<path d="M9 3H3v6M15 3h6v6M3 15v6h6m6 0h6v-6"/>',
  lock: '<rect x="4" y="10" width="16" height="11" rx="3"/><path d="M7 10V7a5 5 0 1 1 10 0v3m-5 4v3"/>',
  bot: '<path d="M12 3v4M9 3h3M2 12v4m20-4v4M9 12v3m6-3v3"/><rect x="4" y="7" width="16" height="13" rx="4"/>',
  refresh: '<path d="M21 11a9 9 0 0 0-15-5L3 9m0-6v6h6m-6 4a9 9 0 0 0 15 5l3-3m0 6v-6h-6"/>',
  windows: '<path fill="currentColor" stroke="none" d="M2 2h9.4v9.4H2zm10.6 0H22v9.4h-9.4zM2 12.6h9.4V22H2zm10.6 0H22V22h-9.4z"/>',
  macos: '<path fill="currentColor" stroke="none" d="M16.9 1c.2 2.8-2.1 5.1-4.5 5.1C12.2 3.7 14.4 1.3 16.9 1ZM21 16.4c-.6 1.9-2.8 6-5 6-1.5 0-2.3-1-4-1s-2.7 1-4 1C5 22.4.6 14.1 3.7 9.1 5.4 6.4 8 6 10 6.8l2.1.7c1 0 2.2-1.1 4.2-1.1 1.8 0 3.3.8 4.2 2.1-3.7 2.3-3 6.4.5 7.9Z"/>',
  code: '<path d="m7 6-5 6 5 6m10-12 5 6-5 6M14 3l-4 18"/>',
  github: '<path fill="currentColor" stroke="none" d="M12 .7a11.6 11.6 0 0 0-3.66 22.6c.58.1.79-.25.79-.56v-2.17c-3.24.71-3.92-1.38-3.92-1.38-.53-1.35-1.29-1.71-1.29-1.71-1.06-.73.08-.71.08-.71 1.17.08 1.78 1.2 1.78 1.2 1.04 1.79 2.73 1.27 3.4.97.1-.76.4-1.27.74-1.57-2.6-.3-5.32-1.3-5.32-5.76a4.5 4.5 0 0 1 1.2-3.13c-.12-.3-.52-1.48.12-3.09 0 0 .98-.32 3.2 1.19a11 11 0 0 1 5.83 0c2.22-1.51 3.2-1.19 3.2-1.19.64 1.61.24 2.79.12 3.09a4.5 4.5 0 0 1 1.2 3.13c0 4.48-2.73 5.46-5.33 5.75.42.36.79 1.07.79 2.16v3.22c0 .31.21.67.8.56A11.6 11.6 0 0 0 12 .7Z"/>'
}

const repo = 'https://github.com/Ezreal-byte/GoIM'
const canonical = 'https://ytltt.cn/goim/'

export function renderPage(route, page, release) {
  const en = route.startsWith('en/')
  const t = (zh, english) => en ? english : zh
  const path = route.replace(/^en\//, '')
  const base = '../'.repeat(route.split('/').length - 1)
  const root = base + t('', 'en/')
  const icon = (name, size = 18) => `<svg aria-hidden="true" class="icon" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${icons[name] || `<use href="${base}assets/icons.svg#${name}"/>`}</svg>`
  const link = (href, label) => {
    const current = path === href ? 'page' : href === 'docs/' && path.startsWith(href) ? 'location' : ''
    return `<a href="${root + href}"${current ? ` aria-current="${current}"` : ''}>${label}</a>`
  }
  const brand = `<a class="brand" href="${root || './'}" aria-label="GoIM ${t('首页','Home')}">
    <svg viewBox="0 0 32 32" fill="currentColor" aria-hidden="true"><path d="M14 5h10l5-4a1 1 0 0 1 1.6.8V16a4 4 0 0 1-4 4h-4L11 12V8a3 3 0 0 1 3-3ZM5.4 12H9l12 8.3V24a3 3 0 0 1-3 3H8l-5 4a1 1 0 0 1-1.6-.8V16a4 4 0 0 1 4-4Z"/></svg>GoIM</a>`
  const nav = [
    ['docs/', t('文档', 'Docs')], ['download/', t('下载', 'Download')],
    ['changelog/', t('更新日志', 'Changelog')], ['compatibility/', t('兼容性', 'Compatibility')]
  ].map(([href, title]) => link(href, title)).join('')
  const sections = [
    ['interface', t('界面预览', 'Interface')], ['features', t('产品功能','Features')],
    ['interop', t('客户端互通', 'Interoperability')], ['start', t('快速开始', 'Quick start')],
    ['community', t('社区反馈', 'Community')], ['compatibility', t('常见问题','FAQ')]
  ].map(([id, title]) => link('#' + id, title)).join('')
  const search = t('搜索网站', 'Search site')
  const theme = t('切换外观', 'Toggle theme')
  const data = { t, icon, base, release, repo }
  const main = path === '' ? home(data) : path === 'download/' ? download(data) : page.content
  const title = page.title
  const css = path === '' ? 'home' : 'pages'

  return `<!doctype html>
<html lang="${t('zh-CN', 'en')}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>${title}</title>
  <meta name="description" content="${page.description}">
  <meta name="theme-color" content="#08090c">
  <meta property="og:type" content="website">
  <meta property="og:title" content="${title}">
  <meta property="og:description" content="${page.description}">
  <meta property="og:image" content="${canonical}assets/screenshots/chat-dark.png">
  <meta property="og:url" content="${canonical + route}">
  <link rel="canonical" href="${canonical + route}">
  <link rel="alternate" hreflang="zh-CN" href="${canonical + path}">
  <link rel="alternate" hreflang="en" href="${canonical}en/${path}">
  <link rel="icon" href="${base}assets/goim.png">
  <link rel="preload" as="font" type="font/woff2" crossorigin href="${base}assets/fonts/inter-latin.woff2">
  ${path === '' ? `<link rel="preload" as="image" href="${base}horizon.webp">` : ''}
  <script>try { if(localStorage.getItem('goim-theme') === 'light') document.documentElement.dataset.theme = 'light' } catch {}</script>
  <link rel="stylesheet" href="${base}style.css?v=12">
  <link rel="stylesheet" href="${base}${css}.css?v=12">
  <script src="${base}site.js?v=12" defer></script>
</head>
<body>
<a class="skip" href="#main">${t('跳到正文', 'Skip to content')}</a>
<header class="mast">
  <div class="wrap bar">
    ${brand}
    <div class="nav-group">
      <details><summary>${t('产品','Product')}${icon('chevron-down', 14)}</summary><div class="popover">${sections}</div></details>
      <nav class="nav-links" aria-label="${t('主导航', 'Main navigation')}">${nav}</nav>
    </div>
    <div class="tools">
      <button class="search-open scripted" aria-label="${search}" title="${search} (Ctrl K)">${icon('search',16)}<span class="search-label">${t('搜索','Search')}</span><kbd>Ctrl K</kbd></button>
      <details class="language">
        <summary aria-label="${t('选择语言','Language')}">${icon('globe',19)}</summary>
        <div class="popover">
          <a lang="zh-CN" hreflang="zh-CN" href="${base + path || './'}"${en ? '' : ' aria-current="page"'}>简体中文</a>
          <a lang="en" hreflang="en" href="${base}en/${path}"${en ? ' aria-current="page"' : ''}>English</a>
        </div>
      </details>
      <button class="theme scripted" aria-label="${theme}" title="${theme}">${icon('sun',19)}${icon('moon',19)}</button>
      <a class="github" href="${repo}" aria-label="GitHub">${icon('github',17)}<span>GitHub</span></a>
      <details class="mobile-menu">
        <summary aria-label="${t('菜单', 'Menu')}">${icon('menu',22)}</summary>
        <nav class="popover">${nav}${sections}<a href="${repo}">GitHub ${icon('launch',14)}</a></nav>
      </details>
    </div>
  </div>
  ${path !== '' ? '<div class="read-progress" aria-hidden="true"><span></span></div>' : ''}
</header>
<main id="main">${main}</main>
<button class="back-top scripted" type="button" aria-label="${t('回到顶部','Back to top')}" title="${t('回到顶部','Back to top')}" hidden>${icon('chevron-down',18)}</button>
<footer>
  <div class="wrap foot">
    <div>${brand}<p>${t('开源的原生局域网通讯工具', 'Open source, native LAN messaging')}</p></div>
    <nav>${nav}</nav>
    <nav>${link('docs/install/',t('安装说明', 'Installation'))}${link('docs/networking/',t('网络配置','Networking'))}
    ${link('docs/security/',t('隐私与安全','Privacy & security'))}${link('docs/robots/',t('群机器人','Group bots'))}</nav>
    <nav><a href="${repo}">GitHub ${icon('launch',13)}</a><a href="https://linux.do/t/topic/3224616">LINUX DO ${icon('launch',13)}</a>
    <a href="${repo}/blob/main/LICENSE" rel="license">Apache 2.0 ${icon('launch',13)}</a></nav>
  </div>
</footer>
<dialog id="search-dialog" aria-label="${search}">
  <div class="search-field">${icon('search',21)}<input type="search" aria-label="${search}" placeholder="${t('搜索文档、版本或下载…','Search docs, releases and downloads…')}" autocomplete="off">
  <button aria-label="${t('关闭搜索','Close search')}">${icon('x')}</button></div>
  <ul class="results">${page.results}</ul>
  <p class="empty" hidden role="status">${t('没有匹配结果，试试「端口」或「下载」。','No results. Try “ports” or “download”.')}</p>
  <div class="hints"><kbd>↑</kbd><kbd>↓</kbd> ${t('选择','Navigate')} <kbd>↵</kbd> ${t('打开','Open')} <kbd>Esc</kbd> ${t('关闭','Close')}</div>
</dialog>
<dialog id="lightbox-dialog" aria-label="${t('截图预览', 'Screenshot preview')}">
  <div class="lightbox-head"><span></span><button aria-label="${t('关闭预览','Close preview')}">${icon('x',20)}</button></div>
  <div class="zoom-frame"><img alt=""></div>
</dialog>
</body>
</html>`
}
