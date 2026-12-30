import { interoperability, community, questions } from './website-information.mjs'

export function home({ t, icon, base, release, repo }) {
  const more = (href, label) => `<a class="more" href="${href}">${label} ${icon('arrow',16)}</a>`
  const image = (file, title, priority = false) => {
    const source = `${base}assets/screenshots/${file}.png?v=${release.tag_name.slice(1)}`
    const browser = file === 'lan-share-directory'
    return `<a class="shot" href="${source}" data-zoom>
      <img src="${source}" alt="${title}" width="${browser ? 1440 : 2340}" height="${browser ? 900 : 1560}" ${priority ? 'fetchpriority="high"' : 'loading="lazy"'}>
      <span>${icon('expand',17)}</span></a>`
  }

  const gallery = [
    ['chat-dark', 'moon', t('深色聊天','Dark chat'), t('从会话里直接查找群文件，按类型筛选图片和附件。','Find group files and filter images and attachments without leaving the conversation.')],
    ['chat-light','sun', t('浅色聊天','Light chat'), t('六套配色，两种消息布局。用 Ctrl + K 查找联系人、群和聊天记录。','Choose from six themes and two layouts. Search people, groups and messages with Ctrl + K.')],
    ['contacts-dark','users',t('联系人','Contacts'),t('自动发现同事，查看在线状态、通讯协议和待确认的群邀请。','See who is online, which protocol they use and who has invited you to a group.')],
    ['transfers-dark','arrow-down-up',t('传输中心','Transfers'),t('跟踪文件与文件夹的收发进度，中断后可以续传。','Track files and folders in both directions and resume interrupted transfers.')],
    ['shares-dark','folder-open',t('文件共享','Sharing'),t('把文件夹变成局域网链接，手机扫码就能打开。','Turn a folder into a LAN link that a phone can open with a scan.')],
    ['robot-cards','bot',t('群机器人','Group bots'),t('通过 Webhook 将构建结果和监控告警送到团队群聊。','Bring build reports and monitoring alerts into a group over a webhook.')]
  ]
  const capabilities = [
    ['messages-square', t('消息与通话','Messaging and calls'), 'docs/#chat-and-calls',
      t('单聊、群聊、引用回复和草稿提醒，配有 79 枚 Noto 彩色表情。需要当面讨论时，直接发起语音或视频通话。','Message people and groups, quote a reply, save drafts and use 79 Noto emoji. Switch to a voice or video call from the chat.')],
    ['arrow-down-up',t('大文件直传','Direct transfers'),'docs/#quick-start',
      t('文件和嵌套目录直接送到对方电脑，支持断点续传、自定义接收目录和 SHA-256 完整性校验。','Send files and nested folders straight to a colleague. Resume after an interruption, set a destination folder and verify files with SHA-256.')],
    ['lock',t('本地存储与应用锁','Local storage and app lock'),'docs/security/',
      t('GoIM 设备间使用双向 TLS 加密。密钥和历史记录留在本机，支持 Windows Hello、Touch ID 和清除本机数据。','GoIM peers use mutual TLS. Keys and history stay on your device. Lock the app with Windows Hello or Touch ID, or erase local data.')]
  ]
  const workflows = [
    ['lan-share-directory','globe',t('用浏览器共享文件','Browser sharing'),'docs/#file-sharing',
      t('共享一个文件夹，同事打开链接或扫码就能按目录浏览和下载。启用设备分享主页后，也可以从浏览器拖入文件上传。','Share a folder by link or QR code. Teammates can browse and download its contents. Enable the device page for drag-and-drop uploads.')],
    ['localsend','arrow-down-up',t('用 LocalSend 和手机互传','LocalSend for phones'),'docs/#file-sharing',
      t('在「设置 → 网络与互通」里开启 LocalSend，即可与同一网络下的手机、平板和电脑互传文件、文件夹和文字。','Turn on LocalSend in network settings to exchange files, folders and text with phones, tablets and computers on the same network.')],
    ['robot-cards','bot',t('群机器人与通知','Group webhooks'),'docs/robots/',
      t('每个群可接入 20 个机器人。通过本地 Webhook 发送文本、Markdown、链接和卡片，支持 HMAC-SHA256 签名与请求去重。','Connect up to 20 bots per group. Send text, Markdown, links and cards over a local webhook with HMAC-SHA256 signing and deduplication.')],
    ['print-sharing','printer',t('共享打印与截图','Printing and capture'),'docs/#print-sharing',
      t('共享本机打印机，远端同事可以选择纸张、色彩和双面设置。按 Alt + A 截图，集成 Shotlet 的平台还可标注、滚动截图、OCR 和录屏。','Share a printer and let teammates select paper, color and duplex options. Use Alt + A for screenshots. Shotlet adds annotation, scrolling capture, OCR and recording on supported platforms.')],
    ['settings-network','network',t('跨网段与远程协助','Routed networks and remote help'),'docs/networking/',
      t('跨网段时通过私有 IP 范围、内网 DNS-SD 或指定地址发现同事。经对方授权后，发起点对点远程桌面协助。','Find peers across subnets with private IP ranges, internal DNS-SD or a direct address. Start a remote desktop session with their permission.')],
    ['update-mirror','refresh',t('内网离线更新','Offline updates'),'docs/updates/',
      t('管理员导入官方离线包，其他设备自动发现更新源，分批下载并校验 Ed25519 签名和 SHA-256 摘要。','Import the official offline bundle on an admin machine. Peers discover the mirror, stagger downloads and check the Ed25519 signature and SHA-256 digest.')]
  ]
  const steps = [
    [t('下载并打开','Open GoIM'), t('在两台电脑上启动 GoIM，首次运行会在本地生成身份，无需注册。','Start GoIM on two computers. Each creates its own local identity on first launch.'), 'download/'],
    [t('找到同事','Find a teammate'), t('同网段设备会自动出现在联系人里。跨网段时，可以手动输入对方 IP。','Peers on the same subnet appear automatically. For another subnet, enter a reachable IP.'), 'docs/networking/'],
    [t('开始协作','Start a conversation'), t('选中联系人发一条消息，或把要传的文件直接拖进聊天窗口。','Choose a contact and send a message or drag a file into the conversation.'), 'docs/#quick-start']
  ]

  return `
  <section class="hero" aria-labelledby="hero-heading">
    <div class="sky" aria-hidden="true"></div>
    <div class="wrap pitch">
      <a class="announcement" href="changelog/"><i></i><span data-release-tag>GoIM ${release.tag_name}</span> ${t('已发布','is here')} ${icon('next',13)}</a>
      <h1 id="hero-heading">${t('无需服务器的','LAN messaging,')}<br><span>${t('局域网即时通讯','without a server.')}</span></h1>
      <p>${t('打开 GoIM 即可发现同事，无需注册账号。<br>支持加密聊天、音视频通话和大文件直传。','Open GoIM to find nearby teammates. Chat securely, make calls and transfer large files on your own network.')}</p>
      <div class="actions">
        <a class="btn primary" id="download" href="download/">${icon('download',18)}<span>${t('免费下载 GoIM','Download GoIM')}</span></a>
        <a class="btn" href="docs/">${icon('book',17)}${t('阅读文档','Read the docs')}</a>
      </div>
    </div>
    <div id="interface" data-tabs>
      <div class="showcase">
        <div class="screen">
          ${gallery.map(([file,,title],i) => `<div data-panel${i ? '' : ' id="screen-chat-dark"'}>${image(file, 'GoIM · ' + title, !i)}</div>`).join('')}
        </div>
        <div class="tour-controls">
          <div class="switches" aria-label="${t('切换产品截图','Product screenshots')}">
            ${gallery.map(([,glyph,title,desc]) => `<button data-caption="${desc}">${icon(glyph,16)}${title}</button>`).join('')}
          </div>
          <p class="caption" aria-live="polite">${gallery[0][3]}</p>
        </div>
      </div>
    </div>
  </section>

  <div class="wrap systems">
    <span>${t('原生支持','Native on')}</span>
    <a href="download/#windows">${icon('windows',21)} Windows</a>
    <a href="download/#macos">${icon('macos',23)} macOS</a>
    <a href="download/#linux">${icon('terminal',21)} Linux</a>
    <a href="docs/install/#linux">${t('银河麒麟','Kylin')}</a>
    <a href="docs/install/#linux">${t('统信 UOS','UnionTech UOS')}</a>
  </div>

  <section class="wrap block" id="features">
    <div class="eyebrow">${t('产品功能','Features')}</div>
    <h2>${t('在同一个网络，就能一起工作','One network for everyday work')}</h2>
    <div class="columns">
      ${capabilities.map(([glyph,title,href,desc]) => `<a href="${href}">${icon(glyph,24)}<h3>${title} ${icon('arrow',16)}</h3><p>${desc}</p></a>`).join('')}
    </div>
    <div class="workflow-track" id="workflows" data-tabs>
      <div class="workflows">
        <div class="switches" aria-label="${t('更多办公功能','More tools')}">
          ${workflows.map(([file,glyph,title,,desc]) => `<button aria-label="${title}" aria-describedby="detail-${file}">${icon(glyph,19)}<strong>${title}</strong>${icon('next',15)}<span id="detail-${file}">${desc}</span></button>`).join('')}
        </div>
        ${workflows.map(([file,,title,href,desc]) => `<div data-panel id="screen-${file}">
          <noscript><h3>${title}</h3><p>${desc}</p></noscript>
          ${image(file,title)}${more(href,t('查看使用说明','Read the guide'))}
        </div>`).join('')}
      </div>
    </div>
  </section>
  ${interoperability(t,more)}
  <section class="wrap block" id="start">
    <div class="eyebrow">${t('快速开始','Quick start')}</div>
    <h2>${t('三步发出第一条消息','Your first message in three steps')}</h2>
    <div class="columns steps">
      ${steps.map(([title,desc,href],i) => `<a href="${href}"><b>0${i + 1}</b><h3>${title} ${icon('arrow',16)}</h3><p>${desc}</p></a>`).join('')}
    </div>
  </section>
  ${community(t,icon)}
  ${questions(t,icon)}
  <section class="outro">
    <div class="wrap">
      <h2>${t('让沟通留在内网','Keep conversations local')}</h2>
      <p>${t('GoIM 是用 Go 和 Viva 构建的开源桌面通讯工具。','GoIM is an open-source desktop messenger built with Go and Viva.')}</p>
      <div class="actions"><a class="btn primary" href="download/">${icon('download')}${t('下载 GoIM','Download GoIM')}</a>
      <a class="btn" href="${repo}">${icon('github')} GitHub ${icon('launch',15)}</a></div>
    </div>
  </section>`
}
