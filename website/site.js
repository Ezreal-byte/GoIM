const root = document.documentElement
const en = root.lang === 'en'
const find = (selector, scope = document) => scope.querySelector(selector)
const all = (selector, scope = document) => Array.from(scope.querySelectorAll(selector))
root.classList.add('js')

const clamp = value => Math.max(0, Math.min(1, value))
const smooth = value => value * value * (3 - 2 * value)
const motion = matchMedia('(prefers-reduced-motion: no-preference)')

// Both tours use document scrolling. The sticky stage only lasts for the
// extra height below it. No wheel cancellation, forced stops or scroll locks.
function pinTour(track, stage, count, update, prepare) {
  const gallery = track.id === 'interface'
  let pin, travel, distance, current, target, lastTime
  let frame = 0
  function tick(time) {
    frame = 0
    const offset = pin - track.getBoundingClientRect().top
    const next = Math.max(0, Math.min(travel, offset))
    if (gallery) stage.style.setProperty('--enter', smooth(clamp(-offset / 400)))
    if (distance === undefined || Math.abs(distance - next) > 1) {
      distance = next
      target = (count - 1) * distance / travel
    }
    if (target === current) return
    // Smooth stepped mouse wheels while keeping the resting radius tied to
    // the actual scroll position. Large navigation jumps go straight there.
    const delta = target - current
    if (gallery && Math.abs(delta) < 1.25 && Math.abs(delta) > .001) {
      const dt = Math.max(1, Math.min(40, time - lastTime))
      current += delta * (1 - Math.exp(-dt / 55))
      frame = requestAnimationFrame(tick)
    } else {
      current = target
    }
    lastTime = time
    stage.style.setProperty('--progress', current / (count - 1))
    update(current)
  }
  function schedule() {
    if (!frame) {
      lastTime = performance.now() - 16
      frame = requestAnimationFrame(tick)
    }
  }
  function layout() {
    cancelAnimationFrame(frame)
    frame = 0
    window.removeEventListener('scroll', schedule)
    const bar = find('.mast').offsetHeight
    const room = window.innerHeight - bar
    const enabled = motion.matches && room >= 470
    track.classList.toggle('follow-scroll', enabled)
    travel = 0
    prepare(room)
    if (!enabled || stage.offsetHeight > room - 8) {
      track.classList.remove('follow-scroll')
      if (current !== undefined) update(Math.round(current))
      return
    }
    const mobile = stage.clientWidth < 700
    const interval = gallery ? (mobile ? .43 : .60) : (mobile ? .33 : .40)
    travel = Math.round(Math.min(610, Math.max(225, window.innerHeight * interval))) * (count - 1)
    pin = bar + (room - stage.offsetHeight) / 2
    track.style.setProperty('--travel', travel + 'px')
    track.style.setProperty('--pin', pin + 'px')
    current = distance = undefined
    tick(performance.now())
    window.addEventListener('scroll', schedule, { passive: true })
  }
  window.addEventListener('resize', layout)
  motion.addEventListener('change', layout)
  document.fonts.ready.then(layout)
  layout()

  // While pinned, align the scroll position with a clicked tab without
  // moving the visible stage. The next wheel input continues from that tab.
  return (index, bookmark = false) => {
    if (!travel) {
      if (bookmark) track.scrollIntoView({ block: 'center' })
      return
    }
    const offset = pin - track.getBoundingClientRect().top
    current = target = index
    const destination = travel * index / (count - 1)
    stage.style.setProperty('--progress', index / (count - 1))
    if (bookmark || (offset >= -1 && offset <= travel + 1)) {
      distance = destination
      window.scrollBy({ top: destination - offset, behavior: 'instant' })
    }
  }
}

function workflowTour(track, buttons, select) {
  const stage = find('.workflows', track)
  const descriptions = buttons.map(button => find('span', button))
  const seek = pinTour(track, stage, buttons.length, value => select(Math.round(value)), () => {
    // Give every expanded item the same space to avoid moving the screenshot.
    stage.style.removeProperty('--detail')
    const height = Math.max(...descriptions.map(text => text.scrollHeight))
    stage.style.setProperty('--detail', height + 'px')
  })
  return (index, bookmark) => {
    select(index)
    seek(index, bookmark)
  }
}

