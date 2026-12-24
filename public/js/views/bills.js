/* RentBill — Bills & Collections Module (with EB & Water) */

var AppBills = window.AppBills = (() => {
  let previewMonth = '';
  let previewItems = [];
  let batchSubmitting = false;
  let allBills = [];
  let billLimit = 20;
  let billOffset = 0;
  let billTotal = 0;
  let billSearchTimer = null;
  let cachedTenants = [];
  let cachedSettings = {};
  let activeShareTarget = { billId: null, phone: '', email: '' };
  let currentBillPDFTitle = '';

  const round2 = (v) => Math.round((Number(v) || 0) * 100) / 100;
  const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

  function formatShortMonth(ym) {
    const s = String(ym || '').trim();
    const m = /^(\d{4})-(\d{2})$/.exec(s);
    if (!m) return s;
    const idx = parseInt(m[2], 10) - 1;
    return (idx >= 0 && idx <= 11) ? `${SHORT_MONTHS[idx]} ${m[1]}` : s;
  }

  function formatShortDate(dt) {
    const s = String(dt || '').trim().slice(0, 10);
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
    if (!m) return s;
    const idx = parseInt(m[2], 10) - 1;
    return (idx >= 0 && idx <= 11) ? `${m[3]} ${SHORT_MONTHS[idx]} ${m[1]}` : s;
  }

  function todayLocalISO() {
    const now = new Date();
    return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
  }

  function defaultBillingMonth() {
    const now = new Date();
    const prev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    return `${prev.getFullYear()}-${String(prev.getMonth() + 1).padStart(2, '0')}`;
  }

  function defaultCurrentMonthDueDate(settings = {}) {
    const now = new Date();
    const y = now.getFullYear();
    const m = now.getMonth();
    const rawDay = parseInt(settings.due_date_day || '5', 10);
    const dueDay = (rawDay >= 1 && rawDay <= 31) ? rawDay : 5;
    const lastDay = new Date(y, m + 1, 0).getDate();
    return `${y}-${String(m + 1).padStart(2, '0')}-${String(Math.min(dueDay, lastDay)).padStart(2, '0')}`;
  }

  let previewListenersBound = false;
  let footerListenersBound = false;

  function closeFooterMenus() {
    document.querySelectorAll('#bd-footer .bd-menu-wrap.open').forEach((wrap) => {
      wrap.classList.remove('open');
      const trig = wrap.querySelector('[data-bd-menu]');
      if (trig) trig.setAttribute('aria-expanded', 'false');
    });
  }

  function bindFooterListeners() {
    if (footerListenersBound) return;
    footerListenersBound = true;
    document.addEventListener('click', (e) => {
      if (!e.target.closest('#bd-footer .bd-menu-wrap')) {
        closeFooterMenus();
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') closeFooterMenus();
    });
  }

  function bindPreviewListeners() {
    bindFooterListeners();
    if (previewListenersBound) return;
    const readyList = document.getElementById('preview-ready-list');
    if (!readyList) return;
    previewListenersBound = true;
    readyList.addEventListener('change', (e) => {
      const target = e.target;
      const tid = parseInt(target.dataset?.tenant || '', 10);
      if (!tid) return;
      if (target.classList.contains('preview-check')) {
        onPreviewCheckChange(tid);
      } else if (target.dataset.batchRole === 'water-mode') {
        togglePreviewWaterMode(tid);
      }
    });
    readyList.addEventListener('input', (e) => {
      const target = e.target;
      const tid = parseInt(target.dataset?.tenant || '', 10);
      if (!tid || target.dataset.batchRole !== 'calc') return;
      updatePreviewRow(tid);
    });
  }

  async function init() {
    bindPreviewListeners();
    const batchMonthEl = document.getElementById('batch-month');
    if (!batchMonthEl.value) {
      batchMonthEl.value = defaultBillingMonth();
    }
    previewMonth = batchMonthEl.value;
    await loadBills();
  }

  async function onBatchMonthChange() {
    const wrap = document.getElementById('batch-preview-wrap');
    if (wrap && wrap.style.display !== 'none') {
      await loadPreview();
    } else {
      previewItems = [];
      previewMonth = document.getElementById('batch-month')?.value || '';
    }
  }

  function closePreview() {
    const wrap = document.getElementById('batch-preview-wrap');
    if (wrap) wrap.style.display = 'none';
  }

  async function loadPreview() {
    const monthInput = document.getElementById('batch-month');
    previewMonth = monthInput.value;
    if (!previewMonth) {
      App.showToast('Select a billing month (YYYY-MM)', 'error');
      return;
    }

    try {
      previewItems = (await API.getBatchPreview(previewMonth)) || [];
      document.getElementById('preview-title').textContent = `Batch Bills — ${formatShortMonth(previewMonth)}`;
      const batchIssueEl = document.getElementById('batch-issue-date');
      if (batchIssueEl && !batchIssueEl.value) {
        batchIssueEl.value = todayLocalISO();
      }
      renderPreview();
      document.getElementById('batch-preview-wrap').style.display = 'block';
    } catch (err) {
      App.showToast('Preview failed: ' + err.message, 'error');
    }
  }

  function renderPreview() {
    const readyList = document.getElementById('preview-ready-list');
    const billedWrap = document.getElementById('preview-billed-wrap');
    const billedLabel = document.getElementById('preview-billed-label');
    const billedChips = document.getElementById('preview-billed-chips');
    readyList.innerHTML = '';
    billedChips.innerHTML = '';

    if (previewItems.length === 0) {
      readyList.innerHTML = `<div class="batch-empty">No active tenants found for ${escapeHtml(formatShortMonth(previewMonth))}.</div>`;
      billedWrap.style.display = 'none';
      updateBatchSummary();
      return;
    }

    const readyItems = previewItems.filter((i) => !i.already_billed);
    const billedItems = previewItems.filter((i) => i.already_billed);

    if (readyItems.length === 0) {
      readyList.innerHTML = `<div class="batch-empty">All ${billedItems.length} active ${billedItems.length === 1 ? 'tenant is' : 'tenants are'} already billed for ${escapeHtml(formatShortMonth(previewMonth))}.</div>`;
    }

    for (const item of readyItems) {
      const tid = item.tenant_id;
      const wm = item.water_mode || 'fixed';
      const hasArrears = (item.previous_balance || 0) > 0;

      const card = document.createElement('div');
      card.className = 'batch-item';
      card.id = `batch-item-${tid}`;
      card.innerHTML = `
        <div class="batch-item-head">
          <label class="batch-item-title">
            <input type="checkbox" class="preview-check" data-tenant="${tid}" checked>
            <strong>${escapeHtml(item.tenant_name)}</strong>
            ${item.property_name ? `<span class="batch-item-prop">${escapeHtml(item.property_name)}</span>` : ''}
          </label>
          <div class="batch-item-totals">
            <span>Rent ${API.formatINR(item.rent || 0)}</span>
            ${hasArrears ? `<span class="batch-arrear-tag">+ Arrears ${API.formatINR(item.previous_balance)}</span>` : ''}
            <span class="batch-due-pill">Due: <strong id="prev-total-${tid}">${API.formatINR(item.total_due || 0)}</strong></span>
            <span class="status-badge status-SENT">Ready</span>
          </div>
        </div>
        <div class="batch-fields-grid">
          <div class="batch-field-box">
            <div class="batch-field-top">
              <span>Electricity (EB)</span>
              <span class="batch-calc" id="eb-calc-${tid}">0 u = ₹0.00</span>
            </div>
            <div class="batch-input-row-3">
              <label class="batch-mini-field">
                <span>Prev</span>
                <input type="number" id="eb-prev-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${item.eb_prev_reading || 0}" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Curr</span>
                <input type="number" id="eb-curr-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" placeholder="Curr" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Rate ₹/u</span>
                <input type="number" id="eb-rate-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${API.paiseToRupees(item.eb_rate || 0)}" step="0.01" min="0">
              </label>
            </div>
          </div>

          <div class="batch-field-box">
            <div class="batch-field-top">
              <span style="display:inline-flex;align-items:center;gap:0.4rem;">
                <span>Water</span>
                <select id="w-mode-${tid}" data-tenant="${tid}" data-batch-role="water-mode" class="batch-water-select">
                  <option value="fixed" ${wm === 'fixed' ? 'selected' : ''}>Fixed</option>
                  <option value="unit" ${wm === 'unit' ? 'selected' : ''}>Unit</option>
                </select>
              </span>
              <span class="batch-calc" id="w-calc-${tid}">${wm === 'fixed' ? `Fixed: ${API.formatINR(item.water_fixed || 0)}` : '0 u = ₹0.00'}</span>
            </div>
            <div id="w-fixed-wrap-${tid}" style="display:${wm === 'fixed' ? 'block' : 'none'};">
              <label class="batch-mini-field">
                <span>Fixed Amount ₹</span>
                <input type="number" id="w-fixed-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${API.paiseToRupees(item.water_fixed || 0)}" step="0.01" min="0">
              </label>
            </div>
            <div id="w-unit-wrap-${tid}" class="batch-input-row-3" style="display:${wm === 'unit' ? 'grid' : 'none'};">
              <label class="batch-mini-field">
                <span>Prev</span>
                <input type="number" id="w-prev-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${item.water_prev_reading || 0}" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Curr</span>
                <input type="number" id="w-curr-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" placeholder="Curr" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Rate ₹/u</span>
                <input type="number" id="w-rate-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${API.paiseToRupees(item.water_rate || 0)}" step="0.01" min="0">
              </label>
            </div>
          </div>

          <div class="batch-field-box">
            <div class="batch-field-top">
              <span>Adjustments</span>
            </div>
            <div class="batch-input-row-3">
              <label class="batch-mini-field">
                <span>Maint ₹</span>
                <input type="number" id="maint-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="${API.paiseToRupees(item.maintenance_charge || 0)}" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Discount ₹</span>
                <input type="number" id="disc-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="0" step="0.01" min="0">
              </label>
              <label class="batch-mini-field">
                <span>Extra Fee ₹</span>
                <input type="number" id="extra-${tid}" data-tenant="${tid}" data-batch-role="calc" class="form-input batch-input" value="0" step="0.01" min="0">
              </label>
            </div>
            <input type="text" id="extra-note-${tid}" class="form-input batch-note-input" placeholder="Extra fee reason (optional)">
          </div>
        </div>
      `;
      readyList.appendChild(card);
    }

    if (billedItems.length > 0) {
      billedWrap.style.display = 'block';
      billedLabel.textContent = `Already Billed (${billedItems.length})`;
      billedChips.innerHTML = billedItems
        .map((i) => `<span class="batch-billed-chip">${escapeHtml(i.tenant_name)}${i.property_name ? ` (${escapeHtml(i.property_name)})` : ''} · Billed ✓</span>`)
        .join('');
    } else {
      billedWrap.style.display = 'none';
    }

    updateBatchSummary();
  }

  function togglePreviewWaterMode(tid) {
    const mode = document.getElementById(`w-mode-${tid}`).value;
    const fixedWrap = document.getElementById(`w-fixed-wrap-${tid}`);
    const unitWrap = document.getElementById(`w-unit-wrap-${tid}`);
    if (fixedWrap) fixedWrap.style.display = mode === 'fixed' ? 'block' : 'none';
    if (unitWrap) unitWrap.style.display = mode === 'unit' ? 'grid' : 'none';
    updatePreviewRow(tid);
  }

  function computePreviewRowValues(item) {
    const tid = item.tenant_id;
    const ebPrev = parseFloat(document.getElementById(`eb-prev-${tid}`)?.value) || 0;
    const ebCurrRaw = document.getElementById(`eb-curr-${tid}`)?.value;
    const ebCurr = ebCurrRaw !== '' && ebCurrRaw !== undefined ? (parseFloat(ebCurrRaw) || 0) : 0;
    const ebRate = parseFloat(document.getElementById(`eb-rate-${tid}`)?.value) || 0;
    const ebError = ebCurrRaw !== '' && ebCurrRaw !== undefined && ebCurr > 0 && ebCurr < ebPrev;
    const ebUnits = ebCurr > ebPrev ? round2(ebCurr - ebPrev) : 0;
    const ebAmount = round2(ebUnits * ebRate);

    const waterMode = document.getElementById(`w-mode-${tid}`)?.value || item.water_mode || 'fixed';
    let waterPrev = 0, waterCurr = 0, waterUnits = 0, waterRate = 0, waterAmount = 0, waterError = false;
    if (waterMode === 'unit') {
      waterPrev = parseFloat(document.getElementById(`w-prev-${tid}`)?.value) || 0;
      const wCurrRaw = document.getElementById(`w-curr-${tid}`)?.value;
      waterCurr = wCurrRaw !== '' && wCurrRaw !== undefined ? (parseFloat(wCurrRaw) || 0) : 0;
      waterRate = parseFloat(document.getElementById(`w-rate-${tid}`)?.value) || 0;
      waterError = wCurrRaw !== '' && wCurrRaw !== undefined && waterCurr > 0 && waterCurr < waterPrev;
      waterUnits = waterCurr > waterPrev ? round2(waterCurr - waterPrev) : 0;
      waterAmount = round2(waterUnits * waterRate);
    } else {
      waterAmount = round2(parseFloat(document.getElementById(`w-fixed-${tid}`)?.value) || 0);
    }

    const maintenanceCharge = round2(parseFloat(document.getElementById(`maint-${tid}`)?.value) || 0);
    const extraCharge = round2(parseFloat(document.getElementById(`extra-${tid}`)?.value) || 0);
    const extraChargeNote = (document.getElementById(`extra-note-${tid}`)?.value || '').trim();
    const discount = parseFloat(document.getElementById(`disc-${tid}`)?.value) || 0;
    const itemRent = API.paiseToRupees(item.rent || 0);
    const itemPrev = API.paiseToRupees(item.previous_balance || 0);
    const total = Math.max(0, round2(itemRent + maintenanceCharge + ebAmount + waterAmount + extraCharge + itemPrev - discount));
    return {
      maintenanceCharge,
      ebPrev, ebCurr, ebUnits, ebRate, ebAmount, ebError,
      waterMode, waterPrev, waterCurr, waterUnits, waterRate, waterAmount, waterError,
      extraCharge, extraChargeNote,
      discount, total,
    };
  }

  function updatePreviewRow(tid) {
    const item = previewItems.find((i) => i.tenant_id === tid);
    if (!item) return;
    const v = computePreviewRowValues(item);

    const ebInfo = document.getElementById(`eb-calc-${tid}`);
    const ebCurrInput = document.getElementById(`eb-curr-${tid}`);
    if (v.ebError) {
      ebInfo.textContent = 'Curr < Prev!';
      ebInfo.style.color = 'var(--danger)';
      if (ebCurrInput) ebCurrInput.classList.add('is-invalid');
    } else {
      ebInfo.textContent = `${v.ebUnits} u = ${API.formatRupees(v.ebAmount)}`;
      ebInfo.style.color = 'var(--text-muted)';
      if (ebCurrInput) ebCurrInput.classList.remove('is-invalid');
    }

    const wInfo = document.getElementById(`w-calc-${tid}`);
    const wCurrInput = document.getElementById(`w-curr-${tid}`);
    if (v.waterMode === 'unit') {
      if (v.waterError) {
        wInfo.textContent = 'Curr < Prev!';
        wInfo.style.color = 'var(--danger)';
        if (wCurrInput) wCurrInput.classList.add('is-invalid');
      } else {
        wInfo.textContent = `${v.waterUnits} u = ${API.formatRupees(v.waterAmount)}`;
        wInfo.style.color = 'var(--text-muted)';
        if (wCurrInput) wCurrInput.classList.remove('is-invalid');
      }
    } else {
      wInfo.textContent = `Fixed: ${API.formatRupees(v.waterAmount)}`;
      wInfo.style.color = 'var(--text-muted)';
      if (wCurrInput) wCurrInput.classList.remove('is-invalid');
    }

    const card = document.getElementById(`batch-item-${tid}`);
    if (card) card.classList.toggle('is-invalid', v.ebError || v.waterError);

    document.getElementById(`prev-total-${tid}`).textContent = API.formatRupees(v.total);
    updateBatchSummary();
  }

  function updateBatchSummary() {
    const summaryEl = document.getElementById('preview-summary');
    const selectAllEl = document.getElementById('preview-select-all');
    const genBtn = document.getElementById('btn-batch-generate-selected');
    const readyItems = previewItems.filter((i) => !i.already_billed);
    const billedCount = previewItems.length - readyItems.length;

    let selectedCount = 0;
    let totalDue = 0;
    document.querySelectorAll('.preview-check').forEach((cb) => {
      const tid = parseInt(cb.dataset.tenant, 10);
      const card = document.getElementById(`batch-item-${tid}`);
      if (card) card.classList.toggle('is-skipped', !cb.checked);
      if (!cb.checked) return;
      selectedCount++;
      const item = readyItems.find((i) => i.tenant_id === tid);
      if (item) totalDue += computePreviewRowValues(item).total;
    });

    if (summaryEl) {
      if (readyItems.length === 0) {
        summaryEl.textContent = billedCount > 0
          ? `${billedCount} already billed · 0 ready`
          : 'No active tenants';
      } else {
        const parts = [`${selectedCount}/${readyItems.length} ready selected`];
        if (billedCount > 0) parts.push(`${billedCount} already billed`);
        parts.push(`Batch Total: ${API.formatRupees(totalDue)}`);
        summaryEl.textContent = parts.join(' · ');
      }
    }

    if (selectAllEl) {
      selectAllEl.disabled = readyItems.length === 0;
      selectAllEl.checked = readyItems.length > 0 && selectedCount === readyItems.length;
      selectAllEl.indeterminate = selectedCount > 0 && selectedCount < readyItems.length;
    }

    if (genBtn) {
      genBtn.disabled = batchSubmitting || selectedCount === 0;
      genBtn.textContent = batchSubmitting
        ? 'Generating...'
        : (selectedCount > 0 ? `Generate Selected (${selectedCount})` : 'Generate Selected');
    }
  }

  function onPreviewCheckChange() {
    updateBatchSummary();
  }

  function toggleAllPreview(checked) {
    document.querySelectorAll('.preview-check').forEach((cb) => {
      cb.checked = checked;
    });
    updateBatchSummary();
  }

  function validateBatchRows(selectedTids) {
    for (const tid of selectedTids) {
      const item = previewItems.find((i) => i.tenant_id === tid);
      if (!item) continue;
      const v = computePreviewRowValues(item);
      if (v.ebError) {
        App.showToast(`EB reading error for ${item.tenant_name}: Curr cannot be less than Prev`, 'error');
        document.getElementById(`eb-curr-${tid}`)?.focus();
        return false;
      }
      if (v.waterError) {
        App.showToast(`Water reading error for ${item.tenant_name}: Curr cannot be less than Prev`, 'error');
        document.getElementById(`w-curr-${tid}`)?.focus();
        return false;
      }
    }
    return true;
  }

  function buildBatchEntryFromRow(item) {
    const v = computePreviewRowValues(item);
    return {
      tenant_id: item.tenant_id,
      rent: item.rent || 0,
      maintenance_charge: API.rupeesToPaise(v.maintenanceCharge),
      eb_prev_reading: v.ebPrev,
      eb_curr_reading: v.ebCurr,
      eb_units: v.ebUnits,
      eb_rate: API.rupeesToPaise(v.ebRate),
      eb_amount: API.rupeesToPaise(v.ebAmount),
      water_mode: v.waterMode,
      water_prev_reading: v.waterPrev,
      water_curr_reading: v.waterCurr,
      water_units: v.waterUnits,
      water_rate: API.rupeesToPaise(v.waterRate),
      water_amount: API.rupeesToPaise(v.waterAmount),
      extra_charge: API.rupeesToPaise(v.extraCharge),
      extra_charge_note: v.extraChargeNote,
      discount_amount: API.rupeesToPaise(v.discount),
      notes: '',
    };
  }

  async function createBatchSelected() {
    if (batchSubmitting) return;
    if (!previewMonth) {
      App.showToast('Select a month first', 'error');
      return;
    }
    const selectedTids = [];
    const entries = [];
    document.querySelectorAll('.preview-check:checked').forEach((cb) => {
      const tid = parseInt(cb.dataset.tenant, 10);
      const item = previewItems.find((i) => i.tenant_id === tid);
      if (!item) return;
      selectedTids.push(tid);
      entries.push(buildBatchEntryFromRow(item));
    });

    if (entries.length === 0) {
      App.showToast('No ready tenants selected', 'warning');
      return;
    }
    if (!validateBatchRows(selectedTids)) return;
    const issueDate = document.getElementById('batch-issue-date')?.value || '';
    await submitBatch(previewMonth, entries, issueDate);
  }

  async function submitBatch(month, entries, issueDate = '') {
    batchSubmitting = true;
    updateBatchSummary();
    try {
      const result = await API.batchCreateBills(month, entries, issueDate);
      const createdCount = (result.created || []).length;
      const skippedCount = (result.skipped || []).length;
      App.showToast(`Generated ${createdCount} bill(s), skipped ${skippedCount}`, 'success');
      document.getElementById('batch-preview-wrap').style.display = 'none';
      await loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Batch create failed: ' + err.message, 'error');
    } finally {
      batchSubmitting = false;
      updateBatchSummary();
    }
  }

  function syncMonthFilterUI() {
    const monthEl = document.getElementById('bill-month-filter');
    const groupEl = document.getElementById('bill-month-group');
    const allBtn = document.getElementById('btn-bill-all-months');
    const hasMonth = Boolean(monthEl && monthEl.value);
    if (monthEl) monthEl.classList.toggle('is-empty', !hasMonth);
    if (groupEl) groupEl.classList.toggle('has-month', hasMonth);
    if (allBtn) {
      allBtn.classList.toggle('active', !hasMonth);
      allBtn.setAttribute('aria-pressed', hasMonth ? 'false' : 'true');
    }
  }

  async function clearMonthFilter() {
    const monthEl = document.getElementById('bill-month-filter');
    if (monthEl) monthEl.value = '';
    syncMonthFilterUI();
    billOffset = 0;
    await loadBills();
  }

  function onFilterChange() {
    billOffset = 0;
    loadBills();
  }

  function onSearchInput() {
    clearTimeout(billSearchTimer);
    billSearchTimer = setTimeout(() => {
      billOffset = 0;
      loadBills();
    }, 220);
  }

  async function loadBills() {
    syncMonthFilterUI();
    try {
      const monthFilter = document.getElementById('bill-month-filter')?.value || '';
      const search = (document.getElementById('bill-search')?.value || '').trim();
      const statusEl = document.getElementById('bill-status-filter');
      const statuses = window.AppSelect ? AppSelect.getValues(statusEl) : (statusEl?.value ? [statusEl.value] : []);

      const res = await API.getBillsPaged({
        month: monthFilter,
        q: search,
        statuses,
        limit: billLimit,
        offset: billOffset,
      });
      allBills = res.items || [];
      billTotal = res.total || 0;
      if (allBills.length === 0 && billTotal > 0 && billOffset > 0) {
        billOffset = Math.max(0, Math.floor((billTotal - 1) / billLimit) * billLimit);
        return loadBills();
      }
      renderBills();
    } catch (err) {
      App.showToast('Failed to load bills: ' + err.message, 'error');
    }
  }

  function renderBills() {
    syncMonthFilterUI();
    const tbody = document.getElementById('bills-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    const search = (document.getElementById('bill-search')?.value || '').trim();
    const statusEl = document.getElementById('bill-status-filter');
    const statusFilters = window.AppSelect ? AppSelect.getValues(statusEl) : (statusEl?.value ? [statusEl.value] : []);
    const monthFilter = document.getElementById('bill-month-filter')?.value || '';

    const countEl = document.getElementById('bills-filter-count');
    if (countEl) {
      const monthTag = monthFilter ? formatShortMonth(monthFilter) : 'All Months';
      countEl.textContent = `${billTotal} ${billTotal === 1 ? 'bill' : 'bills'} · ${monthTag}`;
    }

    if (allBills.length === 0) {
      tbody.innerHTML = `<tr><td colspan="9" style="text-align:center;color:var(--text-muted);">${(search || statusFilters.length > 0 || monthFilter) ? 'No bills matching current filters.' : 'No bills found.'}</td></tr>`;
      App.renderPagination('bills-pagination', { total: 0 });
      return;
    }

    for (const b of allBills) {
      const balance = b.carried_to_bill_id ? 0 : Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
      const carriedTag = b.carried_to_bill_id
        ? `<div style="font-size:0.74rem;color:var(--text-muted);margin-top:0.15rem;">→ ${escapeHtml(b.carried_to_bill_number || 'Next bill')}</div>`
        : '';
      const extras = [];
      if (b.maintenance_charge > 0) extras.push(`Maint ${API.formatINR(b.maintenance_charge)}`);
      if (b.eb_amount > 0) extras.push(`EB ${API.formatINR(b.eb_amount)}`);
      if (b.water_amount > 0) extras.push(`Water ${API.formatINR(b.water_amount)}`);
      if (b.extra_charge > 0) extras.push(`${escapeHtml(b.extra_charge_note || 'Late Fee')} ${API.formatINR(b.extra_charge)}`);
      if (b.previous_balance > 0) extras.push(`Arr ${API.formatINR(b.previous_balance)}`);
      if (b.deposit_adjusted > 0) extras.push(`Dep -${API.formatINR(b.deposit_adjusted)}`);
      const vacateTag = b.bill_type === 'VACATE'
        ? ` <span class="status-badge status-VACATE" style="font-size:0.65rem;padding:0.1rem 0.4rem;">VACATE</span>`
        : '';

      const actions = [
        { label: 'View', icon: 'eye', tone: 'view', onClick: () => viewBill(b.id) },
      ];
      if (!b.carried_to_bill_id && b.status !== 'PAID') {
        actions.push({ label: 'Collect', icon: 'credit-card', tone: 'collect', onClick: () => openCollectionModal(b.id) });
      }
      actions.push({ label: 'Share', icon: 'share-2', tone: 'share', onClick: () => shareBill(b.id) });
      actions.push({ label: 'Print', icon: 'printer', tone: 'print', onClick: () => printBill(b.id) });
      if ((b.paid_amount || 0) === 0) {
        actions.push({ label: 'Delete', icon: 'trash-2', danger: true, onClick: () => deleteBill(b.id) });
      }

      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td><code>${escapeHtml(b.bill_number)}</code>${vacateTag}</td>
        <td>
          <strong>${escapeHtml(b.tenant_name || ('Tenant #' + b.tenant_id))}</strong>
          <div style="font-size:0.78rem;color:var(--text-muted);">${escapeHtml(b.property_name || '')}</div>
        </td>
        <td>${escapeHtml(b.billing_month)}</td>
        <td>
          <div class="amount-inr">${API.formatINR(b.rent || 0)}</div>
          ${extras.length ? `<div style="font-size:0.75rem;color:var(--text-muted);">${extras.join(' | ')}</div>` : ''}
        </td>
        <td class="amount-inr">${API.formatINR(b.total_amount || 0)}</td>
        <td class="amount-inr">${API.formatINR(b.paid_amount || 0)}</td>
        <td class="amount-inr"><strong>${API.formatINR(balance)}</strong></td>
        <td><span class="status-badge status-${escapeHtml(b.status)}">${escapeHtml(b.status)}</span>${carriedTag}</td>
        <td class="actions-cell">${App.actionMenuButton(actions)}</td>
      `;
      tbody.appendChild(tr);
    }
    App.refreshIcons();
    App.renderPagination('bills-pagination', {
      total: billTotal,
      limit: billLimit,
      offset: billOffset,
      onPageChange: (page) => {
        billOffset = (page - 1) * billLimit;
        loadBills();
      },
      onLimitChange: (sz) => {
        billLimit = sz;
        billOffset = 0;
        loadBills();
      },
    });
  }

  async function openNewBillModal() {
    const [tenants, settings] = await Promise.all([
      API.getTenants(),
      API.getSettings().catch(() => ({})),
    ]);
    cachedTenants = tenants || [];
    cachedSettings = settings || {};
    if (cachedTenants.length === 0) {
      App.showToast('Add an active tenant first', 'warning');
      return;
    }
    const sel = document.getElementById('nb-tenant');
    sel.innerHTML = cachedTenants.map((t) => `<option value="${t.id}">${escapeHtml(t.name)} (${escapeHtml(t.property_name || '')})</option>`).join('');
    document.getElementById('nb-month').value = document.getElementById('batch-month').value || defaultBillingMonth();
    document.getElementById('nb-extra').value = '0';
    document.getElementById('nb-extra-note').value = '';
    document.getElementById('nb-disc').value = '0';
    document.getElementById('nb-issue').value = todayLocalISO();
    document.getElementById('nb-due').value = defaultCurrentMonthDueDate(cachedSettings);
    document.getElementById('nb-notes').value = '';
    await onNewBillTenantChange();
    App.openModal('modal-new-bill');
  }

  async function onNewBillTenantChange() {
    const tid = parseInt(document.getElementById('nb-tenant').value);
    const t = cachedTenants.find((x) => x.id === tid);
    if (!t) return;

    let rent = t.rent || 0;
    if (rent <= 0 && t.property_id) {
      const props = (await API.getProperties()) || [];
      const prop = props.find((p) => p.id === t.property_id);
      if (prop) rent = prop.default_rent || 0;
    }
    document.getElementById('nb-rent').value = API.paiseToRupees(rent);
    document.getElementById('nb-maint').value = API.paiseToRupees(t.maintenance_charge || 0);

    const ebRate = t.eb_rate > 0 ? API.paiseToRupees(t.eb_rate) : (parseFloat(cachedSettings.default_eb_rate) || 0);
    document.getElementById('nb-eb-prev').value = t.eb_last_reading || 0;
    document.getElementById('nb-eb-curr').value = '';
    document.getElementById('nb-eb-rate').value = ebRate;
    document.getElementById('nb-eb-amount').value = '0';
    document.getElementById('nb-eb-units-info').textContent = 'Units: 0';

    const wMode = t.water_mode || cachedSettings.default_water_mode || 'fixed';
    const wFixed = t.water_fixed > 0 ? API.paiseToRupees(t.water_fixed) : (parseFloat(cachedSettings.default_water_fixed) || 0);
    const wRate = t.water_rate > 0 ? API.paiseToRupees(t.water_rate) : (parseFloat(cachedSettings.default_water_rate) || 0);
    document.getElementById('nb-water-mode').value = wMode;
    document.getElementById('nb-water-prev').value = t.water_last_reading || 0;
    document.getElementById('nb-water-curr').value = '';
    document.getElementById('nb-water-rate').value = wRate;
    document.getElementById('nb-water-amount').value = wMode === 'fixed' ? wFixed : 0;
    toggleNewBillWaterMode();

    try {
      const ledger = await API.getTenantLedger(tid);
      document.getElementById('nb-prev').value = API.paiseToRupees(ledger.outstanding || 0);
    } catch (_) {
      document.getElementById('nb-prev').value = API.paiseToRupees(t.opening_arrear || 0);
    }
    recalcNewBillTotals();
  }

  function recalcNewBillEB() {
    const prev = parseFloat(document.getElementById('nb-eb-prev').value) || 0;
    const currVal = document.getElementById('nb-eb-curr').value;
    const curr = currVal !== '' ? (parseFloat(currVal) || 0) : 0;
    const rate = parseFloat(document.getElementById('nb-eb-rate').value) || 0;
    const info = document.getElementById('nb-eb-units-info');
    if (curr > 0 && curr < prev) {
      info.textContent = 'Current reading cannot be less than previous reading';
      info.style.color = 'var(--danger)';
      return;
    }
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    info.textContent = `Units: ${units}`;
    if (units > 0 && rate > 0) {
      document.getElementById('nb-eb-amount').value = round2(units * rate);
    } else if (currVal !== '') {
      document.getElementById('nb-eb-amount').value = '0';
    }
    recalcNewBillTotals();
  }

  function toggleNewBillWaterMode() {
    const mode = document.getElementById('nb-water-mode').value;
    document.querySelectorAll('.nb-water-unit-col').forEach((el) => {
      el.style.display = mode === 'unit' ? 'block' : 'none';
    });
    const info = document.getElementById('nb-water-units-info');
    if (mode === 'unit') {
      recalcNewBillWater();
    } else {
      info.textContent = 'Fixed monthly water charge';
      info.style.color = 'var(--text-muted)';
      recalcNewBillTotals();
    }
  }

  function recalcNewBillWater() {
    const prev = parseFloat(document.getElementById('nb-water-prev').value) || 0;
    const currVal = document.getElementById('nb-water-curr').value;
    const curr = currVal !== '' ? (parseFloat(currVal) || 0) : 0;
    const rate = parseFloat(document.getElementById('nb-water-rate').value) || 0;
    const info = document.getElementById('nb-water-units-info');
    if (curr > 0 && curr < prev) {
      info.textContent = 'Current reading cannot be less than previous reading';
      info.style.color = 'var(--danger)';
      return;
    }
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    info.textContent = `Units: ${units}`;
    if (units > 0 && rate > 0) {
      document.getElementById('nb-water-amount').value = round2(units * rate);
    } else if (currVal !== '') {
      document.getElementById('nb-water-amount').value = '0';
    }
    recalcNewBillTotals();
  }

  function recalcNewBillTotals() {
    const rent = parseFloat(document.getElementById('nb-rent').value) || 0;
    const maint = parseFloat(document.getElementById('nb-maint').value) || 0;
    const eb = parseFloat(document.getElementById('nb-eb-amount').value) || 0;
    const water = parseFloat(document.getElementById('nb-water-amount').value) || 0;
    const prev = parseFloat(document.getElementById('nb-prev').value) || 0;
    const extra = parseFloat(document.getElementById('nb-extra').value) || 0;
    const disc = parseFloat(document.getElementById('nb-disc').value) || 0;
    const total = Math.max(0, round2(rent + maint + eb + water + prev + extra - disc));
    document.getElementById('nb-total-preview').textContent = API.formatRupees(total);
  }

  async function createSingleBill() {
    const tenant_id = parseInt(document.getElementById('nb-tenant').value);
    const t = cachedTenants.find((x) => x.id === tenant_id);
    const billing_month = document.getElementById('nb-month').value;
    const rent = API.rupeesToPaise(document.getElementById('nb-rent').value);
    const maintenance_charge = API.rupeesToPaise(document.getElementById('nb-maint').value);
    const eb_prev_reading = parseFloat(document.getElementById('nb-eb-prev').value) || 0;
    const eb_curr_reading = parseFloat(document.getElementById('nb-eb-curr').value) || 0;
    const eb_rate = API.rupeesToPaise(document.getElementById('nb-eb-rate').value);
    const eb_amount = API.rupeesToPaise(document.getElementById('nb-eb-amount').value);
    const water_mode = document.getElementById('nb-water-mode').value || 'fixed';
    const water_prev_reading = parseFloat(document.getElementById('nb-water-prev').value) || 0;
    const water_curr_reading = parseFloat(document.getElementById('nb-water-curr').value) || 0;
    const water_rate = API.rupeesToPaise(document.getElementById('nb-water-rate').value);
    const water_amount = API.rupeesToPaise(document.getElementById('nb-water-amount').value);
    const previous_balance = API.rupeesToPaise(document.getElementById('nb-prev').value);
    const extra_charge = API.rupeesToPaise(document.getElementById('nb-extra').value);
    const extra_charge_note = document.getElementById('nb-extra-note').value.trim();
    const discount_amount = API.rupeesToPaise(document.getElementById('nb-disc').value);
    const issue_date = document.getElementById('nb-issue').value;
    const due_date = document.getElementById('nb-due').value;
    const notes = document.getElementById('nb-notes').value.trim();

    if (!tenant_id || !billing_month) {
      App.showToast('Tenant and billing month are required', 'error');
      return;
    }

    try {
      await API.createBill({
        tenant_id,
        property_id: t ? t.property_id : 0,
        billing_month,
        issue_date,
        due_date,
        rent,
        maintenance_charge,
        eb_prev_reading,
        eb_curr_reading,
        eb_rate,
        eb_amount,
        water_mode,
        water_prev_reading,
        water_curr_reading,
        water_rate,
        water_amount,
        extra_charge,
        extra_charge_note,
        previous_balance,
        discount_amount,
        notes,
      });
      App.closeModal('modal-new-bill');
      App.showToast('Bill created', 'success');
      await loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function viewBill(id) {
    try {
      const [bill, payments, settings] = await Promise.all([
        API.getBill(id),
        API.getBillPayments(id),
        API.getSettings().catch(() => ({})),
      ]);
      const tenant = await API.getTenant(bill.tenant_id).catch(() => null);
      cachedSettings = settings || {};
      renderBillDetail(bill, payments || [], cachedSettings, tenant);
      App.openModal('modal-bill-detail');
    } catch (err) {
      App.showToast('Failed to load bill: ' + err.message, 'error');
    }
  }

  function renderBillDetail(bill, payments, settings, tenant = null) {
    const balance = bill.carried_to_bill_id ? 0 : Math.max(0, (bill.total_amount || 0) - (bill.paid_amount || 0));
    const isVacate = bill.bill_type === 'VACATE';
    document.getElementById('bd-title').textContent = isVacate
      ? `Vacate Settlement ${bill.bill_number}`
      : `Bill ${bill.bill_number}`;

    const upi = (tenant && tenant.payment_upi) ? tenant.payment_upi : (settings.landlord_upi || '');
    const bankParts = [];
    if (tenant && tenant.payment_account_holder) bankParts.push('A/C Name: ' + tenant.payment_account_holder);
    if (tenant && tenant.payment_bank_name) bankParts.push(tenant.payment_bank_name);
    if (tenant && tenant.payment_account_no) bankParts.push('A/C: ' + tenant.payment_account_no);
    if (tenant && tenant.payment_ifsc) bankParts.push('IFSC: ' + tenant.payment_ifsc);
    const bankLine = bankParts.length ? `<div class="invoice-meta">${escapeHtml(bankParts.join(' | '))}</div>` : '';

    const landlordHeader = settings.landlord_name
      ? `<div style="font-weight:800;font-size:1.1rem;">${escapeHtml(settings.landlord_name)}</div>
         <div class="invoice-meta">${escapeHtml(settings.landlord_phone || '')}${upi ? ' | UPI: ' + escapeHtml(upi) : ''}</div>${bankLine}`
      : `<div style="font-weight:800;font-size:1.1rem;">RentBill Statement</div>${upi ? `<div class="invoice-meta">UPI: ${escapeHtml(upi)}</div>` : ''}${bankLine}`;

    const displayStatus = bill.status === 'DRAFT' ? 'Pending' : (bill.status || '');
    const hasEB = (bill.eb_amount > 0 || bill.eb_units > 0 || bill.eb_curr_reading > 0);
    const hasWater = (bill.water_amount > 0 || bill.water_units > 0 || bill.water_curr_reading > 0);

    const ebBreakdownParts = [];
    if (bill.eb_curr_reading > 0 || bill.eb_prev_reading > 0) {
      ebBreakdownParts.push(`Meter: ${bill.eb_prev_reading} → ${bill.eb_curr_reading}`);
    }
    if (bill.eb_units > 0) {
      ebBreakdownParts.push(`Units: ${bill.eb_units} × ${API.formatINR(bill.eb_rate)}/u`);
    } else if (hasEB) {
      ebBreakdownParts.push('Fixed / Manual entry');
    }

    const waterIsUnit = bill.water_mode === 'unit';
    const waterBreakdownParts = [];
    if (waterIsUnit) {
      if (bill.water_curr_reading > 0 || bill.water_prev_reading > 0) {
        waterBreakdownParts.push(`Meter: ${bill.water_prev_reading} → ${bill.water_curr_reading}`);
      }
      if (bill.water_units > 0) {
        waterBreakdownParts.push(`Units: ${bill.water_units} × ${API.formatINR(bill.water_rate)}/u`);
      }
    }

    const paymentsHtml = payments.length > 0
      ? payments.map((p) => {
          const payAction = App.actionMenuButton([
            { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => AppCollections.openEditPayment(p.id, bill.id) },
            { label: 'Delete', icon: 'trash-2', danger: true, onClick: () => AppCollections.deletePayment(p.id, bill.id) },
          ]);
          return `
          <tr>
            <td>${escapeHtml(formatShortDate(p.payment_date))}</td>
            <td>${escapeHtml(p.payment_method)}</td>
            <td>${escapeHtml(p.reference_no || '-')}</td>
            <td class="amount-inr">${API.formatINR(p.amount)}</td>
            <td class="no-print actions-cell">${payAction}</td>
          </tr>`;
        }).join('')
      : `<tr><td colspan="5" style="text-align:center;color:var(--text-muted);">No payments recorded yet.</td></tr>`;

    document.getElementById('bd-body').innerHTML = `
      <div class="invoice-box" id="print-bill-sheet">
        <div class="invoice-top">
          <div>
            ${landlordHeader}
            <div style="margin-top:0.5rem;"><strong>Tenant:</strong> ${escapeHtml(bill.tenant_name || ('Tenant #' + bill.tenant_id))}</div>
            <div class="invoice-meta">Property: ${escapeHtml(bill.property_name || ('#' + bill.property_id))}</div>
          </div>
          <div style="text-align:right;">
            <div><code>${escapeHtml(bill.bill_number)}</code>${isVacate ? ` <span class="status-badge status-VACATE">VACATE</span>` : ''}</div>
            <div class="invoice-meta">${isVacate ? 'Settlement For' : 'Rent For'}: <strong>${escapeHtml(formatShortMonth(bill.billing_month))}</strong></div>
            ${isVacate && bill.vacate_date ? `<div class="invoice-meta">Vacate Date: <strong>${escapeHtml(formatShortDate(bill.vacate_date))}</strong></div>` : ''}
            <div class="invoice-meta">Issue: ${escapeHtml(formatShortDate(bill.issue_date))} | Due: <strong>${escapeHtml(formatShortDate(bill.due_date))}</strong></div>
            <div class="invoice-meta" style="margin-top:0.35rem;">Status: <span class="status-badge status-${escapeHtml(bill.status)}">${escapeHtml(displayStatus)}</span></div>
          </div>
        </div>

        <div class="invoice-row"><span>Monthly Rent</span><span class="amount-inr">${API.formatINR(bill.rent)}</span></div>
        ${bill.maintenance_charge > 0 ? `<div class="invoice-row"><span>Maintenance Charge</span><span class="amount-inr">${API.formatINR(bill.maintenance_charge)}</span></div>` : ''}
        ${hasEB ? `<div class="invoice-row invoice-row-breakdown"><div><div>Electricity (EB)</div><div class="invoice-sub">${escapeHtml(ebBreakdownParts.join(' | '))}</div></div><span class="amount-inr">${API.formatINR(bill.eb_amount)}</span></div>` : ''}
        ${hasWater ? `<div class="invoice-row invoice-row-breakdown"><div><div>Water (${waterIsUnit ? 'Unit' : 'Fixed'})</div>${waterBreakdownParts.length ? `<div class="invoice-sub">${escapeHtml(waterBreakdownParts.join(' | '))}</div>` : ''}</div><span class="amount-inr">${API.formatINR(bill.water_amount)}</span></div>` : ''}
        ${bill.extra_charge > 0 ? `<div class="invoice-row"><span>${escapeHtml(bill.extra_charge_note || 'Late Fee / Extra Charge')}</span><span class="amount-inr">${API.formatINR(bill.extra_charge)}</span></div>` : ''}
        <div class="invoice-row"><span>Previous Balance / Arrears</span><span class="amount-inr">${API.formatINR(bill.previous_balance)}</span></div>
        <div class="invoice-row"><span>Discount</span><span class="amount-inr">-${API.formatINR(bill.discount_amount)}</span></div>
        ${bill.deposit_adjusted > 0 ? `<div class="invoice-row"><span>Security Deposit Adjusted</span><span class="amount-inr" style="color:var(--success);">-${API.formatINR(bill.deposit_adjusted)}</span></div>` : ''}
        <div class="invoice-row total"><span>Total Due</span><span class="amount-inr">${API.formatINR(bill.total_amount)}</span></div>
        <div class="invoice-row amount-in-words"><span>Amount in words</span><span>${escapeHtml(API.amountInWords(bill.total_amount))}</span></div>
        ${bill.deposit_refund > 0 ? `<div class="invoice-row total" style="color:var(--success);"><span>Deposit Refundable to Tenant</span><span class="amount-inr">${API.formatINR(bill.deposit_refund)}</span></div>` : ''}
        <div class="invoice-row"><span>Paid Amount</span><span class="amount-inr" style="color:var(--success);">${API.formatINR(bill.paid_amount)}</span></div>
        <div class="invoice-row total"><span>Balance Due</span><span class="amount-inr" style="color:${balance > 0 ? 'var(--danger)' : 'var(--success)'};">${API.formatINR(balance)}</span></div>
        ${bill.carried_to_bill_id ? `<div class="invoice-meta" style="margin-top:0.5rem;"><strong>Carry-Forward:</strong> Unpaid balance rolled into <code>${escapeHtml(bill.carried_to_bill_number || 'next bill')}</code>${bill.status === 'PAID' ? ' (Settled)' : ''}.</div>` : ''}
        ${bill.notes ? `<div class="invoice-meta" style="margin-top:0.65rem;"><strong>Notes:</strong> ${escapeHtml(bill.notes)}</div>` : ''}
      </div>

      <div id="bd-edit-box" class="card no-print" style="display:none;margin-bottom:1rem;">
        <div class="card-title">Edit Bill</div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label" for="bde-rent">Rent (₹)</label>
            <input type="number" id="bde-rent" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.rent)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-maint">Maintenance (₹)</label>
            <input type="number" id="bde-maint" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.maintenance_charge || 0)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-prev">Previous Balance (₹)</label>
            <input type="number" id="bde-prev" class="form-input" step="0.01" value="${API.paiseToRupees(bill.previous_balance)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-disc">Discount (₹)</label>
            <input type="number" id="bde-disc" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.discount_amount)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-extra">Extra / Late Fee (₹)</label>
            <input type="number" id="bde-extra" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.extra_charge || 0)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-extra-note">Extra Fee Reason</label>
            <input type="text" id="bde-extra-note" class="form-input" placeholder="Optional e.g. Late fee" value="${escapeHtml(bill.extra_charge_note || '')}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label" for="bde-eb-prev">EB Prev</label>
            <input type="number" id="bde-eb-prev" class="form-input" step="0.01" min="0" value="${bill.eb_prev_reading || 0}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-eb-curr">EB Curr</label>
            <input type="number" id="bde-eb-curr" class="form-input" step="0.01" min="0" value="${bill.eb_curr_reading || 0}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-eb-rate">EB Rate</label>
            <input type="number" id="bde-eb-rate" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.eb_rate || 0)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-eb-amount">EB Amount (₹)</label>
            <input type="number" id="bde-eb-amount" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.eb_amount || 0)}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label" for="bde-w-mode">Water Mode</label>
            <select id="bde-w-mode" class="form-input">
              <option value="fixed" ${bill.water_mode !== 'unit' ? 'selected' : ''}>Fixed</option>
              <option value="unit" ${bill.water_mode === 'unit' ? 'selected' : ''}>Unit</option>
            </select>
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-w-prev">Water Prev</label>
            <input type="number" id="bde-w-prev" class="form-input" step="0.01" min="0" value="${bill.water_prev_reading || 0}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-w-curr">Water Curr</label>
            <input type="number" id="bde-w-curr" class="form-input" step="0.01" min="0" value="${bill.water_curr_reading || 0}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-w-rate">Water Rate</label>
            <input type="number" id="bde-w-rate" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.water_rate || 0)}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-w-amount">Water Amount (₹)</label>
            <input type="number" id="bde-w-amount" class="form-input" step="0.01" min="0" value="${API.paiseToRupees(bill.water_amount || 0)}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label" for="bde-issue">Issue Date</label>
            <input type="date" id="bde-issue" class="form-input" value="${escapeHtml((bill.issue_date || '').slice(0, 10))}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-due">Due Date</label>
            <input type="date" id="bde-due" class="form-input" value="${escapeHtml((bill.due_date || '').slice(0, 10))}">
          </div>
          <div class="form-group">
            <label class="form-label" for="bde-notes">Notes</label>
            <input type="text" id="bde-notes" class="form-input" value="${escapeHtml(bill.notes || '')}">
          </div>
        </div>
        <div class="toolbar">
          <button class="btn btn-sm btn-primary" id="bd-edit-save">Save Changes</button>
          <button class="btn btn-sm btn-outline" id="bd-edit-cancel">Cancel</button>
        </div>
      </div>

      <div class="section-title ${payments.length === 0 ? 'no-print' : ''}" style="margin-top:0.5rem;"><span>Payments Recorded</span></div>
      <div class="table-wrap ${payments.length === 0 ? 'no-print' : ''}">
        <table>
          <thead><tr><th>Date</th><th>Method</th><th>Ref #</th><th>Amount (₹)</th><th class="no-print">Actions</th></tr></thead>
          <tbody>${paymentsHtml}</tbody>
        </table>
      </div>
    `;

    ['bde-eb-prev', 'bde-eb-curr', 'bde-eb-rate'].forEach((id) => {
      document.getElementById(id)?.addEventListener('input', recalcEditEB);
    });
    ['bde-w-prev', 'bde-w-curr', 'bde-w-rate'].forEach((id) => {
      document.getElementById(id)?.addEventListener('input', recalcEditWater);
    });
    document.getElementById('bde-w-mode')?.addEventListener('change', recalcEditWater);
    document.getElementById('bd-edit-save')?.addEventListener('click', () => saveBillEdit(bill.id));
    document.getElementById('bd-edit-cancel')?.addEventListener('click', () => {
      const box = document.getElementById('bd-edit-box');
      if (box) box.style.display = 'none';
      document.getElementById('bd-btn-edit')?.classList.remove('active');
    });

    currentBillPDFTitle = `${bill.bill_number}${bill.tenant_name ? ' - ' + bill.tenant_name : ''}`;
    bindFooterListeners();
    const footerEl = document.getElementById('bd-footer');
    const isSettled = !bill.carried_to_bill_id && balance === 0;
    footerEl.innerHTML = `
      <div class="bd-footer-left">
        ${payments.length === 0 ? `<button type="button" class="btn btn-sm btn-ghost-danger" data-bd-act="delete" title="Delete bill"><span data-lucide="trash-2"></span><span>Delete</span></button>` : ''}
        <button type="button" class="btn btn-sm btn-outline" id="bd-btn-edit" data-bd-act="edit"><span data-lucide="pencil"></span><span>Edit</span></button>
        ${isSettled ? `<span class="bd-settled-pill"><span data-lucide="check-circle-2"></span><span>Paid in full</span></span>` : ''}
      </div>
      <div class="bd-footer-right">
        <div class="bd-menu-wrap">
          <button type="button" class="btn btn-sm btn-outline" data-bd-menu="print" aria-haspopup="menu" aria-expanded="false">
            <span data-lucide="printer"></span><span>Print</span><span data-lucide="chevron-down"></span>
          </button>
          <div class="bd-popover" role="menu">
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="print-pdf"><span data-lucide="file-down"></span><span>Print / Save PDF</span></button>
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="print-pos"><span data-lucide="receipt"></span><span>Thermal POS Receipt</span></button>
          </div>
        </div>
        <div class="bd-menu-wrap">
          <div class="bd-split-btn">
            <button type="button" class="btn btn-sm btn-success" data-bd-act="share-sms"><span data-lucide="message-square"></span><span>Send SMS</span></button>
            <button type="button" class="btn btn-sm btn-success bd-split-caret" data-bd-menu="share" aria-label="More share options" aria-haspopup="menu" aria-expanded="false"><span data-lucide="chevron-down"></span></button>
          </div>
          <div class="bd-popover" role="menu">
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="share-whatsapp"><span data-lucide="message-circle"></span><span>WhatsApp</span></button>
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="share-copy"><span data-lucide="copy"></span><span>Copy Bill Text</span></button>
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="share-email"><span data-lucide="mail"></span><span>Send Email</span></button>
            <button type="button" class="bd-popover-item" role="menuitem" data-bd-act="share-modal"><span data-lucide="sliders-horizontal"></span><span>Edit &amp; Share…</span></button>
          </div>
        </div>
        ${!bill.carried_to_bill_id && balance > 0 ? `<button type="button" class="btn btn-sm btn-primary bd-primary-cta" data-bd-act="collect"><span data-lucide="indian-rupee"></span><span>Record Payment</span></button>` : ''}
      </div>
    `;
    footerEl.onclick = (e) => {
      const menuBtn = e.target.closest('[data-bd-menu]');
      if (menuBtn) {
        e.stopPropagation();
        const wrap = menuBtn.closest('.bd-menu-wrap');
        const wasOpen = wrap && wrap.classList.contains('open');
        closeFooterMenus();
        if (wrap && !wasOpen) {
          wrap.classList.add('open');
          menuBtn.setAttribute('aria-expanded', 'true');
        }
        return;
      }
      const btn = e.target.closest('[data-bd-act]');
      if (!btn) return;
      closeFooterMenus();
      const act = btn.dataset.bdAct;
      if (act === 'delete') deleteBill(bill.id);
      else if (act === 'edit') {
        const box = document.getElementById('bd-edit-box');
        if (box) {
          const open = box.style.display !== 'block';
          box.style.display = open ? 'block' : 'none';
          document.getElementById('bd-btn-edit')?.classList.toggle('active', open);
          if (open) {
            box.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
            document.getElementById('bde-rent')?.focus();
          }
        }
      } else if (act === 'share-copy') quickShare(bill.id, 'copy');
      else if (act === 'share-email') quickShare(bill.id, 'email');
      else if (act === 'share-sms') quickShare(bill.id, 'sms');
      else if (act === 'share-whatsapp') quickShare(bill.id, 'whatsapp');
      else if (act === 'share-modal') shareBill(bill.id);
      else if (act === 'print-pdf') printPDF();
      else if (act === 'print-pos') printBill(bill.id);
      else if (act === 'collect') {
        App.closeModal('modal-bill-detail');
        openCollectionModal(bill.id);
      }
    };
    App.refreshIcons();
  }

  function recalcEditEB() {
    const prev = parseFloat(document.getElementById('bde-eb-prev').value) || 0;
    const curr = parseFloat(document.getElementById('bde-eb-curr').value) || 0;
    const rate = parseFloat(document.getElementById('bde-eb-rate').value) || 0;
    if (curr >= prev && curr > 0 && rate > 0) {
      document.getElementById('bde-eb-amount').value = round2((curr - prev) * rate);
    }
  }

  function recalcEditWater() {
    const mode = document.getElementById('bde-w-mode').value;
    if (mode !== 'unit') return;
    const prev = parseFloat(document.getElementById('bde-w-prev').value) || 0;
    const curr = parseFloat(document.getElementById('bde-w-curr').value) || 0;
    const rate = parseFloat(document.getElementById('bde-w-rate').value) || 0;
    if (curr >= prev && curr > 0 && rate > 0) {
      document.getElementById('bde-w-amount').value = round2((curr - prev) * rate);
    }
  }

  async function saveBillEdit(id) {
    const payload = {
      rent: API.rupeesToPaise(document.getElementById('bde-rent').value),
      maintenance_charge: API.rupeesToPaise(document.getElementById('bde-maint').value),
      eb_prev_reading: parseFloat(document.getElementById('bde-eb-prev').value) || 0,
      eb_curr_reading: parseFloat(document.getElementById('bde-eb-curr').value) || 0,
      eb_rate: API.rupeesToPaise(document.getElementById('bde-eb-rate').value),
      eb_amount: API.rupeesToPaise(document.getElementById('bde-eb-amount').value),
      water_mode: document.getElementById('bde-w-mode').value || 'fixed',
      water_prev_reading: parseFloat(document.getElementById('bde-w-prev').value) || 0,
      water_curr_reading: parseFloat(document.getElementById('bde-w-curr').value) || 0,
      water_rate: API.rupeesToPaise(document.getElementById('bde-w-rate').value),
      water_amount: API.rupeesToPaise(document.getElementById('bde-w-amount').value),
      extra_charge: API.rupeesToPaise(document.getElementById('bde-extra').value),
      extra_charge_note: document.getElementById('bde-extra-note').value.trim(),
      previous_balance: API.rupeesToPaise(document.getElementById('bde-prev').value),
      discount_amount: API.rupeesToPaise(document.getElementById('bde-disc').value),
      issue_date: document.getElementById('bde-issue').value,
      due_date: document.getElementById('bde-due').value,
      notes: document.getElementById('bde-notes').value.trim(),
    };
    try {
      await API.updateBill(id, payload);
      App.showToast('Bill updated', 'success');
      await viewBill(id);
      await loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function deleteBill(id) {
    if (!(await App.confirm('Soft-delete this bill? Any carried arrears will be restored to prior bills.', { title: 'Delete Bill', confirmLabel: 'Delete' }))) return;
    try {
      await API.deleteBill(id);
      App.closeModal('modal-bill-detail');
      App.showToast('Bill deleted', 'success');
      await loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function buildSharePayload(id) {
    const bill = await API.getBill(id);
    if (bill.status === 'DRAFT') {
      await API.sendBill(id);
    }
    const [settings, tenant] = await Promise.all([
      API.getSettings().catch(() => ({})),
      API.getTenant(bill.tenant_id).catch(() => null),
    ]);
    const balance = bill.carried_to_bill_id ? 0 : Math.max(0, (bill.total_amount || 0) - (bill.paid_amount || 0));
    const monthLabel = formatShortMonth(bill.billing_month);
    const dueLabel = formatShortDate(bill.due_date);
    const tenantName = bill.tenant_name || ('Tenant #' + bill.tenant_id);
    const propName = bill.property_name || ('#' + bill.property_id);

    const isVacate = bill.bill_type === 'VACATE';
    const lines = [
      `Hi ${tenantName},`,
      '',
      isVacate
        ? `Here is your final vacate settlement bill for ${monthLabel}:`
        : `Here is your rent bill for ${monthLabel}:`,
      '',
      `Bill No: ${bill.bill_number}`,
      `Property: ${propName}`,
      ...(isVacate && bill.vacate_date ? [`Vacate Date: ${formatShortDate(bill.vacate_date)}`] : []),
      `Due Date: ${dueLabel}`,
      '',
      'Bill Breakdown:',
      `- ${isVacate ? 'Final Rent' : 'Monthly Rent'}: ${API.formatINR(bill.rent)}`,
    ];

    if (bill.maintenance_charge > 0) {
      lines.push(`- Maintenance: ${API.formatINR(bill.maintenance_charge)}`);
    }
    if (bill.eb_amount > 0 || bill.eb_units > 0 || bill.eb_curr_reading > 0) {
      lines.push(`- Electricity (EB): ${API.formatINR(bill.eb_amount)}`);
      if (bill.eb_units > 0) {
        const meterPart = (bill.eb_curr_reading > 0 || bill.eb_prev_reading > 0)
          ? `Meter: ${bill.eb_prev_reading} to ${bill.eb_curr_reading} | `
          : '';
        lines.push(`  (${meterPart}${bill.eb_units} units at ${API.formatINR(bill.eb_rate)}/unit)`);
      }
    }
    if (bill.water_amount > 0 || bill.water_units > 0 || bill.water_curr_reading > 0) {
      const wType = bill.water_mode === 'unit' ? 'Unit' : 'Fixed';
      lines.push(`- Water (${wType}): ${API.formatINR(bill.water_amount)}`);
      if (bill.water_mode === 'unit' && bill.water_units > 0) {
        const meterPart = (bill.water_curr_reading > 0 || bill.water_prev_reading > 0)
          ? `Meter: ${bill.water_prev_reading} to ${bill.water_curr_reading} | `
          : '';
        lines.push(`  (${meterPart}${bill.water_units} units at ${API.formatINR(bill.water_rate)}/unit)`);
      }
    }
    if (bill.extra_charge > 0) {
      const extraLabel = bill.extra_charge_note || 'Late Fee / Extra Charge';
      lines.push(`- ${extraLabel}: ${API.formatINR(bill.extra_charge)}`);
    }
    if (bill.previous_balance > 0) {
      lines.push(`- Previous Pending Balance: ${API.formatINR(bill.previous_balance)}`);
    }
    if (bill.discount_amount > 0) {
      lines.push(`- Discount: -${API.formatINR(bill.discount_amount)}`);
    }
    if (bill.deposit_adjusted > 0) {
      lines.push(`- Security Deposit Adjusted: -${API.formatINR(bill.deposit_adjusted)}`);
    }

    lines.push('');
    lines.push(`Total Bill: ${API.formatINR(bill.total_amount)}`);
    lines.push(`Amount in words: ${API.amountInWords(bill.total_amount)}`);
    if (bill.deposit_refund > 0) {
      lines.push(`Deposit Refundable: ${API.formatINR(bill.deposit_refund)}`);
    }
    if (bill.paid_amount > 0) {
      lines.push(`Already Paid: ${API.formatINR(bill.paid_amount)}`);
    }
    if (bill.carried_to_bill_id) {
      const target = bill.carried_to_bill_number || 'next bill';
      const settledLabel = bill.status === 'PAID' ? ' (Settled)' : '';
      lines.push(`Note: Unpaid balance moved to ${target}${settledLabel}`);
    }
    lines.push(`Balance Due: ${API.formatINR(balance)}`);

    if (balance > 0) {
      const upi = (tenant && tenant.payment_upi) ? tenant.payment_upi : (settings.landlord_upi || '');
      const hasBank = !!(tenant && (tenant.payment_account_no || tenant.payment_bank_name || tenant.payment_account_holder));
      if (upi || hasBank) {
        lines.push('');
        lines.push('Payment Details:');
        if (upi) lines.push(`- UPI ID: ${upi}`);
        if (hasBank) {
          const acctParts = [];
          if (tenant.payment_account_holder) acctParts.push(`Account Holder: ${tenant.payment_account_holder}`);
          if (tenant.payment_bank_name) acctParts.push(`Bank: ${tenant.payment_bank_name}`);
          if (tenant.payment_account_no) acctParts.push(`Account No: ${tenant.payment_account_no}`);
          if (tenant.payment_ifsc) acctParts.push(`IFSC: ${tenant.payment_ifsc}`);
          lines.push(`- ${acctParts.join(', ')}`);
        }
      }
      lines.push('');
      lines.push(`Please pay on or before ${dueLabel}.`);
    } else {
      lines.push('');
      lines.push('Status: Paid in full.');
    }

    lines.push('');
    if (settings.landlord_name) {
      lines.push('Thank you,');
      lines.push(settings.landlord_name);
    } else {
      lines.push('Thank you.');
    }

    return {
      bill,
      tenant,
      subject: isVacate
        ? `Vacate Settlement ${bill.bill_number} - ${monthLabel}`
        : `Rent Bill ${bill.bill_number} - ${monthLabel}`,
      text: lines.join('\n'),
    };
  }

  function formatWhatsAppDigits(phone) {
    const digits = String(phone || '').replace(/\D/g, '');
    if (!digits) return '';
    if (digits.length === 10) return '91' + digits;
    return digits;
  }

  async function dispatchShareChannel(channel, { subject, text, phone, email }) {
    if (channel === 'copy') {
      await navigator.clipboard.writeText(text);
      App.showToast('Bill message copied for sharing', 'success');
      return;
    }
    if (channel === 'email') {
      const to = encodeURIComponent(String(email || '').trim());
      window.location.href = `mailto:${to}?subject=${encodeURIComponent(subject || '')}&body=${encodeURIComponent(text)}`;
      return;
    }
    if (channel === 'sms') {
      const cleanPhone = String(phone || '').replace(/[^\d+]/g, '');
      window.location.href = `sms:${cleanPhone}?body=${encodeURIComponent(text)}`;
      return;
    }
    if (channel === 'whatsapp') {
      const waDigits = formatWhatsAppDigits(phone);
      const base = waDigits ? `https://wa.me/${waDigits}` : 'https://wa.me/';
      window.open(`${base}?text=${encodeURIComponent(text)}`, '_blank', 'noopener');
    }
  }

  async function shareBill(id) {
    try {
      const payload = await buildSharePayload(id);
      const phone = (payload.tenant && payload.tenant.phone) || '';
      const email = (payload.tenant && payload.tenant.email) || '';
      activeShareTarget = { billId: id, phone, email };

      document.getElementById('share-modal-title').textContent = `Share ${payload.bill.bill_number}`;
      const infoParts = [];
      infoParts.push(`Tenant: ${payload.bill.tenant_name || ('#' + payload.bill.tenant_id)}`);
      infoParts.push(`Phone: ${phone || 'Not saved'}`);
      infoParts.push(`Email: ${email || 'Not saved'}`);
      document.getElementById('share-recipient-info').textContent = infoParts.join(' | ');
      document.getElementById('share-subject').value = payload.subject;
      document.getElementById('share-message').value = payload.text;

      App.openModal('modal-share-bill');
      if (document.getElementById('modal-bill-detail').classList.contains('open')) {
        await viewBill(id);
      }
      await loadBills();
    } catch (err) {
      App.showToast('Share failed: ' + err.message, 'error');
    }
  }

  async function sendShareChannel(channel) {
    try {
      const subject = document.getElementById('share-subject').value.trim();
      const text = document.getElementById('share-message').value;
      await dispatchShareChannel(channel, {
        subject,
        text,
        phone: activeShareTarget.phone,
        email: activeShareTarget.email,
      });
    } catch (err) {
      App.showToast('Share failed: ' + err.message, 'error');
    }
  }

  async function quickShare(id, channel) {
    try {
      const payload = await buildSharePayload(id);
      await dispatchShareChannel(channel, {
        subject: payload.subject,
        text: payload.text,
        phone: (payload.tenant && payload.tenant.phone) || '',
        email: (payload.tenant && payload.tenant.email) || '',
      });
      await viewBill(id);
      await loadBills();
    } catch (err) {
      App.showToast('Share failed: ' + err.message, 'error');
    }
  }

  function printPDF() {
    const prevTitle = document.title;
    if (currentBillPDFTitle) document.title = currentBillPDFTitle;
    const restore = () => {
      document.title = prevTitle;
      window.removeEventListener('afterprint', restore);
    };
    window.addEventListener('afterprint', restore);
    window.print();
  }

  async function printBill(id) {
    try {
      await API.printBill(id);
      App.showToast('Receipt sent to thermal printer', 'success');
    } catch (err) {
      App.showToast('Print failed: ' + err.message, 'error');
    }
  }

  async function openCollectionModal(billId = null) {
    const select = document.getElementById('coll-bill-select');
    document.getElementById('coll-edit-id').value = '';
    document.getElementById('coll-modal-title').textContent = 'Record Collection';
    document.getElementById('coll-bill-group').style.display = 'block';

    const bills = (await API.getBills()) || [];
    const activeBills = bills.filter((b) => !b.carried_to_bill_id && b.status !== 'PAID');
    const list = activeBills.length > 0 ? activeBills : bills.filter((b) => !b.carried_to_bill_id);

    select.innerHTML = '';
    for (const b of list) {
      const due = Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
      const opt = document.createElement('option');
      opt.value = b.id;
      opt.dataset.due = API.paiseToRupees(due);
      opt.textContent = `${b.bill_number} — ${b.tenant_name || ''} (${API.formatINR(due)} due)`;
      if (billId && b.id === billId) opt.selected = true;
      select.appendChild(opt);
    }

    document.getElementById('coll-date').value = new Date().toISOString().slice(0, 10);
    document.getElementById('coll-method').value = 'UPI';
    document.getElementById('coll-ref').value = '';
    document.getElementById('coll-notes').value = '';
    AppCollections.onBillSelect();
    App.openModal('modal-collection');
  }

  return {
    init,
    onBatchMonthChange,
    loadPreview,
    closePreview,
    togglePreviewWaterMode,
    updatePreviewRow,
    onPreviewCheckChange,
    toggleAllPreview,
    createBatchSelected,
    clearMonthFilter,
    loadBills,
    renderBills,
    onFilterChange,
    onSearchInput,
    openNewBillModal,
    onNewBillTenantChange,
    recalcNewBillEB,
    toggleNewBillWaterMode,
    recalcNewBillWater,
    recalcNewBillTotals,
    createSingleBill,
    viewBill,
    recalcEditEB,
    recalcEditWater,
    saveBillEdit,
    deleteBill,
    shareBill,
    sendShareChannel,
    quickShare,
    printPDF,
    printBill,
    openCollectionModal,
  };
})();
