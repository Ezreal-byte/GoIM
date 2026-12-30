export function interoperability(t, more) {
  const clients = [
    [t('内网通','Neiwangtong'), '3.4.3055', 'UDP 9011–9012 / TCP 9013',
      t('与 Windows 原版双向互通，支持单聊与群聊、84 个内置表情映射、图片、撤回、离线补投和头像同步。单聊普通文件已实测超过 4 GiB，群聊单文件仍需小于 4 GiB。','Exchange messages, images, avatars and 84 mapped emoji with the original Windows client. Recall messages or deliver them offline. Direct transfers have been tested above 4 GiB. Group files must stay under 4 GiB.'),
      t('分批传输目录，保留修改时间','Batched folders with original timestamps')],
    [t('飞秋 2013','FeiQ 2013'),'3.0.0.2','UDP / TCP 2425',
      t('支持双向中文消息、80 多种表情、窗口抖动、内联图片和基础群消息。可传输嵌套文件夹、同步拒收状态，并支持跨网段单播保活。','Exchange Chinese text, 80+ emoji, nudges, inline images, basic group messages and nested folders. Declines are synchronized and unicast keeps peers connected across subnets.'),
      t('扩展头协商与 LZW 图片','Extended headers and LZW images')],
    ['IP Messenger','5.9.1','UDP / TCP 2425',
      t('飞鸽已通过 12 项原版自动验收，覆盖自动发现、双向中文聊天、普通文件收发、中断恢复与离线文字补投。','Twelve automated checks with the original client cover discovery, Chinese messages, files in both directions, interrupted transfers and offline messages.'),
      t('引用回复转为文本前缀','Plain-text quote prefixes')],
    ['LocalSend','v2.2','UDP / TCP 53317',
      t('在「设置 → 网络与互通」中开启 LocalSend，即可与 Android、iOS、macOS、Windows 和 Linux 设备双向传送文件、文件夹与文本。','Enable LocalSend in network settings to exchange files, folders and text with Android, iOS, macOS, Windows and Linux devices.'),
      t('按文件选择接收，支持 PIN','File selection and PIN protection'), 'docs/#file-sharing'],
    [t('麒麟与统信','Kylin & UOS'),'Kylin V10 / UOS V20','x64 / ARM64',
      t('提供 xz 压缩的 DEB 安装包和免安装 tar.gz，兼容 Debian 10 / GLIBC 2.28 基线，离线环境可用内置文件选择器。','Choose an xz-compressed DEB or a portable tar.gz. Packages target Debian 10 and GLIBC 2.28, with a built-in file picker for offline use.'),
      'X11 / XWayland · GStreamer', 'docs/install/#linux']
  ]
  return `<section class="band" id="interop" data-tabs>
    <div class="wrap block">
      <div class="eyebrow">${t('兼容与迁移','Interoperability')}</div>
      <h2>${t('同事用旧客户端，也能联系上','Keep in touch across clients')}</h2>
      <div class="switches" aria-label="${t('选择客户端或平台','Client or platform')}">
        ${clients.map(([label]) => `<button>${label}</button>`).join('')}
      </div>
      ${clients.map(([name,version,ports,body,note,href = 'compatibility/#clients'],i) => `<div data-panel>
        <div><h3>${name}</h3><p>${body}</p>${more(href,t('查看兼容说明','View compatibility details'))}</div>
        <dl><div><dt>${t('版本','Version')}</dt><dd>${version}</dd></div>
        <div><dt>${i === 4 ? t('架构','CPU') : t('默认端口','Default ports')}</dt><dd>${ports}</dd></div>
        <div><dt>${t('支持','Support')}</dt><dd>${note}</dd></div></dl>
      </div>`).join('')}
    </div>
  </section>`
}

// One post per excerpt. Keep requests distinct from reports of real use.
export function community(t, icon) {
  const topic = 'https://linux.do/t/topic/3224616'
  const groups = [
    [t('使用体验','In use'), [
      [30, '真要早睡了', t('好用的，我们公司用的不知道什么远古版本的feiQ，这下总算不用老界面了', 'Works great. Our company uses an ancient version of FeiQ and I can finally leave that old interface behind.')],
      [24, 'ZgDaniel', t('谢谢佬分享，一直在蹲支持麒麟系统的工具，解决了不少麻烦', 'Thanks for sharing. I’ve been waiting for a tool that supports Kylin. It’s solved a lot of headaches.')],
      [43, 'GPLer', t('GoIM 0.2.5 在 macOS 上可以正常启动了，修复很快', 'GoIM 0.2.5 starts normally on macOS now. That was a fast fix.')]
    ]],
    [t('社区短评','First impressions'), [
      [20, 'liansishen', t('反手一个star，感觉平时工作会用得上', 'Starred it right away. I think I’ll use this in my day-to-day work.')],
      [2, 'jenkinsj', t('真是太好用了，不用到处去找这种替代工具了，直接mark。', 'So handy. I can stop hunting for a replacement. Bookmarked.')],
      [11, 'WXY2025', t('佬，非常不错私有化市场还是很大的。', 'Great work. There’s a big market for on-premises tools.')]
    ]],
    [t('功能建议','Requests'), [
      [9, 'Deepsea123', t('考虑集成远程协助功能么，就是懒，不想动', 'Would you consider integrating remote assistance? I’m just too lazy to get up.')],
      [4, 'shen1e', t('急需和内网通交互，调用 api 用来做通知机器人', 'I need to interact with Neiwangtong and call an API to build a notification bot.')],
      [44, 'mozilla', t('期待导入聊天记录功能，数据是存量用户迁移的重大障碍', 'Looking forward to chat history imports. Moving data is a major hurdle for existing users.')]
    ]]
  ]
  return `<section class="wrap" id="community" data-tabs>
    <a class="eyebrow" href="${topic}" target="_blank" rel="noopener noreferrer">LINUX DO ${icon('launch',14)}</a>
    <div class="community-head">
      <h2>${t('来自社区的声音','From the community')}</h2>
      <div class="switches" aria-label="${t('切换社区反馈','Community comments')}">
        ${groups.map(([name]) => `<button>${name}</button>`).join('')}
      </div>
    </div>
    ${groups.map(([label,comments]) => `<div class="comments" data-panel>
      <h3>${label}</h3>
      ${comments.map(([post,name,quote]) => `<figure>
        <blockquote cite="${topic}/${post}">${quote}</blockquote>
        <figcaption><a href="${topic}/${post}" target="_blank" rel="noopener noreferrer">
          <b>${name}</b><span>LINUX DO · #${post} ${icon('launch',13)}</span>
        </a></figcaption>
      </figure>`).join('')}
    </div>`).join('')}
    <p>${t('节选自 GoIM 开源讨论帖','Translated excerpts from the GoIM discussion')} · <a href="${topic}" target="_blank" rel="noopener noreferrer">${t('查看全部回复','Read all replies')} ${icon('arrow',14)}</a></p>
  </section>`
}

