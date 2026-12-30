export function download({ release, t, icon, repo }) {
  const platforms = [
    ['windows', 'Windows', 'windows', 'windows',
      t('Windows 10 / 11，安装无需管理员权限。', 'Windows 10 / 11. No administrator access required.')],
    ['macos', 'macOS', 'macos', 'darwin',
      t('macOS 13 及以上，拖入「应用程序」即可。', 'macOS 13 or later. Drag GoIM to Applications.')],
    ['linux', 'Linux', 'terminal', 'linux',
      t('Ubuntu、Debian、银河麒麟与统信 UOS，需 GLIBC 2.28+。', 'Ubuntu, Debian, Kylin and UOS with GLIBC 2.28+.')]
  ]
  const cards = platforms.map(([id, name, glyph, platform, note]) => {
    const packages = release.assets.filter(item => item.name.includes('_' + platform + '_'))
    if (id === 'macos') packages.sort((a, b) => Number(b.name.includes('arm64')) - Number(a.name.includes('arm64')))
    const rows = packages.map(({ name, browser_download_url }) => {
      const file = name.slice(name.indexOf(platform + '_'))
      const arm = file.includes('arm64')
      const cpu = id === 'macos' ? (arm ? t('Apple 芯片','Apple silicon') : 'Intel') : (arm ? 'ARM64' : 'x64')
      const type = file.slice(file.indexOf('.'))
      const label = ['.zip','.tar.gz'].includes(type) ? t('便携包','Portable') : t('安装包','Installer')
      return `<li><a class="package-link" data-package="${file}" href="${browser_download_url}"><span>${cpu}</span><small>${label}</small><code>${type}</code>${icon('download',15)}</a></li>`
    })
    return `<section class="platform" id="${id}">
      <h2>${icon(glyph,25)}${name}<small hidden>${t('当前系统','Your OS')}</small></h2>
      <p>${note}</p><ul>${rows.join('')}</ul>
    </section>`
  })
  return `<div class="wrap downloads">
    <div class="subpage-bar download-bar">
      <h1 class="sr-only">${t('下载 GoIM','Download GoIM')}</h1>
      <div class="subpage-bar-main">
        <a class="release-version" href="${release.html_url}"><i></i>${t('稳定版','Stable')} <span>${release.tag_name}</span> ${icon('launch',13)}</a>
        <span class="subpage-bar-note">${t('安装版与便携版均支持官方签名自更新','Installed and portable builds support signed in-app updates')}</span>
      </div>
      <div class="subpage-bar-links">
        <a href="../changelog/">${t('更新日志','Changelog')}</a>
        <a href="${repo}/releases/latest">SHA256SUMS ${icon('launch',13)}</a>
      </div>
    </div>
    <div class="platforms">${cards.join('')}</div>
    <aside class="download-notes">
      <div class="download-notes-head">
        <h2>${t('安装与校验','Installation and verification')}</h2>
        <nav>
          <a href="../docs/install/">${t('安装说明','Installation guide')}</a>
          <a href="../docs/updates/">${t('局域网更新源','LAN updates')}</a>
          <a href="../compatibility/">${t('兼容性矩阵','Compatibility matrix')}</a>
          <a href="../changelog/">${t('历史版本','Version history')}</a>
          <a href="${repo}/releases/latest">GitHub Releases ${icon('launch',13)}</a>
        </nav>
      </div>
      <p>${t('Linux 需要 X11 或 XWayland。运行 <code>uname -m</code> 查看架构，<code>x86_64</code> 选 x64，<code>aarch64</code> 选 ARM64。','Linux requires X11 or XWayland. Run <code>uname -m</code> and choose x64 for <code>x86_64</code> or ARM64 for <code>aarch64</code>.')}
      <a href="../docs/install/#linux">${t('麒麟、统信与 Linux 运行条件','Kylin, UOS and Linux requirements')}</a></p>
    </aside>
  </div>`
}