function galleryTour(track, panels, select, active) {
  const stage = find('.showcase', track)
  const screen = find('.screen', stage)
  const controls = find('.tour-controls', stage)
  const order = panels.map((_, i) => i)
  if (root.dataset.theme === 'light') order.splice(0, 2, 1, 0)
  let base, cover, animation

  function clearLayers() {
    base?.classList.remove('underlay')
    cover?.classList.remove('wipe')
    base = cover = null
  }
  function layers(bottom, top) {
    if (base !== panels[bottom] || cover !== panels[top]) {
      clearLayers()
      base = panels[bottom]
      cover = panels[top]
      base.classList.add('underlay')
      cover.classList.add('wipe')
    }
  }
  function stop() {
    animation?.cancel()
    animation = null
    clearLayers()
  }
  function render(value) {
    if (animation) stop()
    const i = Math.floor(value)
    const amount = clamp((value - i - .2) / .6)
    select(order[amount >= .5 ? i + 1 : i])
    if (amount === 0 || amount === 1) return clearLayers()
    layers(order[i], order[i + 1])
    cover.style.setProperty('--radius', (145 * smooth(amount)).toFixed(3) + '%')
  }
  const seek = pinTour(track, stage, panels.length, render, room => {
    const width = stage.clientWidth
    const rest = Math.min(width, Math.max(300, (room - controls.offsetHeight - 58) * 1.5))
    stage.style.setProperty('--rest', rest + 'px')
    stage.style.setProperty('--growth', width / rest - 1)
    stage.style.setProperty('--height', screen.offsetHeight + 'px')
  })
  function choose(index, bookmark = false) {
    const previous = active()
    stop()
    select(index)
    seek(order.indexOf(index), bookmark)
    if (previous === index || bookmark || !motion.matches || !screen.animate) return
    const reverse = order.indexOf(index) < order.indexOf(previous)
    layers(reverse ? index : previous, reverse ? previous : index)
    const circle = radius => `circle(${radius}% at 95% 2%)`
    cover.style.setProperty('--radius', reverse ? '0%' : '145%')
    animation = cover.animate(
      [{ clipPath: circle(0) }, { clipPath: circle(145) }],
      { duration: 610, easing: 'ease-in-out', direction: reverse ? 'reverse' : 'normal' }
    )
    animation.onfinish = stop
  }
  screen.addEventListener('click', event => {
    // The visible circle may still cover less than the active link.
    if (event.target === screen) find('a', panels[active()]).click()
  })
  let start
  screen.addEventListener('touchstart', event => {
    start = event.touches.length === 1 ? event.touches[0] : null
  }, { passive: true })
  screen.addEventListener('touchend', event => {
    if (!start) return
    const dx = event.changedTouches[0].clientX - start.clientX
    const dy = event.changedTouches[0].clientY - start.clientY
    if (Math.abs(dx) > 55 && Math.abs(dx) > 2 * Math.abs(dy)) {
      choose((active() - Math.sign(dx) + panels.length) % panels.length)
    }
    start = null
  })
  function theme(light) {
    const first = Number(light)
    if (order[0] !== first) {
      order.splice(0, 2, first, 1 - first)
      if (active() <= 1) choose(first)
    }
    for (const img of all('img', screen).slice(2)) {
      const source = img.getAttribute('src').replace(/-(dark|light)\.png/, light ? '-light.png' : '-dark.png')
      if (source !== img.getAttribute('src')) {
        img.src = source
        img.closest('a').href = source
      }
    }
  }
  return { choose, theme }
}

