/* RentBill — App Module (INR only) */

function escapeHtml(str) {
  if (str === null || str === undefined) return '';
  const div = document.createElement('div');
  div.textContent = String(str);
  return div.innerHTML;
}

var App = window.App = (() => {
  let currentTab = 'dashboard';
  let navCollapsed = localStorage.getItem('nav_collapsed') === 'true';
  let toastTimer = null;
  const actionMenuRegistry = new Map();
  let actionMenuSeq = 0;
  let openActionRow = null;

  const nav = document.getElementById('nav');
  const backdrop = document.getElementById('nav-backdrop');
  const collapseBtn = document.getElementById('nav-collapse-btn');
  const navItems = document.querySelectorAll('.nav-item');
  const tabViews = document.querySelectorAll('.tab-view');
  const topbarTitle = document.getElementById('topbar-title');

  const tabModules = () => ({
    dashboard: window.AppDashboard,
    tenants: window.AppTenants,
    bills: window.AppBills,
    expenses: window.AppExpenses,
    'credit-notes': window.AppCreditNotes,
    reports: window.AppReports,
    settings: window.AppSettings,
  });

  const titles = {
    dashboard: 'Dashboard',
    tenants: 'Properties & Tenants',
    bills: 'Bills',
    expenses: 'Expenses',
    'credit-notes': 'Credit Notes',
    reports: 'Reports',
    settings: 'Settings',
  };

  function resolveInitialTab() {
    const hashTab = (window.location.hash || '').replace(/^#/, '').trim();
    if (hashTab && Object.prototype.hasOwnProperty.call(titles, hashTab)) {
      return hashTab;
    }
    const savedTab = (localStorage.getItem('rb_active_tab') || '').trim();
    if (savedTab && Object.prototype.hasOwnProperty.call(titles, savedTab)) {
      return savedTab;
    }
    return 'dashboard';
  }
  currentTab = resolveInitialTab();

  // ── Auth ──
  const Auth = {
    pinEnabled: false,
    async check() {
      try {
        const status = await API.authStatus();
        Auth.pinEnabled = !!status.pin_enabled;
        const lockBtn = document.getElementById('btn-lock-app');
        if (lockBtn) lockBtn.style.display = Auth.pinEnabled ? 'inline-flex' : 'none';
        if (status.pin_enabled && !status.authenticated) {
          Auth.lockApp();
          return false;
        }
        return true;
      } catch (err) {
        return true;
      }
    },
    lockApp(message = 'Enter your 4-digit PIN to continue') {
      document.getElementById('pin-lock-msg').textContent = message;
      document.getElementById('pin-unlock-input').value = '';
      document.getElementById('pin-lock-overlay').classList.add('open');
      setTimeout(() => document.getElementById('pin-unlock-input').focus(), 50);
    },
    async unlock() {
      const pin = document.getElementById('pin-unlock-input').value.trim();
      if (!/^\d{4}$/.test(pin)) {
        showToast('Enter 4-digit PIN', 'error');
        return;
      }
      try {
        await API.authVerify(pin);
        localStorage.removeItem('rb_session_token');
        document.getElementById('pin-lock-overlay').classList.remove('open');
        Auth.pinEnabled = true;
        const lockBtn = document.getElementById('btn-lock-app');
        if (lockBtn) lockBtn.style.display = 'inline-flex';
        await switchTab(currentTab);
        if (currentTab !== 'dashboard') {
          const mods = tabModules();
          if (mods.dashboard && mods.dashboard.loadStats) {
            await mods.dashboard.loadStats();
          }
        }
      } catch (err) {
        showToast(err.message || 'Invalid PIN', 'error');
        document.getElementById('pin-unlock-input').value = '';
        document.getElementById('pin-unlock-input').focus();
      }
    },
    async logout() {
      try {
        await API.authLogout();
      } catch (_) {}
      localStorage.removeItem('rb_session_token');
      Auth.lockApp('App locked. Enter PIN to unlock');
    },
  };

  // ── Init ──
  async function init() {
    // Capture ?token= for app token auth if passed in URL.
    const params = new URLSearchParams(window.location.search);
    const urlToken = params.get('token');
    if (urlToken) {
      sessionStorage.setItem('rb_app_token', urlToken);
      params.delete('token');
      const qs = params.toString();
      const cleanUrl = window.location.pathname + (qs ? '?' + qs : '') + (window.location.hash || '');
      window.history.replaceState({}, '', cleanUrl);
    }

    // Disable right-click context menu on app shell (per spec).
    document.addEventListener('contextmenu', (e) => {
      if (!e.target.closest('input, textarea, select')) {
        e.preventDefault();
      }
    });

    // Enter key submits PIN lock input.
    document.getElementById('pin-unlock-input').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') Auth.unlock();
    });

    // Close any open inline row action tray, modals, or clear search buttons.
    document.addEventListener('click', (e) => {
      const kebabBtn = e.target.closest('.action-kebab-btn');
      if (kebabBtn) {
        openRowMenu(e, kebabBtn);
        return;
      }
      const rowActionBtn = e.target.closest('[data-row-action]');
      if (rowActionBtn) {
        runRowAction(e, rowActionBtn.dataset.rowAction);
        return;
      }
      if (!e.target.closest('.row-action-strip')) {
        closeRowMenu();
      }
      const clearSearchBtn = e.target.closest('[data-clear-search]');
      if (clearSearchBtn) {
        const input = document.getElementById(clearSearchBtn.dataset.clearSearch);
        if (input) {
          input.value = '';
          clearSearchBtn.classList.remove('visible');
          input.dispatchEvent(new Event('input', { bubbles: true }));
          input.focus();
        }
        return;
      }
      if (e.target.classList && e.target.classList.contains('modal-overlay') && e.target.classList.contains('open')) {
        if (e.target.id === 'modal-confirm') {
          resolveConfirm(false);
        } else if (e.target.id === 'modal-ledger') {
          e.target.remove();
        } else if (e.target.id) {
          closeModal(e.target.id);
        }
        return;
      }
      const closeModalEl = e.target.closest('[data-close-modal]');
      if (closeModalEl) {
        closeModal(closeModalEl.dataset.closeModal);
        return;
      }
      const openModalEl = e.target.closest('[data-open-modal]');
      if (openModalEl) {
        openModal(openModalEl.dataset.openModal);
        return;
      }
      const removeEl = e.target.closest('[data-remove-el]');
      if (removeEl) {
        const target = document.getElementById(removeEl.dataset.removeEl);
        if (target) target.remove();
        return;
      }
      const actionEl = e.target.closest('[data-action]');
      if (actionEl) {
        dispatchClickAction(actionEl.dataset.action, e, actionEl);
      }
    });
    document.addEventListener('change', (e) => {
      const el = e.target.closest('[data-change-action]');
      if (el) dispatchChangeAction(el.dataset.changeAction, e, el);
    });
    document.addEventListener('input', (e) => {
      const searchWrap = e.target.closest('.bills-search-wrap');
      if (searchWrap) {
        const clr = searchWrap.querySelector('.search-clear-btn');
        if (clr) clr.classList.toggle('visible', e.target.value.length > 0);
      }
      const el = e.target.closest('[data-input-action]');
      if (el) dispatchInputAction(el.dataset.inputAction, e, el);
    });
    document.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return;
      const confirmModal = document.getElementById('modal-confirm');
      if (confirmModal && confirmModal.classList.contains('open')) {
        resolveConfirm(false);
        return;
      }
      if (openActionRow) {
        closeRowMenu();
        return;
      }
      if (document.querySelector('#bd-footer .bd-menu-wrap.open, .dash-dropdown.open, .rb-select.open')) {
        return;
      }
      const openModals = document.querySelectorAll('.modal-overlay.open');
      if (openModals.length > 0) {
        const top = openModals[openModals.length - 1];
        if (top.id === 'modal-ledger') top.remove();
        else if (top.id) closeModal(top.id);
      }
    });

    document.getElementById('confirm-modal-close')?.addEventListener('click', () => resolveConfirm(false));
    document.getElementById('confirm-modal-cancel')?.addEventListener('click', () => resolveConfirm(false));
    document.getElementById('confirm-modal-ok')?.addEventListener('click', () => resolveConfirm(true));

    if (navCollapsed) nav.classList.add('collapsed');
    collapseBtn.addEventListener('click', toggleNav);

    navItems.forEach((item) => {
      item.addEventListener('click', () => {
        const tab = item.dataset.tab;
        if (tab) switchTab(tab);
        closeMobileNav();
      });
    });

    window.addEventListener('hashchange', () => {
      const hashTab = (window.location.hash || '').replace(/^#/, '').trim();
      if (hashTab && Object.prototype.hasOwnProperty.call(titles, hashTab) && hashTab !== currentTab) {
        switchTab(hashTab);
      }
    });

    lucide.createIcons();

    const authed = await Auth.check();
    if (authed) {
      if (window.AppSettings) await window.AppSettings.applySavedTheme();
      await switchTab(currentTab);
    }
  }

  function toggleNav() {
    if (window.innerWidth <= 768) {
      nav.classList.toggle('open');
      backdrop.classList.toggle('show', nav.classList.contains('open'));
      return;
    }
    navCollapsed = !navCollapsed;
    localStorage.setItem('nav_collapsed', navCollapsed);
    nav.classList.toggle('collapsed', navCollapsed);
  }

  function closeMobileNav() {
    nav.classList.remove('open');
    backdrop.classList.remove('show');
  }

  async function switchTab(tabId) {
    if (!Object.prototype.hasOwnProperty.call(titles, tabId)) {
      tabId = 'dashboard';
    }
    closeRowMenu();
    if (window.AppSelect) AppSelect.closeMenu(false);
    currentTab = tabId;
    localStorage.setItem('rb_active_tab', tabId);
    if (window.location.hash !== '#' + tabId) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search + '#' + tabId);
    }

    navItems.forEach((item) => {
      item.classList.toggle('active', item.dataset.tab === tabId);
    });

    tabViews.forEach((view) => {
      view.classList.toggle('active', view.id === tabId + '-view');
    });

    topbarTitle.textContent = titles[tabId] || 'Dashboard';

    const mods = tabModules();
    if (mods[tabId] && mods[tabId].init) {
      await mods[tabId].init();
    }
    lucide.createIcons();
  }

  async function refreshAll() {
    const mods = tabModules();
    if (mods[currentTab] && mods[currentTab].init) {
      await mods[currentTab].init();
    }
    if (currentTab !== 'dashboard' && mods.dashboard && mods.dashboard.loadStats) {
      await mods.dashboard.loadStats();
    }
    lucide.createIcons();
  }

  // ── Modals ──
  let confirmResolver = null;

  function resolveConfirm(result) {
    closeModal('modal-confirm');
    if (confirmResolver) {
      const fn = confirmResolver;
      confirmResolver = null;
      fn(!!result);
    }
  }

  function confirmAction(message, { title = 'Confirm Action', confirmLabel = 'Confirm', danger = true } = {}) {
    if (confirmResolver) resolveConfirm(false);
    document.getElementById('confirm-modal-title').textContent = title;
    document.getElementById('confirm-modal-msg').textContent = message;
    const okBtn = document.getElementById('confirm-modal-ok');
    okBtn.textContent = confirmLabel;
    okBtn.className = danger ? 'btn btn-danger' : 'btn btn-primary';
    openModal('modal-confirm');
    setTimeout(() => okBtn.focus(), 30);
    return new Promise((resolve) => {
      confirmResolver = resolve;
    });
  }

  function openModal(id) {
    const el = document.getElementById(id);
    if (el) el.classList.add('open');
  }

  function closeModal(id) {
    if (window.AppSelect) AppSelect.closeMenu(false);
    const el = document.getElementById(id);
    if (el) el.classList.remove('open');
  }

  function actionMenuButton(items) {
    if (actionMenuRegistry.size > 500) {
      actionMenuRegistry.clear();
    }
    const baseId = ++actionMenuSeq;
    items.forEach((item, idx) => {
      actionMenuRegistry.set(`${baseId}:${idx}`, item.onClick);
    });
    const tiles = items.map((item, idx) => {
      const toneClass = item.tone ? ` tone-${item.tone}` : '';
      const dangerClass = item.danger ? ' danger' : '';
      return `<button type="button" class="action-menu-item${toneClass}${dangerClass}" data-row-action="${baseId}:${idx}">` +
        `${item.icon ? `<span data-lucide="${escapeHtml(item.icon)}"></span>` : ''}` +
        `<span>${escapeHtml(item.label)}</span></button>`;
    }).join('');
    return `<button type="button" class="action-kebab-btn" title="Actions"><span data-lucide="more-vertical"></span></button>` +
      `<div class="row-action-strip">${tiles}</div>`;
  }

  function openRowMenu(event, btnEl = null) {
    event.stopPropagation();
    const btn = btnEl || event.currentTarget;
    const row = btn ? btn.closest('tr') : null;
    if (!row) return;

    if (openActionRow === row && row.classList.contains('row-actions-open')) {
      closeRowMenu();
      return;
    }

    closeRowMenu();

    const strip = row.querySelector('.row-action-strip');
    if (strip) {
      const trayW = strip.offsetWidth || (strip.children.length * 66);
      row.style.setProperty('--tray-w', `${trayW}px`);
    }
    row.classList.add('row-actions-open');
    openActionRow = row;
  }

  function runRowAction(event, key) {
    event.stopPropagation();
    const fn = actionMenuRegistry.get(key);
    closeRowMenu();
    if (fn) fn();
  }

  function closeRowMenu() {
    if (openActionRow) {
      openActionRow.classList.remove('row-actions-open');
      openActionRow = null;
    }
  }

  function refreshIcons() {
    if (window.lucide) lucide.createIcons();
  }

  function renderPagination(containerId, { total = 0, limit = 20, offset = 0, onPageChange, onLimitChange } = {}) {
    const el = document.getElementById(containerId);
    if (!el) return;
    el.innerHTML = '';

    if (total <= 0) {
      el.style.display = 'none';
      return;
    }
    el.style.display = 'flex';

    const safeLimit = limit > 0 ? limit : 20;
    const totalPages = Math.max(1, Math.ceil(total / safeLimit));
    const currentPage = Math.min(totalPages, Math.max(1, Math.floor(offset / safeLimit) + 1));
    const startIdx = (currentPage - 1) * safeLimit + 1;
    const endIdx = Math.min(total, currentPage * safeLimit);

    const info = document.createElement('div');
    info.className = 'pagination-info';
    info.textContent = `Showing ${startIdx}–${endIdx} of ${total}`;

    const controls = document.createElement('div');
    controls.className = 'pagination-controls';

    if (typeof onLimitChange === 'function') {
      const sizeWrap = document.createElement('label');
      sizeWrap.className = 'pagination-size-wrap';
      const sizeLbl = document.createElement('span');
      sizeLbl.textContent = 'Rows';
      const sizeSel = document.createElement('select');
      sizeSel.className = 'rb-page-size-select';
      sizeSel.setAttribute('aria-label', 'Rows per page');
      for (const sz of [10, 20, 50, 100]) {
        const opt = document.createElement('option');
        opt.value = String(sz);
        opt.textContent = String(sz);
        if (sz === safeLimit) opt.selected = true;
        sizeSel.appendChild(opt);
      }
      sizeSel.addEventListener('change', () => onLimitChange(parseInt(sizeSel.value, 10) || 20));
      sizeWrap.append(sizeLbl, sizeSel);
      controls.appendChild(sizeWrap);
    }

    if (totalPages > 1) {
      const navGroup = document.createElement('div');
      navGroup.className = 'pagination-pages';

      const mkBtn = (label, targetPage, { active = false, disabled = false } = {}) => {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'page-btn' + (active ? ' active' : '');
        btn.textContent = label;
        btn.disabled = disabled;
        if (!disabled && !active) {
          btn.addEventListener('click', () => onPageChange(targetPage));
        }
        return btn;
      };

      navGroup.appendChild(mkBtn('Prev', currentPage - 1, { disabled: currentPage <= 1 }));

      const pages = new Set([1, totalPages, currentPage - 1, currentPage, currentPage + 1]);
      const sorted = [...pages].filter((p) => p >= 1 && p <= totalPages).sort((a, b) => a - b);
      let prev = 0;
      for (const p of sorted) {
        if (prev && p - prev > 1) {
          const dots = document.createElement('span');
          dots.className = 'pagination-ellipsis';
          dots.textContent = '…';
          navGroup.appendChild(dots);
        }
        navGroup.appendChild(mkBtn(String(p), p, { active: p === currentPage }));
        prev = p;
      }

      navGroup.appendChild(mkBtn('Next', currentPage + 1, { disabled: currentPage >= totalPages }));
      controls.appendChild(navGroup);
    }

    el.append(info, controls);
  }

  function showToast(msg, type = 'info') {
    const toast = document.getElementById('toast');
    toast.textContent = msg;
    toast.className = 'toast show ' + type;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toast.classList.remove('show'), 3200);
  }

  function dispatchClickAction(action, event) {
    const map = {
      'auth-unlock': () => Auth.unlock(),
      'auth-logout': () => Auth.logout(),
      'nav-close-mobile': () => closeMobileNav(),
      'nav-toggle': () => toggleNav(),
      'dash-toggle-month': () => AppDashboard.toggleDropdown('month', event),
      'dash-toggle-tenant': () => AppDashboard.toggleDropdown('tenant', event),
      'dash-stop-prop': () => event.stopPropagation(),
      'ten-open-prop': () => AppTenants.openPropertyModal(),
      'ten-open-tenant': () => AppTenants.openTenantModal(),
      'ten-toggle-props': () => AppTenants.togglePropertiesCollapse(),
      'ten-save-prop': () => AppTenants.saveProperty(),
      'ten-save-tenant': () => AppTenants.saveTenant(),
      'vac-rent-prorated': () => AppVacate.setRentMode('prorated'),
      'vac-rent-full': () => AppVacate.setRentMode('full'),
      'vac-rent-zero': () => AppVacate.setRentMode('zero'),
      'vac-submit': () => AppVacate.submit(),
      'bills-load-preview': () => AppBills.loadPreview(),
      'bills-open-new': () => AppBills.openNewBillModal(),
      'bills-batch-generate': () => AppBills.createBatchSelected(),
      'bills-close-preview': () => AppBills.closePreview(),
      'bills-clear-month': () => AppBills.clearMonthFilter(),
      'bills-create-single': () => AppBills.createSingleBill(),
      'bills-share-copy': () => AppBills.sendShareChannel('copy'),
      'bills-share-email': () => AppBills.sendShareChannel('email'),
      'bills-share-sms': () => AppBills.sendShareChannel('sms'),
      'bills-share-whatsapp': () => AppBills.sendShareChannel('whatsapp'),
      'coll-save': () => AppCollections.savePayment(),
      'exp-open': () => AppExpenses.openExpenseModal(),
      'exp-save': () => AppExpenses.saveExpense(),
      'cn-open': () => AppCreditNotes.openModal(),
      'cn-save': () => AppCreditNotes.saveNote(),
      'rep-print': () => AppReports.printReport(),
      'rep-csv': () => AppReports.exportCSV(),
      'rep-export': () => AppReports.exportBackup(),
      'rep-restore': () => AppReports.doRestore(),
      'set-save-billing': () => AppSettings.saveBilling(),
      'set-save-printer': () => AppSettings.savePrinter(),
      'set-test-printer': () => AppSettings.testPrinter(),
      'set-set-pin': () => AppSettings.setPIN(),
      'set-disable-pin': () => AppSettings.disablePIN(),
      'set-save-db': () => AppSettings.saveDBPath(),
      'set-reset-db': () => AppSettings.resetDBPath(),
    };
    const fn = map[action];
    if (fn) fn();
  }

  function dispatchChangeAction(action, _event, el) {
    const map = {
      'dash-month': () => AppDashboard.onMonthChange(el.value),
      'dash-tenant': () => AppDashboard.onTenantChange(el.value),
      'ten-prop-filter': () => AppTenants.onFilterChange(),
      'ten-show-inactive': () => AppTenants.onFilterChange(),
      'ten-water-mode': () => AppTenants.toggleTenantWaterFields(),
      'vac-date': () => AppVacate.onDateChange(),
      'vac-month': () => AppVacate.onMonthChange(),
      'vac-water-mode': () => AppVacate.toggleWaterMode(),
      'vac-apply-deposit': () => AppVacate.recalcSummary(),
      'bills-batch-month': () => AppBills.onBatchMonthChange(),
      'bills-select-all': () => AppBills.toggleAllPreview(el.checked),
      'bills-month-filter': () => AppBills.onFilterChange(),
      'bills-status-filter': () => AppBills.onFilterChange(),
      'bills-nb-tenant': () => AppBills.onNewBillTenantChange(),
      'bills-nb-water-mode': () => AppBills.toggleNewBillWaterMode(),
      'coll-bill-select': () => AppCollections.onBillSelect(),
      'exp-filter': () => AppExpenses.onFilterChange(),
    };
    const fn = map[action];
    if (fn) fn();
  }

  function dispatchInputAction(action, _event, el) {
    const map = {
      'dash-tenant-search': () => AppDashboard.filterTenantMenu(el.value),
      'ten-search': () => AppTenants.onSearchInput(),
      'ten-pay-preview': () => AppTenants.updatePaymentPreview(),
      'ten-pay-ifsc': () => AppTenants.onIfscInput(),
      'vac-maint': () => AppVacate.onFieldEdit('maint'),
      'vac-rent': () => AppVacate.onRentInput(),
      'vac-eb': () => AppVacate.recalcEB(),
      'vac-summary': () => AppVacate.recalcSummary(),
      'vac-water': () => AppVacate.recalcWater(),
      'vac-water-amt': () => AppVacate.onFieldEdit('water_amount'),
      'bills-search': () => AppBills.onSearchInput(),
      'bills-nb-totals': () => AppBills.recalcNewBillTotals(),
      'bills-nb-eb': () => AppBills.recalcNewBillEB(),
      'bills-nb-water': () => AppBills.recalcNewBillWater(),
      'coll-extra': () => AppCollections.onExtraChange(),
    };
    const fn = map[action];
    if (fn) fn();
  }

  return {
    init,
    Auth,
    switchTab,
    refreshAll,
    toggleNav,
    closeMobileNav,
    openModal,
    closeModal,
    confirm: confirmAction,
    actionMenuButton,
    renderPagination,
    openRowMenu,
    runRowAction,
    closeRowMenu,
    showToast,
    refreshIcons,
    formatINR: API.formatINR,
    amountInWords: API.amountInWords,
  };
})();

document.addEventListener('DOMContentLoaded', () => {
  App.init();
});
