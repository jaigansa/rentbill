/* RentBill — Minimal Dashboard (Month/Tenant Filters & 4 Scoped Summary Cards) */

var AppDashboard = window.AppDashboard = (() => {
  const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  let statsInterval = null;
  let dropdownListenersBound = false;
  let openDropdownKey = null;
  let selectedMonth = 'ALL';
  let selectedTenantId = 'ALL';
  let monthOptions = [];
  let tenantOptions = [];
  let cached = {
    bills: [],
    payments: [],
    tenants: [],
    activeTenants: [],
    properties: [],
    creditNotes: [],
    propById: new Map(),
  };

  function localToday() {
    const now = new Date();
    return new Date(now.getFullYear(), now.getMonth(), now.getDate());
  }

  function toISODate(d) {
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  }

  function activeCycleYM() {
    if (window.AppBills && typeof window.AppBills.defaultBillingMonth === 'function') {
      const m = window.AppBills.defaultBillingMonth();
      if (m) return m;
    }
    const now = localToday();
    const prev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    return `${prev.getFullYear()}-${String(prev.getMonth() + 1).padStart(2, '0')}`;
  }

  function parseISODate(dt) {
    const s = String(dt || '').trim().slice(0, 10);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) return null;
    const [y, m, d] = s.split('-').map(Number);
    return new Date(y, m - 1, d);
  }

  function daysBetween(fromStr, toStr) {
    const a = parseISODate(fromStr);
    const b = parseISODate(toStr);
    if (!a || !b) return null;
    return Math.round((b - a) / 86400000);
  }

  function daysPastDue(dueDateStr) {
    return daysBetween(dueDateStr, toISODate(localToday()));
  }

  function formatShortMonth(ym) {
    const s = String(ym || '').trim();
    const m = /^(\d{4})-(\d{2})$/.exec(s);
    if (!m) return s;
    const idx = parseInt(m[2], 10) - 1;
    return (idx >= 0 && idx <= 11) ? `${SHORT_MONTHS[idx]} ${m[1]}` : s;
  }

  function formatUnits(u) {
    return String(Math.round(Number(u || 0) * 100) / 100);
  }

  function billCharges(b) {
    return (b.rent || 0)
      + (b.maintenance_charge || 0)
      + (b.eb_amount || 0)
      + (b.water_amount || 0)
      + (b.extra_charge || 0)
      - (b.discount_amount || 0);
  }

  function billBalance(b) {
    return Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
  }

  function isPastDue(b) {
    if (b.status === 'OVERDUE') return true;
    const days = daysPastDue(b.due_date);
    return b.status === 'PARTIAL' && days !== null && days > 0;
  }

  function isEligibleForMonth(tenant, ym) {
    if (!tenant || !tenant.is_active) return false;
    const moveMonth = String(tenant.move_in_date || '').trim().slice(0, 7);
    if (moveMonth && moveMonth > ym) return false;
    const moveOutMonth = String(tenant.move_out_date || '').trim().slice(0, 7);
    if (moveOutMonth && moveOutMonth < ym) return false;
    return true;
  }

  function effectiveRent(t) {
    if (t.rent > 0) return t.rent;
    const prop = cached.propById.get(t.property_id);
    return prop ? (prop.default_rent || 0) : 0;
  }

  function getUnbilledTenantsForMonth(ym, singleTenant = null) {
    const billedIds = new Set(cached.bills.filter((b) => b.billing_month === ym).map((b) => b.tenant_id));
    if (singleTenant) {
      return isEligibleForMonth(singleTenant, ym) && !billedIds.has(singleTenant.id) ? [singleTenant] : [];
    }
    return cached.activeTenants.filter((t) => isEligibleForMonth(t, ym) && !billedIds.has(t.id));
  }

  async function init() {
    bindDropdownListeners();
    await loadStats();
    if (statsInterval) clearInterval(statsInterval);
    statsInterval = setInterval(() => {
      if (document.getElementById('dashboard-view').classList.contains('active')) {
        loadStats();
      }
    }, 30000);
  }

  function bindDropdownListeners() {
    if (dropdownListenersBound) return;
    dropdownListenersBound = true;
    document.addEventListener('click', (e) => {
      if (!e.target || typeof e.target.closest !== 'function' || !e.target.closest('.dash-dropdown')) {
        closeDropdowns();
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && openDropdownKey) {
        const key = openDropdownKey;
        closeDropdowns();
        const trig = document.getElementById(key === 'month' ? 'dash-month-trigger' : 'dash-tenant-trigger');
        if (trig && typeof trig.focus === 'function') trig.focus();
      }
    });
  }

  function closeDropdowns() {
    openDropdownKey = null;
    for (const [wrapId, trigId] of [
      ['dash-month-dropdown', 'dash-month-trigger'],
      ['dash-tenant-dropdown', 'dash-tenant-trigger'],
    ]) {
      const wrap = document.getElementById(wrapId);
      const trig = document.getElementById(trigId);
      if (wrap) wrap.classList.remove('open');
      if (trig) trig.setAttribute('aria-expanded', 'false');
    }
  }

  function toggleDropdown(kind, event) {
    if (event && typeof event.stopPropagation === 'function') event.stopPropagation();
    const isSame = openDropdownKey === kind;
    closeDropdowns();
    if (isSame) return;

    openDropdownKey = kind;
    const wrap = document.getElementById(kind === 'month' ? 'dash-month-dropdown' : 'dash-tenant-dropdown');
    const trig = document.getElementById(kind === 'month' ? 'dash-month-trigger' : 'dash-tenant-trigger');
    if (wrap) wrap.classList.add('open');
    if (trig) trig.setAttribute('aria-expanded', 'true');

    if (kind === 'tenant') {
      const searchEl = document.getElementById('dash-tenant-search');
      if (searchEl) {
        searchEl.value = '';
        renderTenantMenuItems('');
        if (tenantOptions.length > 7 && typeof searchEl.focus === 'function') {
          searchEl.focus();
        }
      }
    }
  }

  async function loadStats() {
    try {
      const [bills, payments, tenantsAll, properties, creditNotes] = await Promise.all([
        API.getBills(),
        API.getPayments().catch(() => []),
        API.getTenants(true).catch(() => []),
        API.getProperties().catch(() => []),
        API.getCreditNotes().catch(() => []),
      ]);

      const allBills = bills || [];
      const allPayments = payments || [];
      const allTenants = tenantsAll || [];
      const allProps = properties || [];
      const activeCredits = (creditNotes || []).filter((c) => c.status === 'ACTIVE');

      const propById = new Map();
      for (const p of allProps) propById.set(p.id, p);

      cached = {
        bills: allBills,
        payments: allPayments,
        tenants: allTenants,
        activeTenants: allTenants.filter((t) => t.is_active),
        properties: allProps,
        creditNotes: activeCredits,
        propById,
      };

      syncFilters();
      renderAll();
    } catch (err) {
      if (err.message !== 'Session expired') {
        console.error('Dashboard load error:', err);
      }
    }
  }

  function buildDropdownItem({ value, label, sub = '', tag = '', active = false, onSelect }) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'dash-dropdown-item' + (active ? ' active' : '');
    btn.setAttribute('role', 'option');
    btn.setAttribute('aria-selected', active ? 'true' : 'false');
    btn.dataset.value = value;

    const main = document.createElement('span');
    main.className = 'dash-dropdown-item-main';
    main.textContent = label;
    if (sub) {
      const subEl = document.createElement('span');
      subEl.className = 'dash-dropdown-item-sub';
      subEl.textContent = sub;
      main.appendChild(subEl);
    }

    const right = document.createElement('span');
    right.className = 'dash-dropdown-item-right';
    if (tag) {
      const tagEl = document.createElement('span');
      tagEl.className = 'dash-dropdown-tag';
      tagEl.textContent = tag;
      right.appendChild(tagEl);
    }
    if (active) {
      const chk = document.createElement('span');
      chk.className = 'dash-dropdown-check';
      chk.setAttribute('data-lucide', 'check');
      right.appendChild(chk);
    }

    btn.append(main, right);
    btn.addEventListener('click', (e) => {
      if (e && typeof e.stopPropagation === 'function') e.stopPropagation();
      onSelect(value);
    });
    return btn;
  }

  function renderMonthMenu() {
    const labelEl = document.getElementById('dash-month-label');
    const menuEl = document.getElementById('dash-month-menu');
    const selItem = monthOptions.find((o) => o.value === selectedMonth) || monthOptions[0];
    if (labelEl && selItem) labelEl.textContent = selItem.label;
    if (!menuEl) return;

    menuEl.innerHTML = '';
    for (const opt of monthOptions) {
      menuEl.appendChild(buildDropdownItem({
        ...opt,
        active: opt.value === selectedMonth,
        onSelect: (val) => {
          closeDropdowns();
          onMonthChange(val);
        },
      }));
    }
  }

  function renderTenantMenuItems(query = '') {
    const listEl = document.getElementById('dash-tenant-list');
    if (!listEl) return;

    const q = String(query || '').trim().toLowerCase();
    const filtered = q
      ? tenantOptions.filter((o) => o.value === 'ALL' || o.label.toLowerCase().includes(q) || (o.sub || '').toLowerCase().includes(q))
      : tenantOptions;

    listEl.innerHTML = '';
    if (filtered.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'dash-dropdown-empty';
      empty.textContent = 'No matching tenants';
      listEl.appendChild(empty);
      return;
    }

    for (const opt of filtered) {
      listEl.appendChild(buildDropdownItem({
        ...opt,
        active: opt.value === String(selectedTenantId),
        onSelect: (val) => {
          closeDropdowns();
          onTenantChange(val);
        },
      }));
    }
    if (window.App && typeof App.refreshIcons === 'function') App.refreshIcons();
  }

  function filterTenantMenu(query) {
    renderTenantMenuItems(query);
  }

  function renderTenantMenu() {
    const labelEl = document.getElementById('dash-tenant-label');
    const searchWrap = document.getElementById('dash-tenant-search-wrap');
    const selItem = tenantOptions.find((o) => o.value === String(selectedTenantId)) || tenantOptions[0];
    if (labelEl && selItem) labelEl.textContent = selItem.label;
    if (searchWrap) searchWrap.style.display = tenantOptions.length > 7 ? 'block' : 'none';
    renderTenantMenuItems('');
  }

  function syncFilters() {
    const monthSel = document.getElementById('dash-month-filter');
    const tenantSel = document.getElementById('dash-tenant-filter');

    const cycleYM = activeCycleYM();
    const monthSet = new Set([cycleYM]);
    for (const b of cached.bills) {
      const ym = String(b.billing_month || '').trim();
      if (ym) monthSet.add(ym);
    }
    const months = [...monthSet].sort((a, b) => b.localeCompare(a));

    if (selectedMonth !== 'ALL' && !monthSet.has(selectedMonth)) {
      selectedMonth = 'ALL';
    }

    monthOptions = [{ value: 'ALL', label: 'All Months', tag: '' }];
    for (const ym of months) {
      monthOptions.push({
        value: ym,
        label: formatShortMonth(ym),
        tag: ym === cycleYM ? 'Cycle' : '',
      });
    }

    if (monthSel) {
      monthSel.innerHTML = '';
      for (const opt of monthOptions) {
        const el = document.createElement('option');
        el.value = opt.value;
        el.textContent = opt.tag ? `${opt.label} (${opt.tag})` : opt.label;
        monthSel.appendChild(el);
      }
      monthSel.value = selectedMonth;
    }

    const sortedTenants = [...cached.tenants].sort((a, b) => {
      if (Boolean(a.is_active) !== Boolean(b.is_active)) return a.is_active ? -1 : 1;
      return String(a.name || '').localeCompare(String(b.name || ''));
    });

    if (selectedTenantId !== 'ALL' && !sortedTenants.some((t) => String(t.id) === String(selectedTenantId))) {
      selectedTenantId = 'ALL';
    }

    tenantOptions = [{ value: 'ALL', label: 'All Tenants', sub: '', tag: '' }];
    for (const t of sortedTenants) {
      const propName = t.property_name || (cached.propById.get(t.property_id)?.name || '');
      tenantOptions.push({
        value: String(t.id),
        label: t.name,
        sub: propName,
        tag: t.is_active ? '' : 'Inactive',
      });
    }

    if (tenantSel) {
      tenantSel.innerHTML = '';
      for (const opt of tenantOptions) {
        const el = document.createElement('option');
        el.value = opt.value;
        el.textContent = opt.tag ? `${opt.label} (${opt.tag})` : opt.label;
        tenantSel.appendChild(el);
      }
      tenantSel.value = String(selectedTenantId);
    }

    renderMonthMenu();
    renderTenantMenu();
  }

  function onMonthChange(val) {
    selectedMonth = val || 'ALL';
    const monthSel = document.getElementById('dash-month-filter');
    if (monthSel) monthSel.value = selectedMonth;
    renderMonthMenu();
    renderAll();
  }

  function onTenantChange(val) {
    selectedTenantId = val || 'ALL';
    const tenantSel = document.getElementById('dash-tenant-filter');
    if (tenantSel) tenantSel.value = String(selectedTenantId);
    renderTenantMenu();
    renderAll();
  }

  function getScopedData() {
    const tenant = selectedTenantId === 'ALL'
      ? null
      : (cached.tenants.find((t) => String(t.id) === String(selectedTenantId)) || null);

    const tenantBills = tenant
      ? cached.bills.filter((b) => b.tenant_id === tenant.id)
      : cached.bills;

    const isAllMonths = selectedMonth === 'ALL';
    const scopedBills = isAllMonths
      ? tenantBills
      : tenantBills.filter((b) => b.billing_month === selectedMonth);

    const scopedBillIds = new Set(scopedBills.map((b) => b.id));
    const scopedPayments = cached.payments.filter((p) => scopedBillIds.has(p.bill_id));

    return { tenant, isAllMonths, scopedBills, scopedPayments };
  }

  function renderAll() {
    const scope = getScopedData();
    renderKpis(scope);
    renderBreakdowns(scope);
    if (window.App && typeof App.refreshIcons === 'function') App.refreshIcons();
  }

  function renderKpis(scope) {
    const { tenant, isAllMonths, scopedBills, scopedPayments } = scope;

    const netBilled = scopedBills.reduce((s, b) => s + billCharges(b), 0);
    const carriedIn = scopedBills.reduce((s, b) => s + (b.previous_balance || 0), 0);
    const receivedAmt = scopedPayments.reduce((s, p) => s + (p.amount || 0), 0);

    const openScoped = scopedBills.filter((b) => !b.carried_to_bill_id);
    let pendingAmt = openScoped.reduce((s, b) => s + billBalance(b), 0);
    if (isAllMonths) {
      const openingOnlyTenants = tenant ? [tenant] : cached.tenants;
      for (const t of openingOnlyTenants) {
        if ((t.opening_arrear || 0) > 0 && !cached.bills.some((b) => b.tenant_id === t.id)) {
          pendingAmt += t.opening_arrear;
        }
      }
    }

    const overdueBills = openScoped.filter((b) => b.status !== 'PAID' && isPastDue(b));
    const draftCount = openScoped.filter((b) => b.status === 'DRAFT').length;
    const targetMonth = isAllMonths ? activeCycleYM() : selectedMonth;
    const unbilledCount = getUnbilledTenantsForMonth(targetMonth, tenant).length;

    // 1. Billed
    document.getElementById('stat-billed-amt').textContent = API.formatINR(netBilled);
    const billedMeta = [`${scopedBills.length} ${scopedBills.length === 1 ? 'bill' : 'bills'}`];
    if (!isAllMonths && carriedIn > 0) billedMeta.push(`+${API.formatINR(carriedIn)} prev bal`);
    if (unbilledCount > 0) billedMeta.push(`${unbilledCount} unbilled (${formatShortMonth(targetMonth)})`);
    document.getElementById('stat-billed-sub').textContent = billedMeta.join(' · ');

    // 2. Received
    document.getElementById('stat-received-amt').textContent = API.formatINR(receivedAmt);
    const denom = (!isAllMonths && carriedIn > 0) ? (netBilled + carriedIn) : netBilled;
    const pct = denom > 0 ? Math.min(100, Math.round((receivedAmt / denom) * 100)) : 0;
    const barEl = document.getElementById('stat-received-bar');
    barEl.style.width = `${pct}%`;
    barEl.className = 'dash-progress-fill ' + (pct >= 85 ? 'good' : (pct >= 50 ? 'warn' : 'low'));
    document.getElementById('stat-received-sub').textContent =
      `${scopedPayments.length} ${scopedPayments.length === 1 ? 'payment' : 'payments'}${denom > 0 ? ` · ${pct}% collected` : ''}`;

    // 3. Pending
    const pendEl = document.getElementById('stat-pending-amt');
    pendEl.textContent = API.formatINR(pendingAmt);
    pendEl.className = 'stat-value amount-inr ' + (overdueBills.length > 0 ? 'danger' : (pendingAmt > 0 ? 'warning' : 'success'));
    const pendMeta = [];
    if (overdueBills.length > 0) {
      const oldest = Math.max(...overdueBills.map((b) => daysPastDue(b.due_date) || 0));
      pendMeta.push(`${overdueBills.length} overdue (${oldest}d)`);
    } else if (pendingAmt > 0) {
      pendMeta.push('Within due date');
    } else {
      pendMeta.push('All settled');
    }
    if (draftCount > 0) pendMeta.push(`${draftCount} draft`);
    document.getElementById('stat-pending-sub').textContent = pendMeta.join(' · ');

    // 4. Context Card: Active Tenants Overview OR Selected Tenant Rent + Deposit
    const fourthLabel = document.getElementById('stat-fourth-label');
    const fourthVal = document.getElementById('stat-fourth-val');
    const fourthSub = document.getElementById('stat-fourth-sub');

    if (tenant) {
      fourthLabel.textContent = 'Monthly Rent + Deposit';
      fourthVal.textContent = API.formatINR(effectiveRent(tenant));
      fourthVal.className = 'stat-value amount-inr';
      const tCredits = cached.creditNotes.filter((c) => c.tenant_id === tenant.id);
      const tCredAmt = tCredits.reduce((s, c) => s + (c.amount || 0), 0);
      fourthSub.textContent = `Deposit ${API.formatINR(tenant.security_deposit || 0)}` +
        (tCredAmt > 0 ? ` · Credit ${API.formatINR(tCredAmt)}` : '');
    } else {
      fourthLabel.textContent = 'Active Tenants';
      fourthVal.textContent = String(cached.activeTenants.length);
      fourthVal.className = 'stat-value';
      const credAmt = cached.creditNotes.reduce((s, c) => s + (c.amount || 0), 0);
      fourthSub.textContent = `${cached.properties.length} ${cached.properties.length === 1 ? 'property' : 'properties'}` +
        (cached.creditNotes.length > 0 ? ` · ${cached.creditNotes.length} credits (${API.formatINR(credAmt)})` : '');
    }
  }

  function renderBreakdowns(scope) {
    const { scopedBills } = scope;

    let rentAmt = 0;
    let ebUnits = 0;
    let ebAmt = 0;
    let ebBills = 0;
    let waterUnits = 0;
    let waterAmt = 0;
    let waterBills = 0;
    let maintAmt = 0;
    let maintBills = 0;
    let discAmt = 0;
    let discBills = 0;
    let extraAmt = 0;

    for (const b of scopedBills) {
      rentAmt += (b.rent || 0);

      const bEbUnits = (b.eb_units || 0) > 0
        ? b.eb_units
        : Math.max(0, (b.eb_curr_reading || 0) - (b.eb_prev_reading || 0));
      const bEbAmt = b.eb_amount || 0;
      ebUnits += bEbUnits;
      ebAmt += bEbAmt;
      if (bEbUnits > 0 || bEbAmt > 0) ebBills++;

      const bWaterUnits = (b.water_units || 0) > 0
        ? b.water_units
        : (b.water_mode === 'unit' ? Math.max(0, (b.water_curr_reading || 0) - (b.water_prev_reading || 0)) : 0);
      const bWaterAmt = b.water_amount || 0;
      waterUnits += bWaterUnits;
      waterAmt += bWaterAmt;
      if (bWaterUnits > 0 || bWaterAmt > 0) waterBills++;

      const bMaint = b.maintenance_charge || 0;
      maintAmt += bMaint;
      if (bMaint > 0) maintBills++;

      const bDisc = b.discount_amount || 0;
      discAmt += bDisc;
      if (bDisc > 0) discBills++;

      extraAmt += (b.extra_charge || 0);
    }

    const metaParts = [`Rent ${API.formatINR(rentAmt)}`];
    if (extraAmt > 0) metaParts.push(`Extra ${API.formatINR(extraAmt)}`);
    document.getElementById('dash-breakdown-meta').textContent = metaParts.join(' · ');

    const cleanEb = Math.round(ebUnits * 100) / 100;
    document.getElementById('stat-bd-eb-units').textContent = `${formatUnits(cleanEb)} ${cleanEb === 1 ? 'unit' : 'units'}`;
    document.getElementById('stat-bd-eb-sub').textContent =
      `Amount ${API.formatINR(ebAmt)}${ebBills > 0 ? ` · ${ebBills} ${ebBills === 1 ? 'bill' : 'bills'}` : ''}`;

    document.getElementById('stat-bd-water-amt').textContent = API.formatINR(waterAmt);
    document.getElementById('stat-bd-water-sub').textContent = waterBills > 0
      ? `${waterUnits > 0 ? `${formatUnits(waterUnits)} units · ` : ''}${waterBills} ${waterBills === 1 ? 'bill' : 'bills'}`
      : 'No water charges';

    document.getElementById('stat-bd-maint-amt').textContent = API.formatINR(maintAmt);
    document.getElementById('stat-bd-maint-sub').textContent = maintBills > 0
      ? `${maintBills} ${maintBills === 1 ? 'bill' : 'bills'}`
      : 'No maintenance charges';

    document.getElementById('stat-bd-disc-amt').textContent = API.formatINR(discAmt);
    document.getElementById('stat-bd-disc-sub').textContent = discBills > 0
      ? `${discBills} discounted ${discBills === 1 ? 'bill' : 'bills'}`
      : 'No discounts';
  }

  return {
    init,
    loadStats,
    toggleDropdown,
    filterTenantMenu,
    onMonthChange,
    onTenantChange,
  };
})();