// The controls work independently of scrolling and support keyboard access.
function createTabs(group) {
  const list = find('.switches', group)
  const buttons = all('button', list)
  const panels = all('[data-panel]', group)
  const caption = find('.caption', group)
  const vertical = group.id === 'workflows'
  list.setAttribute('role', 'tablist')
  if (vertical) list.setAttribute('aria-orientation', 'vertical')
  let selected = -1
  function select(index) {
    if (selected === index) return
    selected = index
    buttons.forEach((button, i) => {
      const active = i === selected
      button.tabIndex = active ? 0 : -1
      button.setAttribute('aria-selected', String(active))
      panels[i].hidden = !active
      panels[i].inert = !active
    })
    if (caption) caption.textContent = buttons[selected].dataset.caption
  }
  let choose = select
  buttons.forEach((button, i) => {
    const panel = panels[i]
    button.id = `${group.id}-tab-${i}`
    panel.id ||= `${group.id}-panel-${i}`
    button.setAttribute('role', 'tab')
    button.setAttribute('aria-controls', panel.id)
    panel.setAttribute('role', 'tabpanel')
    panel.setAttribute('aria-labelledby', button.id)
    button.addEventListener('click', () => choose(i))
  })
  list.addEventListener('keydown', event => {
    const shortcuts = { ArrowLeft: selected - 1, ArrowRight: selected + 1, Home: 0, End: buttons.length - 1 }
    if (vertical) Object.assign(shortcuts, { ArrowUp: selected - 1, ArrowDown: selected + 1 })
    if (!Object.hasOwn(shortcuts, event.key)) return
    event.preventDefault()
    const index = (shortcuts[event.key] + buttons.length) % buttons.length
    choose(index)
    buttons[index].focus({ preventScroll: true })
  })
  select(Number(group.id === 'interface' && root.dataset.theme === 'light'))
  if (group.id === 'interface') {
    const gallery = galleryTour(group, panels, select, () => selected)
    choose = gallery.choose
    return gallery
  }
  if (vertical) choose = workflowTour(group, buttons, select)
  return { choose }
}
const tabs = new Map(all('[data-tabs]').map(group => [group.id, createTabs(group)]))
const theme = find('.theme')
function applyTheme() {
  const light = root.dataset.theme === 'light'
  theme.setAttribute('aria-pressed', String(light))
  find('meta[name="theme-color"]').content = light ? '#ffffff' : '#08090c'
  tabs.get('interface')?.theme(light)
}
applyTheme()
theme.addEventListener('click', () => {
  root.dataset.theme = root.dataset.theme === 'light' ? 'dark' : 'light'
  try { localStorage.setItem('goim-theme', root.dataset.theme) } catch {}
  applyTheme()
})

const menus = all('.mast details')
document.addEventListener('click', event => {
  for (const menu of menus) {
    if (!menu.contains(event.target) || event.target.closest('a')) menu.open = false
  }
})
document.addEventListener('keydown', event => {
  if (event.key !== 'Escape') return
  for (const menu of menus) {
    if (!menu.open) continue
    menu.open = false
    find('summary', menu).focus()
  }
})

const search = find('#search-dialog')
const viewer = find('#lightbox-dialog')
for (const dialog of [search, viewer]) {
  find('button', dialog).addEventListener('click', () => dialog.close())
  dialog.addEventListener('click', event => {
    if (event.target === dialog || event.target.closest('a')) dialog.close()
  })
}
const input = find('input', search)
const results = all('li', search).map(item => ({
  item, link: find('a', item),
  text: (item.textContent + ' ' + item.dataset.keywords).toLowerCase()
}))
function filterResults() {
  const words = input.value.trim().toLowerCase().split(/\s+/)
  for (const { item, text } of results) item.hidden = !words.every(word => text.includes(word))
  find('.empty', search).hidden = results.some(({ item }) => !item.hidden)
  find('.results', search).scrollTop = 0
}
function openSearch() {
  if (search.open) return search.close()
  if (viewer.open) viewer.close()
  input.value = ''
  search.showModal()
  filterResults()
  input.focus()
}
find('.search-open').addEventListener('click', openSearch)
input.addEventListener('input', filterResults)
document.addEventListener('keydown', event => {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    openSearch()
  }
})
search.addEventListener('keydown', event => {
  if (event.isComposing) return
  if (event.key === 'Escape') {
    event.preventDefault()
    search.close()
    return
  }
  const links = results.filter(({ item }) => !item.hidden).map(({ link }) => link)
  const index = links.indexOf(document.activeElement)
  if (event.key === 'Enter' && document.activeElement === input) links[0]?.click()
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const next = event.key === 'ArrowDown' ? Math.min(index + 1, links.length - 1) : index - 1
    const target = links[next] || input
    target.focus()
  }
})

