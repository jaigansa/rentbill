/* RentBill — Unified Accessible Custom Select Dropdowns (Single & Multi-Check) */

var AppSelect = window.AppSelect = (() => {
  const instances = new WeakMap();
  const nativeValDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
  const nativeIdxDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'selectedIndex');

  let activeMenu = null;
  let activeState = null;
  let observer = null;
  let globalBound = false;

  function createSvg(paths, viewBox = '0 0 24 24', size = 15, strokeWidth = 2.2) {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', viewBox);
    svg.setAttribute('width', String(size));
    svg.setAttribute('height', String(size));
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', String(strokeWidth));
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');
    svg.setAttribute('aria-hidden', 'true');
    for (const d of paths) {
      const path = document.createElementNS(ns, 'path');
      path.setAttribute('d', d);
      svg.appendChild(path);
    }
    return svg;
  }

  function buildCheckIcon() {
    return createSvg(['M5 12.5l4.5 4.5L19 7.5'], '0 0 24 24', 13, 2.8);
  }

  function buildCaretIcon() {
    return createSvg(['M6 9l6 6 6-6'], '0 0 24 24', 15, 2.2);
  }

  function shouldEnhance(el) {
    if (!el || el.tagName !== 'SELECT') return false;
    if (el.multiple || el.size > 1) return false;
    if (el.classList.contains('dash-native-select')) return false;
    if (el.dataset.nativeSelect === 'true') return false;
    return true;
  }

  function isMulti(selectEl) {
    return Boolean(selectEl && selectEl.dataset && selectEl.dataset.multi === 'true');
  }

  function allOptionText(selectEl) {
    const allOpt = Array.from(selectEl.options).find((o) => o.value === '' || o.value === 'ALL');
    return allOpt ? allOpt.textContent : 'All';
  }

  function selectedOptionText(selectEl) {
    const idx = nativeIdxDesc ? nativeIdxDesc.get.call(selectEl) : selectEl.selectedIndex;
    const opt = idx >= 0 ? selectEl.options[idx] : selectEl.options[0];
    return opt ? opt.textContent : '';
  }

  function getValues(selectEl) {
    if (!selectEl) return [];
    const st = instances.get(selectEl);
    if (st && st.multi) {
      return [...st.selectedValues];
    }
    const v = nativeValDesc ? nativeValDesc.get.call(selectEl) : selectEl.value;
    return v ? [v] : [];
  }

  function setValues(selectEl, vals) {
    if (!selectEl) return;
    const st = instances.get(selectEl);
    if (!st || !st.multi) {
      const next = Array.isArray(vals) ? (vals[0] || '') : (vals || '');
      selectEl.value = next;
      return;
    }
    const validOpts = new Set(Array.from(selectEl.options).map((o) => o.value));
    const list = (Array.isArray(vals) ? vals : [vals])
      .map((v) => String(v || ''))
      .filter((v) => v !== '' && v !== 'ALL' && validOpts.has(v));
    st.selectedValues = [...new Set(list)];
    if (nativeValDesc) {
      nativeValDesc.set.call(selectEl, st.selectedValues[0] || '');
    }
    sync(selectEl);
  }

  function formatMultiTriggerLabel(selectEl, selectedValues) {
    if (!selectedValues.length) return allOptionText(selectEl);
    const labelMap = new Map();
    for (const opt of selectEl.options) {
      labelMap.set(opt.value, opt.textContent);
    }
    const first = labelMap.get(selectedValues[0]) || selectedValues[0];
    if (selectedValues.length === 1) return first;
    return `${first} +${selectedValues.length - 1}`;
  }

  function sync(selectEl) {
    const st = instances.get(selectEl);
    if (!st) return;

    if (st.multi) {
      const validOpts = new Set(Array.from(selectEl.options).map((o) => o.value));
      st.selectedValues = st.selectedValues.filter((v) => v !== '' && v !== 'ALL' && validOpts.has(v));
      if (nativeValDesc) {
        nativeValDesc.set.call(selectEl, st.selectedValues[0] || '');
      }
      st.valEl.textContent = formatMultiTriggerLabel(selectEl, st.selectedValues);
      st.wrap.classList.toggle('has-filter', st.selectedValues.length > 0);
    } else {
      st.valEl.textContent = selectedOptionText(selectEl) || 'Select...';
      st.wrap.classList.remove('has-filter');
    }

    st.trigger.disabled = !!selectEl.disabled;
    st.wrap.classList.toggle('is-disabled', !!selectEl.disabled);
    if (activeState === st && activeMenu) {
      renderMenuItems(st, activeMenu.querySelector('.rb-select-search')?.value || '');
    }
  }

  function closeMenu(restoreFocus = false) {
    if (activeMenu) {
      activeMenu.remove();
      activeMenu = null;
    }
    if (activeState) {
      const trig = activeState.trigger;
      activeState.wrap.classList.remove('open');
      trig.setAttribute('aria-expanded', 'false');
      activeState = null;
      if (restoreFocus && typeof trig.focus === 'function') {
        trig.focus();
      }
    }
  }

  function positionMenu(trigger, menu) {
    const rect = trigger.getBoundingClientRect();
    const gap = 6;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const width = Math.min(Math.max(rect.width, 195), vw - 24);
    const left = Math.max(12, Math.min(rect.left, vw - width - 12));

    menu.style.width = `${width}px`;
    menu.style.left = `${left}px`;

    const spaceBelow = vh - rect.bottom - 12;
    const spaceAbove = rect.top - 12;
    const openUp = spaceBelow < 180 && spaceAbove > spaceBelow;
    const maxH = Math.max(130, Math.min(280, openUp ? spaceAbove - gap : spaceBelow - gap));
    menu.style.maxHeight = `${maxH}px`;

    if (openUp) {
      menu.style.top = 'auto';
      menu.style.bottom = `${vh - rect.top + gap}px`;
    } else {
      menu.style.bottom = 'auto';
      menu.style.top = `${rect.bottom + gap}px`;
    }
  }

  function renderMenuItems(st, query = '') {
    if (!activeMenu) return;
    const listEl = activeMenu.querySelector('.rb-select-list');
    if (!listEl) return;

    const currentVal = nativeValDesc ? nativeValDesc.get.call(st.selectEl) : st.selectEl.value;
    const q = String(query || '').trim().toLowerCase();
    listEl.innerHTML = '';

    let count = 0;
    const opts = Array.from(st.selectEl.options);
    for (const opt of opts) {
      const label = opt.textContent || '';
      const isResetAll = st.multi && (opt.value === '' || opt.value === 'ALL');
      if (q && !isResetAll && !label.toLowerCase().includes(q)) continue;
      count++;

      const isActive = st.multi
        ? (isResetAll ? st.selectedValues.length === 0 : st.selectedValues.includes(opt.value))
        : opt.value === currentVal;

      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'rb-select-item' + (isActive ? ' active' : '');
      btn.setAttribute('role', 'option');
      btn.setAttribute('aria-selected', isActive ? 'true' : 'false');
      if (opt.disabled) btn.disabled = true;

      const box = document.createElement('span');
      box.className = 'rb-opt-box';
      if (isActive) {
        box.appendChild(buildCheckIcon());
      }

      const txt = document.createElement('span');
      txt.className = 'rb-select-item-text';
      txt.textContent = label;

      btn.append(box, txt);
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        if (opt.disabled) return;

        if (st.multi) {
          if (isResetAll) {
            st.selectedValues = [];
          } else {
            const idx = st.selectedValues.indexOf(opt.value);
            if (idx >= 0) st.selectedValues.splice(idx, 1);
            else st.selectedValues.push(opt.value);
          }
          if (nativeValDesc) {
            nativeValDesc.set.call(st.selectEl, st.selectedValues[0] || '');
          }
          sync(st.selectEl);
          st.selectEl.dispatchEvent(new Event('change', { bubbles: true }));
          return;
        }

        if (nativeValDesc) {
          nativeValDesc.set.call(st.selectEl, opt.value);
        } else {
          st.selectEl.value = opt.value;
        }
        sync(st.selectEl);
        closeMenu(true);
        st.selectEl.dispatchEvent(new Event('change', { bubbles: true }));
      });
      listEl.appendChild(btn);
    }

    if (count === 0) {
      const empty = document.createElement('div');
      empty.className = 'rb-select-empty';
      empty.textContent = 'No matching options';
      listEl.appendChild(empty);
    }
  }

  function openMenu(st) {
    if (st.selectEl.disabled) return;
    if (activeState === st) {
      closeMenu(false);
      return;
    }

    closeMenu(false);
    document.querySelectorAll('.dash-dropdown.open').forEach((d) => {
      d.classList.remove('open');
      d.querySelector('.dash-dropdown-trigger')?.setAttribute('aria-expanded', 'false');
    });

    const menu = document.createElement('div');
    menu.className = 'rb-select-menu';
    menu.setAttribute('role', 'listbox');
    if (st.multi) menu.setAttribute('aria-multiselectable', 'true');

    const totalOpts = st.selectEl.options.length;
    let searchEl = null;
    if (totalOpts > 8) {
      const searchWrap = document.createElement('div');
      searchWrap.className = 'rb-select-search-wrap';
      searchEl = document.createElement('input');
      searchEl.type = 'text';
      searchEl.className = 'rb-select-search';
      searchEl.placeholder = 'Search...';
      searchEl.autocomplete = 'off';
      searchEl.addEventListener('click', (e) => e.stopPropagation());
      searchEl.addEventListener('input', () => renderMenuItems(st, searchEl.value));
      searchWrap.appendChild(searchEl);
      menu.appendChild(searchWrap);
    }

    const listEl = document.createElement('div');
    listEl.className = 'rb-select-list';
    menu.appendChild(listEl);

    document.body.appendChild(menu);
    activeMenu = menu;
    activeState = st;
    st.wrap.classList.add('open');
    st.trigger.setAttribute('aria-expanded', 'true');

    renderMenuItems(st, '');
    positionMenu(st.trigger, menu);

    const activeItem = menu.querySelector('.rb-select-item.active');
    if (activeItem && typeof activeItem.scrollIntoView === 'function') {
      activeItem.scrollIntoView({ block: 'nearest' });
    }
    if (searchEl) {
      searchEl.focus();
    }
  }

  function enhance(selectEl) {
    if (!shouldEnhance(selectEl) || instances.has(selectEl)) return;

    const multi = isMulti(selectEl);
    const wrap = document.createElement('div');
    wrap.className = 'rb-select';
    if (selectEl.classList.contains('bills-status-select')) wrap.classList.add('bills-status-select');
    if (selectEl.classList.contains('batch-water-select')) wrap.classList.add('batch-water-select');
    if (selectEl.classList.contains('rb-page-size-select')) wrap.classList.add('rb-page-size');
    if (selectEl.style.width) {
      wrap.style.width = selectEl.style.width;
      selectEl.style.width = '';
    }

    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'rb-select-trigger';
    trigger.setAttribute('aria-haspopup', 'listbox');
    trigger.setAttribute('aria-expanded', 'false');
    if (selectEl.getAttribute('aria-label')) {
      trigger.setAttribute('aria-label', selectEl.getAttribute('aria-label'));
    }

    const valEl = document.createElement('span');
    valEl.className = 'rb-select-val';
    const caret = document.createElement('span');
    caret.className = 'rb-select-caret';
    caret.appendChild(buildCaretIcon());
    trigger.append(valEl, caret);

    const parent = selectEl.parentNode;
    if (!parent) return;
    parent.insertBefore(wrap, selectEl);
    wrap.appendChild(selectEl);
    wrap.appendChild(trigger);

    selectEl.classList.add('rb-native-select');
    selectEl.setAttribute('aria-hidden', 'true');
    selectEl.tabIndex = -1;
    // aria-label is copied to the custom trigger above; remove it from the
    // hidden native select so it isn't exposed with a stale/duplicated label.
    selectEl.removeAttribute('aria-label');

    const initialVal = nativeValDesc ? nativeValDesc.get.call(selectEl) : selectEl.value;
    const initialMulti = (multi && initialVal && initialVal !== 'ALL') ? [initialVal] : [];
    const st = { selectEl, wrap, trigger, valEl, multi, selectedValues: initialMulti };
    instances.set(selectEl, st);

    if (nativeValDesc) {
      Object.defineProperty(selectEl, 'value', {
        configurable: true,
        get() { return nativeValDesc.get.call(this); },
        set(v) {
          if (st.multi) {
            const s = String(v || '');
            st.selectedValues = (s && s !== 'ALL') ? [s] : [];
          }
          nativeValDesc.set.call(this, v);
          sync(this);
        },
      });
    }
    if (nativeIdxDesc) {
      Object.defineProperty(selectEl, 'selectedIndex', {
        configurable: true,
        get() { return nativeIdxDesc.get.call(this); },
        set(v) {
          nativeIdxDesc.set.call(this, v);
          if (st.multi) {
            const val = nativeValDesc ? nativeValDesc.get.call(this) : '';
            st.selectedValues = (val && val !== 'ALL') ? [val] : [];
          }
          sync(this);
        },
      });
    }

    trigger.addEventListener('click', (e) => {
      e.stopPropagation();
      openMenu(st);
    });
    trigger.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        openMenu(st);
      }
    });
    selectEl.addEventListener('change', () => sync(selectEl));
    selectEl.addEventListener('focus', () => trigger.focus());

    sync(selectEl);
  }

  function enhanceAll(root = document) {
    root.querySelectorAll('select').forEach((el) => enhance(el));
  }

  function bindGlobal() {
    if (globalBound) return;
    globalBound = true;

    document.addEventListener('click', (e) => {
      if (!activeMenu) return;
      if (activeMenu.contains(e.target)) return;
      if (activeState && activeState.wrap.contains(e.target)) return;
      closeMenu(false);
    });

    document.addEventListener('keydown', (e) => {
      if (!activeMenu) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        closeMenu(true);
        return;
      }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        const items = Array.from(activeMenu.querySelectorAll('.rb-select-item:not(:disabled)'));
        if (!items.length) return;
        e.preventDefault();
        const cur = items.indexOf(document.activeElement);
        const next = e.key === 'ArrowDown'
          ? items[(cur + 1) % items.length]
          : items[(cur - 1 + items.length) % items.length];
        next.focus();
      }
    });

    window.addEventListener('resize', () => {
      if (activeMenu && activeState) {
        positionMenu(activeState.trigger, activeMenu);
      }
    });

    document.addEventListener('scroll', (e) => {
      if (!activeMenu || !activeState) return;
      if (activeMenu.contains(e.target)) return;
      closeMenu(false);
    }, true);
  }

  function startObserver() {
    if (observer || !document.body) return;
    observer = new MutationObserver((mutations) => {
      for (const m of mutations) {
        if (m.type === 'childList') {
          if (m.target && m.target.tagName === 'SELECT') {
            sync(m.target);
            continue;
          }
          for (const node of m.addedNodes) {
            if (!node || node.nodeType !== 1) continue;
            if (node.tagName === 'SELECT') enhance(node);
            else if (node.tagName === 'OPTION' && node.parentElement?.tagName === 'SELECT') sync(node.parentElement);
            else if (node.querySelectorAll) enhanceAll(node);
          }
          for (const node of m.removedNodes) {
            if (node && node.nodeType === 1 && node.tagName === 'OPTION' && m.target?.tagName === 'SELECT') {
              sync(m.target);
            }
          }
        } else if (m.type === 'attributes' && m.target?.tagName === 'SELECT') {
          sync(m.target);
        } else if (m.target?.parentElement?.tagName === 'OPTION' && m.target.parentElement.parentElement?.tagName === 'SELECT') {
          sync(m.target.parentElement.parentElement);
        }
      }
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['disabled'],
      characterData: true,
    });
  }

  function init() {
    bindGlobal();
    enhanceAll(document);
    startObserver();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }

  return { enhanceAll, sync, closeMenu, getValues, setValues };
})();