export function questions(t,icon) {
  const items = [
    ['nwt', t('能和内网通、飞秋、飞鸽一起用吗？','Can I talk to people using older LAN clients?'),
      t('可以。GoIM 按对方客户端选择协议，支持内网通 3.4.3055、飞秋 2013 和飞鸽 5.9.1。要只使用原生协议，可在设置中关闭兼容，或用 <code>--no-compatibility</code> 启动。','Yes. GoIM selects the peer’s protocol for Neiwangtong 3.4.3055, FeiQ 2013 and IP Messenger 5.9.1. To use only native GoIM, turn compatibility off or start with <code>--no-compatibility</code>.'), 'compatibility/#clients'],
    ['kylin', t('支持银河麒麟和统信 UOS 吗？','Does GoIM support Kylin and UOS?'),
      t('两个系统都可以使用 Linux 兼容包。用 <code>uname -m</code> 查看架构，x86_64 选 x64，aarch64 选 ARM64。','Both use the Linux packages. Run <code>uname -m</code> and select x64 for x86_64 or ARM64 for aarch64.'), 'docs/install/#linux'],
    ['linux-requirements', t('Linux 桌面和视频播放需要哪些依赖？','What does Linux need for desktop use and video?'),
      t('桌面需要 X11 或 XWayland 会话以及 XKB、Vulkan 和 ALSA 等运行库。聊天视频播放依赖系统 GStreamer 1.10+ 插件。','Use X11 or XWayland with XKB, Vulkan and ALSA. Inline video playback uses GStreamer 1.10+ plugins.'), 'docs/install/#linux'],
    ['discovery', t('跨网段或组播受限时，怎么找到同事？','What if multicast is blocked or peers are on another subnet?'),
      t('确保双方网络可达，在「设置 → 网络与互通」里添加私有 IP 范围或 CIDR，也可以配置内网 DNS 的 <code>_goim._tcp</code> SRV 记录，或手动按 IP 连接。','Check that the networks can reach each other. Add a private IP range or CIDR, publish a <code>_goim._tcp</code> DNS SRV record or connect by IP.'), 'docs/networking/'],
    ['ipmsg',t('飞鸽和飞秋能收发哪些内容？','What can I send to IP Messenger and FeiQ?'),
      t('与飞鸽 5.9.1、飞秋 2013 均可双向收发中文消息和文件。引用回复发给旧客户端时，正文前会附上引用人和原文摘要。','Exchange Chinese messages and files in both directions with IP Messenger 5.9.1 and FeiQ 2013. Replies to older clients include the quoted author and a plain-text excerpt.'),'compatibility/#notes'],
    ['browser',t('手机或没装客户端的电脑怎么收发文件？','Can someone without GoIM send or receive files?'),
      t('在「文件共享」生成短链接或二维码。对方可用浏览器下载，启用设备分享主页后也能上传。手机还可以使用 LocalSend。','Share a link or QR code for browser downloads. The device page also supports uploads. Phones can use LocalSend directly.'),'docs/#file-sharing'],
    ['offline',t('没有互联网，还能聊天和更新吗？','Can we chat and update without internet access?'),
      t('可以。设备只需在内网互通。管理员可导入官方离线包，将自己的电脑设为局域网更新源，供其他设备验证签名后升级。','Yes. Devices only need to reach each other locally. An administrator can import official offline packages and serve signed updates on the LAN.'),'docs/updates/'],
    ['history',t('聊天记录和身份密钥存在哪里？','Where are chat history and identity keys stored?'),
      t('记录和密钥保存在各自电脑的用户数据目录。在会话里搜索历史消息，在「传输」里查看进度，也可在设置里锁定或清除本机数据。','Each computer stores its keys and history locally. Search within conversations, see progress in Transfers and lock or clear local data in settings.'),'docs/security/']
  ]
  return `<section class="wrap block faq" id="compatibility">
    <h2>${t('常见问题','FAQ')}</h2>
    <div>${items.map(([id,q,a,href]) => `<details id="${id}">
      <summary>${q}${icon('chevron-down')}</summary><p>${a} <a href="${href}">${t('查看详情','Details')} ${icon('arrow',14)}</a></p>
    </details>`).join('')}</div>
  </section>`
}