const frame = find('.zoom-frame')
const largeImage = find('img', viewer)
for (const shot of all('[data-zoom], .doc-figure img')) {
  const img = shot.matches('img') ? shot : find('img', shot)
  if (img === shot && !img.closest('a')) {
    const link = document.createElement('a')
    link.href = img.src
    img.replaceWith(link)
    link.append(img)
  }
  img.closest('a').addEventListener('click', event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    largeImage.src = img.src
    largeImage.alt = img.alt
    find('.lightbox-head span').textContent = img.alt
    frame.classList.remove('zoomed')
    viewer.showModal()
  })
}
frame.addEventListener('click', event => {
  const bounds = largeImage.getBoundingClientRect()
  const x = (event.clientX - bounds.left) / bounds.width
  const y = (event.clientY - bounds.top) / bounds.height
  if (frame.classList.toggle('zoomed')) {
    frame.scrollLeft = largeImage.width * x - frame.clientWidth / 2
    frame.scrollTop = largeImage.height * y - frame.clientHeight / 2
  }
})

function desktopOS() {
  const platform = navigator.userAgentData?.platform || navigator.platform || ''
  if (/Android|iPhone|iPad|iPod/i.test(navigator.userAgent)
    || (/Mac/i.test(platform) && navigator.maxTouchPoints > 1)) return ''
  if (/Win/i.test(platform)) return 'windows'
  if (/Mac/i.test(platform)) return 'macos'
  if (/Linux/i.test(platform)) return 'linux'
  return ''
}
const os = desktopOS()
const download = find('#download')
if (download && os) {
  const label = { windows: 'Windows', macos: 'macOS', linux: 'Linux' }[os]
  find('span', download).textContent = en ? 'Download for ' + label : '下载 ' + label + ' 版'
  download.hash = os
}
function followAnchor() {
  if (location.hash === '#download' && download) return location.replace(download.href)
  const target = document.getElementById(location.hash.slice(1))
  if (target?.matches('.faq details')) target.open = true
  // Previous versions linked directly to individual screenshots.
  if (target?.matches('[data-panel][id^="screen-"]')) {
    const group = target.closest('[data-tabs]')
    tabs.get(group.id).choose(all('[data-panel]', group).indexOf(target), true)
  }
  for (const link of all('.language a')) link.hash = location.hash
}
followAnchor()
window.addEventListener('hashchange', followAnchor)
// On initial navigation the browser aligns a fragment to the top, even
// when its screenshot sits in the second row of a pinned mobile layout.
if (location.hash.startsWith('#screen-')) {
  window.addEventListener('pageshow', () => {
    document.fonts.ready.then(() => requestAnimationFrame(followAnchor))
  }, { once: true })
}

if (find('.platforms')) {
  if (os) {
    const platform = document.getElementById(os)
    platform.classList.add('is-current')
    find('h2 small', platform).hidden = false
  }
  let refreshing = false
  let lastLive = 0
  async function refresh() {
    if (refreshing || document.hidden) return
    refreshing = true
    try {
      const { fetchLatestRelease, parseRelease, releaseForPage, snapshotURL } = await import('./release.mjs')
      const snapshot = fetch(snapshotURL, { cache: 'no-store', signal: AbortSignal.timeout(5000) })
        .then(response => response.ok ? response.json() : null).then(parseRelease)
      const checkLive = Date.now() - lastLive >= 300000
      if (checkLive) lastLive = Date.now()
      const [live, saved] = await Promise.allSettled([checkLive ? fetchLatestRelease() : null, snapshot])
      const badge = find('.release-version')
      const tag = find('span', badge)
      const release = releaseForPage(live.value, saved.value, tag.textContent)
      if (!release) return
      const links = all('.package-link')
      const files = links.map(link => release.assets.find(
        asset => asset.name === `GoIM_${release.tag_name.slice(1)}_${link.dataset.package}`))
      if (!files.every(Boolean)) return
      links.forEach((link, i) => { link.href = files[i].browser_download_url })
      badge.href = release.html_url
      tag.textContent = release.tag_name
    } catch {
      // Network or module unavailable. The pre-rendered links remain usable.
    } finally {
      refreshing = false
    }
  }
  refresh()
  window.addEventListener('focus', refresh)
  document.addEventListener('visibilitychange', refresh)
  window.setInterval(refresh, 60000)
}

