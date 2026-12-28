(() => {
  const form = document.getElementById('batch-download');
  const directory = form?.closest('.directory');
  if (!form || !directory) return;

  const all = document.getElementById('select-all');
  const button = form.querySelector('button[type="submit"]');
  const label = document.getElementById('download-label');
  const list = directory.querySelector('.entries');
  const searchInput = document.getElementById('share-search');
  const searchClear = document.getElementById('share-search-clear');
  const filterCount = document.getElementById('share-filter-count');
  const emptyFilter = document.getElementById('share-empty-filter');
  const sortSelect = document.getElementById('share-sort-select');
  const sortButtons = Array.from(directory.querySelectorAll('.sort-btn[data-sort]'));

  const rows = list ? Array.from(list.children).map((el, index) => ({
    el,
    index,
    name: (el.dataset.name || '').trim(),
    nameLower: (el.dataset.name || '').trim().toLowerCase(),
    type: (el.dataset.type || '').trim(),
    size: Number(el.dataset.size ?? -1),
    folder: el.dataset.folder === '1',
    checkbox: el.querySelector('input[name="item"][form="batch-download"]'),
    password: el.querySelector('.batch-password input'),
  })) : [];

  const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' });
  const storageKey = 'goim-share-view:' + location.pathname + location.search;

  let sortKey = '';
  let sortDir = 'asc';

  function saveViewState() {
    try {
      const payload = { q: searchInput ? searchInput.value : '', sortKey, sortDir };
      if (!payload.q && !payload.sortKey) sessionStorage.removeItem(storageKey);
      else sessionStorage.setItem(storageKey, JSON.stringify(payload));
    } catch (_) {}
  }

  function restoreViewState() {
    try {
      const raw = sessionStorage.getItem(storageKey);
      if (!raw) return;
      const saved = JSON.parse(raw);
      if (searchInput && typeof saved.q === 'string') searchInput.value = saved.q;
      if (saved.sortKey === 'name' || saved.sortKey === 'type' || saved.sortKey === 'size') {
        sortKey = saved.sortKey;
        sortDir = saved.sortDir === 'desc' ? 'desc' : 'asc';
      }
    } catch (_) {}
  }

  function updateSortIndicators() {
    for (const btn of sortButtons) {
      const indicator = btn.querySelector('.sort-indicator');
      if (btn.dataset.sort === sortKey) {
        btn.setAttribute('aria-sort', sortDir === 'desc' ? 'descending' : 'ascending');
        if (indicator) indicator.textContent = sortDir === 'desc' ? '↓' : '↑';
      } else {
        btn.setAttribute('aria-sort', 'none');
        if (indicator) indicator.textContent = '↕';
      }
    }
    if (sortSelect) {
      sortSelect.value = sortKey ? sortKey + ':' + sortDir : '';
    }
  }

  function compareRows(a, b) {
    if (!sortKey) return a.index - b.index;
    const mul = sortDir === 'desc' ? -1 : 1;
    if (sortKey === 'name') {
      if (a.folder !== b.folder) return a.folder ? -1 : 1;
      const cmp = collator.compare(a.name, b.name);
      if (cmp !== 0) return cmp * mul;
      return a.index - b.index;
    }
    if (sortKey === 'type') {
      const cmp = collator.compare(a.type, b.type);
      if (cmp !== 0) return cmp * mul;
      const byName = collator.compare(a.name, b.name);
      return byName !== 0 ? byName : a.index - b.index;
    }
    if (sortKey === 'size') {
      if (a.folder !== b.folder) return a.folder ? 1 : -1;
      if (a.size !== b.size) return (a.size < b.size ? -1 : 1) * mul;
      const byName = collator.compare(a.name, b.name);
      return byName !== 0 ? byName : a.index - b.index;
    }
    return a.index - b.index;
  }

  function applySort() {
    if (!list || rows.length === 0) return;
    const ordered = rows.slice().sort(compareRows);
    const frag = document.createDocumentFragment();
    for (const row of ordered) frag.appendChild(row.el);
    list.appendChild(frag);
    updateSortIndicators();
  }

  function applyFilter() {
    const query = searchInput ? searchInput.value.trim().toLowerCase() : '';
    if (searchClear) searchClear.hidden = query.length === 0;
    let visible = 0;
    for (const row of rows) {
      const matched = query.length === 0 || row.nameLower.includes(query);
      row.el.hidden = !matched;
      if (matched) visible++;
    }
    if (emptyFilter) emptyFilter.hidden = !(query.length > 0 && visible === 0);
    if (filterCount) {
      if (query.length > 0) {
        filterCount.textContent = '显示 ' + visible + ' / ' + rows.length + ' 项';
        filterCount.hidden = false;
      } else {
        filterCount.textContent = '';
        filterCount.hidden = true;
      }
    }
    updateSelection();
  }

  function updateSelection() {
    let visibleTotal = 0;
    let visibleChecked = 0;
    for (const row of rows) {
      const cb = row.checkbox;
      if (!cb) continue;
      const hidden = row.el.hidden;
      cb.disabled = hidden;
      const active = !hidden && cb.checked;
      if (!hidden) {
        visibleTotal++;
        if (cb.checked) visibleChecked++;
      }
      if (row.password) {
        row.password.parentElement.hidden = !active;
        row.password.disabled = !active;
        row.password.required = active;
        if (!cb.checked) row.password.value = '';
      }
    }
    if (all) {
      all.checked = visibleTotal > 0 && visibleChecked === visibleTotal;
      all.indeterminate = visibleChecked > 0 && visibleChecked < visibleTotal;
      all.disabled = visibleTotal === 0;
    }
    if (button) button.disabled = visibleChecked === 0;
    if (label) label.textContent = visibleChecked ? '下载所选（' + visibleChecked + '）' : '下载所选';
  }

  if (all) {
    all.parentElement.hidden = false;
    all.addEventListener('change', () => {
      for (const row of rows) {
        if (!row.el.hidden && row.checkbox) row.checkbox.checked = all.checked;
      }
      updateSelection();
    });
  }

  for (const btn of sortButtons) {
    btn.addEventListener('click', () => {
      const key = btn.dataset.sort;
      if (sortKey === key) {
        sortDir = sortDir === 'asc' ? 'desc' : 'asc';
      } else {
        sortKey = key;
        sortDir = key === 'size' ? 'desc' : 'asc';
      }
      applySort();
      saveViewState();
    });
  }

  if (sortSelect) {
    sortSelect.addEventListener('change', () => {
      const value = sortSelect.value;
      if (!value) {
        sortKey = '';
        sortDir = 'asc';
      } else {
        const [k, d] = value.split(':');
        sortKey = k || '';
        sortDir = d === 'desc' ? 'desc' : 'asc';
      }
      applySort();
      saveViewState();
    });
  }

  if (searchInput) {
    searchInput.addEventListener('input', () => {
      applyFilter();
      saveViewState();
    });
    searchInput.addEventListener('keydown', (event) => {
      if (event.key === 'Enter') event.preventDefault();
      if (event.key === 'Escape' && searchInput.value) {
        searchInput.value = '';
        applyFilter();
        saveViewState();
      }
    });
  }

  if (searchClear && searchInput) {
    searchClear.addEventListener('click', () => {
      searchInput.value = '';
      searchInput.focus();
      applyFilter();
      saveViewState();
    });
  }

  directory.addEventListener('change', (event) => {
    if (event.target?.matches('input[name="item"][form="batch-download"]')) {
      updateSelection();
    }
  });
  addEventListener('pageshow', () => {
    applyFilter();
  });

  restoreViewState();
  applySort();
  applyFilter();
})();
