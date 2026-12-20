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
    reports: 'Reports & Backup',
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
        const res = await API.authVerify(pin);
        if (res.token) {
          localStorage.setItem('rb_session_token', res.token);
        }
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

    // Close any open inline row action tray on outside click or Escape.
    document.addEventListener('click', (e) => {
      if (!e.target.closest('.action-kebab-btn') && !e.target.closest('.row-action-strip')) {
        closeRowMenu();
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') closeRowMenu();
    });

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
  function openModal(id) {
    const el = document.getElementById(id);
    if (el) el.classList.add('open');
  }

  function closeModal(id) {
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
      return `<button type="button" class="action-menu-item${toneClass}${dangerClass}" onclick="App.runRowAction(event, '${baseId}:${idx}')">` +
        `${item.icon ? `<span data-lucide="${escapeHtml(item.icon)}"></span>` : ''}` +
        `<span>${escapeHtml(item.label)}</span></button>`;
    }).join('');
    return `<button type="button" class="action-kebab-btn" title="Actions" onclick="App.openRowMenu(event)"><span data-lucide="more-vertical"></span></button>` +
      `<div class="row-action-strip">${tiles}</div>`;
  }

  function openRowMenu(event) {
    event.stopPropagation();
    const btn = event.currentTarget;
    const row = btn.closest('tr');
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

  function showToast(msg, type = 'info') {
    const toast = document.getElementById('toast');
    toast.textContent = msg;
    toast.className = 'toast show ' + type;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toast.classList.remove('show'), 3200);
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
    actionMenuButton,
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