function attachCopyButton(button, getText) {
  const label = button.textContent
  let timer
  button.addEventListener('click', async () => {
    const text = getText()
    try {
      await navigator.clipboard.writeText(text)
      button.textContent = en ? 'Copied' : '已复制'
      button.classList.add('is-copied')
    } catch {
      const code = button.closest('.code-block, .pre-wrap')?.querySelector('pre code')
      if (code) {
        const range = document.createRange()
        range.selectNodeContents(code)
        window.getSelection().removeAllRanges()
        window.getSelection().addRange(range)
      }
      button.textContent = en ? 'Selected' : '已选中'
    }
    clearTimeout(timer)
    timer = setTimeout(() => {
      button.textContent = label
      button.classList.remove('is-copied')
    }, 1800)
  })
}

for (const button of all('.code-copy')) {
  attachCopyButton(button, () => find('pre code', button.closest('.code-block')).textContent)
}

// Add floating copy buttons to standalone <pre><code> blocks outside .code-block.
for (const pre of all('.prose pre')) {
  if (pre.closest('.code-block') || !find('code', pre)) continue
  const wrap = document.createElement('div')
  wrap.className = 'pre-wrap'
  pre.replaceWith(wrap)
  wrap.append(pre)
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'code-copy'
  button.textContent = en ? 'Copy' : '复制'
  wrap.append(button)
  attachCopyButton(button, () => find('code', pre).textContent)
}

// Subtle anchor copy buttons on section headings so links are easy to share.
for (const heading of all('.prose h2[id], .prose h3[id], .compat-section h2, .changelog-body h3[id]')) {
  const id = heading.id || heading.closest('section[id]')?.id
  if (!id || find('.heading-anchor', heading)) continue
  const anchor = document.createElement('a')
  anchor.className = 'heading-anchor'
  anchor.href = '#' + id
  anchor.textContent = '#'
  anchor.setAttribute('aria-label', en ? 'Copy section link' : '复制小节链接')
  let timer
  anchor.addEventListener('click', async event => {
    event.preventDefault()
    history.replaceState(null, '', '#' + id)
    heading.scrollIntoView({ behavior: motion.matches ? 'smooth' : 'auto', block: 'start' })
    try {
      await navigator.clipboard.writeText(location.href)
      anchor.textContent = '✓'
      clearTimeout(timer)
      timer = setTimeout(() => { anchor.textContent = '#' }, 1400)
    } catch {}
  })
  heading.append(anchor)
}

// Smooth height animation for FAQ <details> accordions.
for (const item of all('.faq details')) {
  const summary = find('summary', item)
  let anim
  summary.addEventListener('click', event => {
    if (!motion.matches || !item.animate) return
    event.preventDefault()
    anim?.cancel()
    const startH = item.offsetHeight
    if (item.open) {
      const endH = summary.offsetHeight
      anim = item.animate(
        [{ height: startH + 'px' }, { height: endH + 'px' }],
        { duration: 220, easing: 'cubic-bezier(.16, 1, .3, 1)' }
      )
      anim.onfinish = () => {
        item.open = false
        anim = null
      }
    } else {
      item.open = true
      const endH = item.offsetHeight
      anim = item.animate(
        [{ height: startH + 'px' }, { height: endH + 'px' }],
        { duration: 240, easing: 'cubic-bezier(.16, 1, .3, 1)' }
      )
      anim.onfinish = () => { anim = null }
    }
  })
}

// Quick version filter on Changelog sidebar.
const changelogFilter = find('.changelog-filter input')
if (changelogFilter) {
  const versionLinks = all('.changelog-version-link')
  const emptyNote = find('.changelog-filter-empty')
  changelogFilter.addEventListener('input', () => {
    const q = changelogFilter.value.trim().toLowerCase()
    let visible = 0
    for (const link of versionLinks) {
      const match = !q || link.textContent.toLowerCase().includes(q)
      link.hidden = !match
      if (match) visible++
    }
    if (emptyNote) emptyNote.hidden = visible > 0
  })
  changelogFilter.addEventListener('keydown', event => {
    if (event.key === 'Enter') {
      const first = versionLinks.find(link => !link.hidden)
      if (first) first.click()
    } else if (event.key === 'Escape') {
      changelogFilter.value = ''
      changelogFilter.dispatchEvent(new Event('input'))
      changelogFilter.blur()
    }
  })
}

// Keep the same table data on small screens, with column headings next to each value.
for (const table of all('.compat-section table')) {
  const headings = all('thead th', table)
  for (const cell of all('tbody td', table)) {
    cell.dataset.label = headings[cell.cellIndex].textContent
  }
}

// Scroll-aware header shadow, reading progress bar, and back-to-top button.
const mast = find('.mast')
const progressWrap = find('.read-progress')
const progressFill = progressWrap ? find('span', progressWrap) : null
const backTop = find('.back-top')
if (backTop) {
  backTop.hidden = false
  backTop.addEventListener('click', () => {
    window.scrollTo({ top: 0, behavior: motion.matches ? 'smooth' : 'auto' })
  })
}
{
  let uiPending = false
  function updateChrome() {
    uiPending = false
    const y = window.scrollY
    mast?.classList.toggle('is-scrolled', y > 10)
    backTop?.classList.toggle('is-visible', y > 480)
    if (progressFill) {
      const scrollable = root.scrollHeight - window.innerHeight
      const ratio = scrollable > 80 ? clamp(y / scrollable) : 0
      progressWrap.classList.toggle('is-active', y > 24 && scrollable > 80)
      progressFill.style.transform = `scaleX(${ratio.toFixed(4)})`
    }
  }
  function scheduleChrome() {
    if (!uiPending) {
      uiPending = true
      requestAnimationFrame(updateChrome)
    }
  }
  window.addEventListener('scroll', scheduleChrome, { passive: true })
  window.addEventListener('resize', scheduleChrome)
  window.addEventListener('load', scheduleChrome)
  updateChrome()
}

// Update the table of contents / section pills only when the active section changes.
const navigation = all('.docs-toc-list a, .changelog-version-link, .compat-pills a')
  .map(link => ({ link, target: document.getElementById(link.hash.slice(1)) }))
  .filter(entry => entry.target)
if (navigation.length) {
  const sections = all('[data-changelog-toc]')
  let active
  let activeSub
  let pending = false
  function measure() {
    pending = false
    const top = find('.mast').getBoundingClientRect().bottom + 38
    let current = navigation[0]
    for (const entry of navigation) {
      if (entry.target.getBoundingClientRect().top > top) break
      current = entry
    }
    if (window.scrollY + window.innerHeight >= root.scrollHeight - 2) current = navigation.at(-1)
    if (active !== current) {
      active = current
      for (const { link } of navigation) {
        link.classList.toggle('is-active', link === current.link)
        if (link === current.link) link.setAttribute('aria-current','location')
        else link.removeAttribute('aria-current')
      }
      for (const section of sections) section.hidden = section.dataset.changelogToc !== current.target.id
      const menu = current.link.closest('aside')
      if (menu && menu.scrollHeight > menu.clientHeight && !current.link.hidden) {
        menu.scrollTop += current.link.getBoundingClientRect().top - menu.getBoundingClientRect().top - menu.clientHeight / 2
      }
    }
    // Also highlight the active subsection inside the current changelog release TOC.
    if (sections.length && active) {
      const toc = sections.find(s => !s.hidden)
      if (toc) {
        const subLinks = all('.changelog-toc-list a', toc)
          .map(link => ({ link, target: document.getElementById(link.hash.slice(1)) }))
          .filter(entry => entry.target)
        if (subLinks.length) {
          let sub = subLinks[0]
          for (const entry of subLinks) {
            if (entry.target.getBoundingClientRect().top > top + 20) break
            sub = entry
          }
          if (activeSub !== sub.link) {
            activeSub = sub.link
            for (const { link } of subLinks) link.classList.toggle('is-active', link === sub.link)
          }
        }
      }
    }
  }
  function schedule() {
    if (!pending) requestAnimationFrame(measure)
    pending = true
  }
  window.addEventListener('scroll', schedule, { passive: true })
  window.addEventListener('resize', schedule)
  window.addEventListener('load', schedule)
  schedule()
}
