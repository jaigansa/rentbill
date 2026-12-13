/* RentBill — Bills & Collections Module (with EB & Water) */

var AppBills = window.AppBills = (() => {
  let previewMonth = '';
  let previewItems = [];
  let allBills = [];
  let cachedTenants = [];
  let cachedSettings = {};
  let activeShareTarget = { billId: null, phone: '', email: '' };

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

  function defaultBillingMonth() {
    const now = new Date();
    const prev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    return `${prev.getFullYear()}-${String(prev.getMonth() + 1).padStart(2, '0')}`;
  }

  async function init() {
    const batchMonthEl = document.getElementById('batch-month');
    if (!batchMonthEl.value) {
      batchMonthEl.value = defaultBillingMonth();
    }
    previewMonth = batchMonthEl.value;
    await loadBills();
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
      document.getElementById('preview-title').textContent = `Batch Preview — ${previewMonth}`;
      renderPreview();
      document.getElementById('batch-preview-wrap').style.display = 'block';
    } catch (err) {
      App.showToast('Preview failed: ' + err.message, 'error');
    }
  }

  function renderPreview() {
    const tbody = document.getElementById('preview-table-body');
    tbody.innerHTML = '';

    if (previewItems.length === 0) {
      tbody.innerHTML = `<tr><td colspan="10" style="text-align:center;color:var(--text-muted);">No active tenants found.</td></tr>`;
      return;
    }

    for (const item of previewItems) {
      const tid = item.tenant_id;
      const disabled = item.already_billed ? 'disabled' : '';
      const statusText = item.already_billed ? 'Already billed' : 'Ready';
      const badgeClass = item.already_billed ? 'status-PAID' : 'status-SENT';
      const wm = item.water_mode || 'fixed';

      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td>
          ${item.already_billed ? '' : `<input type="checkbox" class="preview-check" data-tenant="${tid}" checked>`}
        </td>
        <td>
          <strong>${escapeHtml(item.tenant_name)}</strong>
          <div style="font-size:0.75rem;color:var(--text-muted);">${escapeHtml(item.property_name || '')}</div>
        </td>
        <td class="amount-inr">${API.formatINR(item.rent || 0)}</td>
        <td>
          <input type="number" id="maint-${tid}" class="form-input" value="${item.maintenance_charge || 0}" step="0.01" min="0" style="width:68px;padding:0.3rem 0.35rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
        </td>
        <td>
          <div style="display:flex;gap:0.2rem;align-items:center;">
            <input type="number" id="eb-prev-${tid}" class="form-input" value="${item.eb_prev_reading || 0}" step="0.01" min="0" title="EB Prev" style="width:54px;padding:0.3rem 0.35rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
            <span>→</span>
            <input type="number" id="eb-curr-${tid}" class="form-input" placeholder="Curr" step="0.01" min="0" title="EB Curr" style="width:54px;padding:0.3rem 0.35rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
            <span>×</span>
            <input type="number" id="eb-rate-${tid}" class="form-input" value="${item.eb_rate || 0}" step="0.01" min="0" title="Rate ₹/unit" style="width:46px;padding:0.3rem 0.35rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
          </div>
          <div id="eb-calc-${tid}" style="font-size:0.74rem;color:var(--text-muted);margin-top:0.2rem;">0 u = ₹0.00</div>
        </td>
        <td>
          <div style="display:flex;gap:0.2rem;align-items:center;margin-bottom:0.2rem;">
            <select id="w-mode-${tid}" class="form-input" style="width:72px;padding:0.28rem 0.3rem;font-size:0.8rem;" ${disabled} onchange="AppBills.togglePreviewWaterMode(${tid})">
              <option value="fixed" ${wm === 'fixed' ? 'selected' : ''}>Fixed</option>
              <option value="unit" ${wm === 'unit' ? 'selected' : ''}>Unit</option>
            </select>
            <input type="number" id="w-fixed-${tid}" class="form-input" value="${item.water_fixed || 0}" step="0.01" min="0" title="Fixed Water ₹" style="width:68px;padding:0.28rem 0.35rem;font-size:0.8rem;display:${wm === 'fixed' ? 'block' : 'none'};" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
          </div>
          <div id="w-unit-wrap-${tid}" style="display:${wm === 'unit' ? 'flex' : 'none'};gap:0.2rem;align-items:center;">
            <input type="number" id="w-prev-${tid}" class="form-input" value="${item.water_prev_reading || 0}" step="0.01" min="0" title="Water Prev" style="width:52px;padding:0.28rem 0.3rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
            <span>→</span>
            <input type="number" id="w-curr-${tid}" class="form-input" placeholder="Curr" step="0.01" min="0" title="Water Curr" style="width:52px;padding:0.28rem 0.3rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
            <span>×</span>
            <input type="number" id="w-rate-${tid}" class="form-input" value="${item.water_rate || 0}" step="0.01" min="0" title="Rate ₹/unit" style="width:44px;padding:0.28rem 0.3rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
          </div>
          <div id="w-calc-${tid}" style="font-size:0.74rem;color:var(--text-muted);">${wm === 'fixed' ? API.formatINR(item.water_fixed || 0) : '0 u = ₹0.00'}</div>
        </td>
        <td class="amount-inr">${API.formatINR(item.previous_balance || 0)}</td>
        <td>
          <input type="number" id="disc-${tid}" class="form-input" value="0" step="0.01" min="0" style="width:62px;padding:0.3rem 0.35rem;font-size:0.8rem;" ${disabled} oninput="AppBills.updatePreviewRow(${tid})">
        </td>
        <td class="amount-inr"><strong id="prev-total-${tid}">${API.formatINR(item.total_due || 0)}</strong></td>
        <td><span class="status-badge ${badgeClass}">${statusText}</span></td>
      `;
      tbody.appendChild(tr);
    }
  }

  function togglePreviewWaterMode(tid) {
    const mode = document.getElementById(`w-mode-${tid}`).value;
    document.getElementById(`w-fixed-${tid}`).style.display = mode === 'fixed' ? 'block' : 'none';
    document.getElementById(`w-unit-wrap-${tid}`).style.display = mode === 'unit' ? 'flex' : 'none';
    updatePreviewRow(tid);
  }

  function computePreviewRowValues(item) {
    const tid = item.tenant_id;
    const ebPrev = parseFloat(document.getElementById(`eb-prev-${tid}`)?.value) || 0;
    const ebCurrRaw = document.getElementById(`eb-curr-${tid}`)?.value;
    const ebCurr = ebCurrRaw !== '' && ebCurrRaw !== undefined ? (parseFloat(ebCurrRaw) || 0) : 0;
    const ebRate = parseFloat(document.getElementById(`eb-rate-${tid}`)?.value) || 0;
    const ebUnits = ebCurr > ebPrev ? round2(ebCurr - ebPrev) : 0;
    const ebAmount = round2(ebUnits * ebRate);

    const waterMode = document.getElementById(`w-mode-${tid}`)?.value || item.water_mode || 'fixed';
    let waterPrev = 0, waterCurr = 0, waterUnits = 0, waterRate = 0, waterAmount = 0;
    if (waterMode === 'unit') {
      waterPrev = parseFloat(document.getElementById(`w-prev-${tid}`)?.value) || 0;
      const wCurrRaw = document.getElementById(`w-curr-${tid}`)?.value;
      waterCurr = wCurrRaw !== '' && wCurrRaw !== undefined ? (parseFloat(wCurrRaw) || 0) : 0;
      waterRate = parseFloat(document.getElementById(`w-rate-${tid}`)?.value) || 0;
      waterUnits = waterCurr > waterPrev ? round2(waterCurr - waterPrev) : 0;
      waterAmount = round2(waterUnits * waterRate);
    } else {
      waterAmount = round2(parseFloat(document.getElementById(`w-fixed-${tid}`)?.value) || 0);
    }

    const maintenanceCharge = round2(parseFloat(document.getElementById(`maint-${tid}`)?.value) || 0);
    const discount = parseFloat(document.getElementById(`disc-${tid}`)?.value) || 0;
    const total = Math.max(0, round2((item.rent || 0) + maintenanceCharge + ebAmount + waterAmount + (item.previous_balance || 0) - discount));
    return {
      maintenanceCharge,
      ebPrev, ebCurr, ebUnits, ebRate, ebAmount,
      waterMode, waterPrev, waterCurr, waterUnits, waterRate, waterAmount,
      discount, total,
    };
  }

  function updatePreviewRow(tid) {
    const item = previewItems.find((i) => i.tenant_id === tid);
    if (!item) return;
    const v = computePreviewRowValues(item);

    const ebInfo = document.getElementById(`eb-calc-${tid}`);
    if (v.ebCurr > 0 && v.ebCurr < v.ebPrev) {
      ebInfo.textContent = 'Curr < Prev!';
      ebInfo.style.color = 'var(--danger)';
    } else {
      ebInfo.textContent = `${v.ebUnits} u = ${API.formatINR(v.ebAmount)}`;
      ebInfo.style.color = 'var(--text-muted)';
    }

    const wInfo = document.getElementById(`w-calc-${tid}`);
    if (v.waterMode === 'unit') {
      if (v.waterCurr > 0 && v.waterCurr < v.waterPrev) {
        wInfo.textContent = 'Curr < Prev!';
        wInfo.style.color = 'var(--danger)';
      } else {
        wInfo.textContent = `${v.waterUnits} u = ${API.formatINR(v.waterAmount)}`;
        wInfo.style.color = 'var(--text-muted)';
      }
    } else {
      wInfo.textContent = `Fixed: ${API.formatINR(v.waterAmount)}`;
      wInfo.style.color = 'var(--text-muted)';
    }

    document.getElementById(`prev-total-${tid}`).textContent = API.formatINR(v.total);
  }

  function toggleAllPreview(checked) {
    document.querySelectorAll('.preview-check').forEach((cb) => {
      cb.checked = checked;
    });
  }

  function buildBatchEntryFromRow(item) {
    const v = computePreviewRowValues(item);
    return {
      tenant_id: item.tenant_id,
      rent: item.rent || 0,
      maintenance_charge: v.maintenanceCharge,
      eb_prev_reading: v.ebPrev,
      eb_curr_reading: v.ebCurr,
      eb_units: v.ebUnits,
      eb_rate: v.ebRate,
      eb_amount: v.ebAmount,
      water_mode: v.waterMode,
      water_prev_reading: v.waterPrev,
      water_curr_reading: v.waterCurr,
      water_units: v.waterUnits,
      water_rate: v.waterRate,
      water_amount: v.waterAmount,
      discount_amount: v.discount,
      notes: '',
    };
  }

  async function createBatchSelected() {
    if (!previewMonth) {
      App.showToast('Select a month first', 'error');
      return;
    }
    const entries = [];
    document.querySelectorAll('.preview-check:checked').forEach((cb) => {
      const tid = parseInt(cb.dataset.tenant);
      const item = previewItems.find((i) => i.tenant_id === tid);
      if (!item) return;
      entries.push(buildBatchEntryFromRow(item));
    });

    if (entries.length === 0) {
      App.showToast('No ready tenants selected', 'warning');
      return;
    }
    await submitBatch(previewMonth, entries);
  }

  async function createBatchAll() {
    const month = document.getElementById('batch-month').value;
    if (!month) {
      App.showToast('Select a month first', 'error');
      return;
    }
    previewMonth = month;
    try {
      const previewOpen = document.getElementById('batch-preview-wrap').style.display !== 'none';
      if (!previewOpen || previewItems.length === 0) {
        previewItems = (await API.getBatchPreview(month)) || [];
      }
      const entries = previewItems
        .filter((i) => !i.already_billed)
        .map((i) => (previewOpen && document.getElementById(`eb-prev-${i.tenant_id}`)
          ? buildBatchEntryFromRow(i)
          : {
              tenant_id: i.tenant_id,
              rent: i.rent || 0,
              maintenance_charge: i.maintenance_charge || 0,
              eb_prev_reading: i.eb_prev_reading || 0,
              eb_rate: i.eb_rate || 0,
              water_mode: i.water_mode || 'fixed',
              water_amount: i.water_amount || 0,
              discount_amount: 0,
              notes: '',
            }));
      if (entries.length === 0) {
        App.showToast(`All active tenants are already billed for ${month}`, 'info');
        return;
      }
      await submitBatch(month, entries);
    } catch (err) {
      App.showToast('Batch failed: ' + err.message, 'error');
    }
  }

  async function submitBatch(month, entries) {
    try {
      const result = await API.batchCreateBills(month, entries);
      const createdCount = (result.created || []).length;
      const skippedCount = (result.skipped || []).length;
      App.showToast(`Generated ${createdCount} bill(s), skipped ${skippedCount}`, 'success');
      document.getElementById('batch-preview-wrap').style.display = 'none';
      await loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Batch create failed: ' + err.message, 'error');
    }
  }

  async function loadBills() {
    try {
      const monthFilter = document.getElementById('bill-month-filter')?.value || '';
      allBills = (await API.getBills(monthFilter)) || [];
      renderBills();
    } catch (err) {
      App.showToast('Failed to load bills: ' + err.message, 'error');
    }
  }

  function renderBills() {
    const tbody = document.getElementById('bills-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    const search = (document.getElementById('bill-search')?.value || '').trim().toLowerCase();
    const statusFilter = document.getElementById('bill-status-filter')?.value || '';

    const filtered = allBills.filter((b) => {
      if (statusFilter === 'UNPAID') {
        if (b.status === 'PAID' || b.carried_to_bill_id) return false;
      } else if (statusFilter && b.status !== statusFilter) {
        return false;
      }
      if (search) {
        const hay = `${b.bill_number} ${b.tenant_name || ''} ${b.property_name || ''}`.toLowerCase();
        if (!hay.includes(search)) return false;
      }
      return true;
    });

    if (filtered.length === 0) {
      tbody.innerHTML = `<tr><td colspan="9" style="text-align:center;color:var(--text-muted);">No bills found.</td></tr>`;
      return;
    }

    for (const b of filtered) {
      const balance = b.carried_to_bill_id ? 0 : Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
      const carriedTag = b.carried_to_bill_id
        ? `<div style="font-size:0.74rem;color:var(--text-muted);margin-top:0.15rem;">→ ${escapeHtml(b.carried_to_bill_number || 'Next bill')}</div>`
        : '';
      const extras = [];
      if (b.maintenance_charge > 0) extras.push(`Maint ${API.formatINR(b.maintenance_charge)}`);
      if (b.eb_amount > 0) extras.push(`EB ${API.formatINR(b.eb_amount)}`);
      if (b.water_amount > 0) extras.push(`Water ${API.formatINR(b.water_amount)}`);
      if (b.previous_balance > 0) extras.push(`Arr ${API.formatINR(b.previous_balance)}`);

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
        <td><code>${escapeHtml(b.bill_number)}</code></td>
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
        <td><span class="status-badge status-${b.status}">${b.status}</span>${carriedTag}</td>
        <td class="actions-cell">${App.actionMenuButton(actions)}</td>
      `;
      tbody.appendChild(tr);
    }
    App.refreshIcons();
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
    document.getElementById('nb-disc').value = '0';
    document.getElementById('nb-due').value = '';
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
    document.getElementById('nb-rent').value = rent;
    document.getElementById('nb-maint').value = t.maintenance_charge || 0;

    const ebRate = t.eb_rate > 0 ? t.eb_rate : (parseFloat(cachedSettings.default_eb_rate) || 0);
    document.getElementById('nb-eb-prev').value = t.eb_last_reading || 0;
    document.getElementById('nb-eb-curr').value = '';
    document.getElementById('nb-eb-rate').value = ebRate;
    document.getElementById('nb-eb-amount').value = '0';
    document.getElementById('nb-eb-units-info').textContent = 'Units: 0';

    const wMode = t.water_mode || cachedSettings.default_water_mode || 'fixed';
    const wFixed = t.water_fixed > 0 ? t.water_fixed : (parseFloat(cachedSettings.default_water_fixed) || 0);
    const wRate = t.water_rate > 0 ? t.water_rate : (parseFloat(cachedSettings.default_water_rate) || 0);
    document.getElementById('nb-water-mode').value = wMode;
    document.getElementById('nb-water-prev').value = t.water_last_reading || 0;
    document.getElementById('nb-water-curr').value = '';
    document.getElementById('nb-water-rate').value = wRate;
    document.getElementById('nb-water-amount').value = wMode === 'fixed' ? wFixed : 0;
    toggleNewBillWaterMode();

    try {
      const ledger = await API.getTenantLedger(tid);
      document.getElementById('nb-prev').value = ledger.outstanding || 0;
    } catch (_) {
      document.getElementById('nb-prev').value = t.opening_arrear || 0;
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
    const disc = parseFloat(document.getElementById('nb-disc').value) || 0;
    const total = Math.max(0, round2(rent + maint + eb + water + prev - disc));
    document.getElementById('nb-total-preview').textContent = API.formatINR(total);
  }

  async function createSingleBill() {
    const tenant_id = parseInt(document.getElementById('nb-tenant').value);
    const t = cachedTenants.find((x) => x.id === tenant_id);
    const billing_month = document.getElementById('nb-month').value;
    const rent = parseFloat(document.getElementById('nb-rent').value) || 0;
    const maintenance_charge = parseFloat(document.getElementById('nb-maint').value) || 0;
    const eb_prev_reading = parseFloat(document.getElementById('nb-eb-prev').value) || 0;
    const eb_curr_reading = parseFloat(document.getElementById('nb-eb-curr').value) || 0;
    const eb_rate = parseFloat(document.getElementById('nb-eb-rate').value) || 0;
    const eb_amount = parseFloat(document.getElementById('nb-eb-amount').value) || 0;
    const water_mode = document.getElementById('nb-water-mode').value || 'fixed';
    const water_prev_reading = parseFloat(document.getElementById('nb-water-prev').value) || 0;
    const water_curr_reading = parseFloat(document.getElementById('nb-water-curr').value) || 0;
    const water_rate = parseFloat(document.getElementById('nb-water-rate').value) || 0;
    const water_amount = parseFloat(document.getElementById('nb-water-amount').value) || 0;
    const previous_balance = parseFloat(document.getElementById('nb-prev').value) || 0;
    const discount_amount = parseFloat(document.getElementById('nb-disc').value) || 0;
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
    document.getElementById('bd-title').textContent = `Bill ${bill.bill_number}`;

    const upi = (tenant && tenant.payment_upi) ? tenant.payment_upi : (settings.landlord_upi || '');
    const bankParts = [];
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
            <div><code>${escapeHtml(bill.bill_number)}</code></div>
            <div class="invoice-meta">Rent For: <strong>${escapeHtml(formatShortMonth(bill.billing_month))}</strong></div>
            <div class="invoice-meta">Issue: ${escapeHtml(formatShortDate(bill.issue_date))} | Due: <strong>${escapeHtml(formatShortDate(bill.due_date))}</strong></div>
            <div class="invoice-meta" style="margin-top:0.35rem;">Status: <span class="status-badge status-${escapeHtml(bill.status)}">${escapeHtml(displayStatus)}</span></div>
          </div>
        </div>

        <div class="invoice-row"><span>Monthly Rent</span><span class="amount-inr">${API.formatINR(bill.rent)}</span></div>
        ${bill.maintenance_charge > 0 ? `<div class="invoice-row"><span>Maintenance Charge</span><span class="amount-inr">${API.formatINR(bill.maintenance_charge)}</span></div>` : ''}
        ${hasEB ? `<div class="invoice-row invoice-row-breakdown"><div><div>Electricity (EB)</div><div class="invoice-sub">${escapeHtml(ebBreakdownParts.join(' | '))}</div></div><span class="amount-inr">${API.formatINR(bill.eb_amount)}</span></div>` : ''}
        ${hasWater ? `<div class="invoice-row invoice-row-breakdown"><div><div>Water (${waterIsUnit ? 'Unit' : 'Fixed'})</div>${waterBreakdownParts.length ? `<div class="invoice-sub">${escapeHtml(waterBreakdownParts.join(' | '))}</div>` : ''}</div><span class="amount-inr">${API.formatINR(bill.water_amount)}</span></div>` : ''}
        <div class="invoice-row"><span>Previous Balance / Arrears</span><span class="amount-inr">${API.formatINR(bill.previous_balance)}</span></div>
        <div class="invoice-row"><span>Discount</span><span class="amount-inr">-${API.formatINR(bill.discount_amount)}</span></div>
        <div class="invoice-row total"><span>Total Due</span><span class="amount-inr">${API.formatINR(bill.total_amount)}</span></div>
        <div class="invoice-row"><span>Paid Amount</span><span class="amount-inr" style="color:var(--success);">${API.formatINR(bill.paid_amount)}</span></div>
        <div class="invoice-row total"><span>Balance Due</span><span class="amount-inr" style="color:${balance > 0 ? 'var(--danger)' : 'var(--success)'};">${API.formatINR(balance)}</span></div>
        ${bill.carried_to_bill_id ? `<div class="invoice-meta" style="margin-top:0.5rem;"><strong>Carry-Forward:</strong> Unpaid balance rolled into <code>${escapeHtml(bill.carried_to_bill_number || 'next bill')}</code>${bill.status === 'PAID' ? ' (Settled)' : ''}.</div>` : ''}
        ${bill.notes ? `<div class="invoice-meta" style="margin-top:0.65rem;"><strong>Notes:</strong> ${escapeHtml(bill.notes)}</div>` : ''}
      </div>

      <div id="bd-edit-box" class="card no-print" style="display:none;margin-bottom:1rem;">
        <div class="card-title">Edit Bill</div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label">Rent (₹)</label>
            <input type="number" id="bde-rent" class="form-input" step="0.01" min="0" value="${bill.rent}">
          </div>
          <div class="form-group">
            <label class="form-label">Maintenance (₹)</label>
            <input type="number" id="bde-maint" class="form-input" step="0.01" min="0" value="${bill.maintenance_charge || 0}">
          </div>
          <div class="form-group">
            <label class="form-label">Previous Balance (₹)</label>
            <input type="number" id="bde-prev" class="form-input" step="0.01" value="${bill.previous_balance}">
          </div>
          <div class="form-group">
            <label class="form-label">Discount (₹)</label>
            <input type="number" id="bde-disc" class="form-input" step="0.01" min="0" value="${bill.discount_amount}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label">EB Prev</label>
            <input type="number" id="bde-eb-prev" class="form-input" step="0.01" min="0" value="${bill.eb_prev_reading || 0}" oninput="AppBills.recalcEditEB()">
          </div>
          <div class="form-group">
            <label class="form-label">EB Curr</label>
            <input type="number" id="bde-eb-curr" class="form-input" step="0.01" min="0" value="${bill.eb_curr_reading || 0}" oninput="AppBills.recalcEditEB()">
          </div>
          <div class="form-group">
            <label class="form-label">EB Rate</label>
            <input type="number" id="bde-eb-rate" class="form-input" step="0.01" min="0" value="${bill.eb_rate || 0}" oninput="AppBills.recalcEditEB()">
          </div>
          <div class="form-group">
            <label class="form-label">EB Amount (₹)</label>
            <input type="number" id="bde-eb-amount" class="form-input" step="0.01" min="0" value="${bill.eb_amount || 0}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label">Water Mode</label>
            <select id="bde-w-mode" class="form-input" onchange="AppBills.recalcEditWater()">
              <option value="fixed" ${bill.water_mode !== 'unit' ? 'selected' : ''}>Fixed</option>
              <option value="unit" ${bill.water_mode === 'unit' ? 'selected' : ''}>Unit</option>
            </select>
          </div>
          <div class="form-group">
            <label class="form-label">Water Prev</label>
            <input type="number" id="bde-w-prev" class="form-input" step="0.01" min="0" value="${bill.water_prev_reading || 0}" oninput="AppBills.recalcEditWater()">
          </div>
          <div class="form-group">
            <label class="form-label">Water Curr</label>
            <input type="number" id="bde-w-curr" class="form-input" step="0.01" min="0" value="${bill.water_curr_reading || 0}" oninput="AppBills.recalcEditWater()">
          </div>
          <div class="form-group">
            <label class="form-label">Water Rate</label>
            <input type="number" id="bde-w-rate" class="form-input" step="0.01" min="0" value="${bill.water_rate || 0}" oninput="AppBills.recalcEditWater()">
          </div>
          <div class="form-group">
            <label class="form-label">Water Amount (₹)</label>
            <input type="number" id="bde-w-amount" class="form-input" step="0.01" min="0" value="${bill.water_amount || 0}">
          </div>
        </div>
        <div class="form-row">
          <div class="form-group">
            <label class="form-label">Due Date</label>
            <input type="date" id="bde-due" class="form-input" value="${escapeHtml((bill.due_date || '').slice(0, 10))}">
          </div>
          <div class="form-group">
            <label class="form-label">Notes</label>
            <input type="text" id="bde-notes" class="form-input" value="${escapeHtml(bill.notes || '')}">
          </div>
        </div>
        <div class="toolbar">
          <button class="btn btn-sm btn-primary" onclick="AppBills.saveBillEdit(${bill.id})">Save Changes</button>
          <button class="btn btn-sm btn-outline" onclick="document.getElementById('bd-edit-box').style.display='none'">Cancel</button>
        </div>
      </div>

      <div class="section-title" style="margin-top:0.5rem;"><span>Payments Recorded</span></div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Date</th><th>Method</th><th>Ref #</th><th>Amount (₹)</th><th class="no-print">Actions</th></tr></thead>
          <tbody>${paymentsHtml}</tbody>
        </table>
      </div>
    `;

    document.getElementById('bd-footer').innerHTML = `
      ${payments.length === 0 ? `<button class="btn btn-sm btn-danger" onclick="AppBills.deleteBill(${bill.id})">Delete Bill</button>` : ''}
      <button class="btn btn-sm btn-outline" onclick="document.getElementById('bd-edit-box').style.display='block'">Edit</button>
      <button class="btn btn-sm btn-outline" onclick="AppBills.quickShare(${bill.id}, 'copy')">Copy Text</button>
      <button class="btn btn-sm btn-outline" onclick="AppBills.quickShare(${bill.id}, 'email')">Email</button>
      <button class="btn btn-sm btn-outline" onclick="AppBills.quickShare(${bill.id}, 'sms')">SMS</button>
      <button class="btn btn-sm btn-success" onclick="AppBills.quickShare(${bill.id}, 'whatsapp')">WhatsApp</button>
      <button class="btn btn-sm btn-outline" onclick="window.print()">Print / PDF</button>
      <button class="btn btn-sm btn-outline" onclick="AppBills.printBill(${bill.id})">Print POS</button>
      ${!bill.carried_to_bill_id && balance > 0 ? `<button class="btn btn-sm btn-primary" onclick="App.closeModal('modal-bill-detail');AppBills.openCollectionModal(${bill.id});">Record Payment</button>` : ''}
    `;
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
      rent: parseFloat(document.getElementById('bde-rent').value) || 0,
      maintenance_charge: parseFloat(document.getElementById('bde-maint').value) || 0,
      eb_prev_reading: parseFloat(document.getElementById('bde-eb-prev').value) || 0,
      eb_curr_reading: parseFloat(document.getElementById('bde-eb-curr').value) || 0,
      eb_rate: parseFloat(document.getElementById('bde-eb-rate').value) || 0,
      eb_amount: parseFloat(document.getElementById('bde-eb-amount').value) || 0,
      water_mode: document.getElementById('bde-w-mode').value || 'fixed',
      water_prev_reading: parseFloat(document.getElementById('bde-w-prev').value) || 0,
      water_curr_reading: parseFloat(document.getElementById('bde-w-curr').value) || 0,
      water_rate: parseFloat(document.getElementById('bde-w-rate').value) || 0,
      water_amount: parseFloat(document.getElementById('bde-w-amount').value) || 0,
      previous_balance: parseFloat(document.getElementById('bde-prev').value) || 0,
      discount_amount: parseFloat(document.getElementById('bde-disc').value) || 0,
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
    if (!confirm('Soft-delete this bill? Any carried arrears will be restored to prior bills.')) return;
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

    const lines = [
      `Dear ${tenantName},`,
      '',
      `Here is your rent bill for ${monthLabel}:`,
      '',
      `Bill No: ${bill.bill_number}`,
      `Property: ${propName}`,
      `Due Date: ${dueLabel}`,
      '',
      'Bill Breakdown:',
      `- Monthly Rent: ${API.formatINR(bill.rent)}`,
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
    if (bill.previous_balance > 0) {
      lines.push(`- Previous Pending Balance: ${API.formatINR(bill.previous_balance)}`);
    }
    if (bill.discount_amount > 0) {
      lines.push(`- Discount: -${API.formatINR(bill.discount_amount)}`);
    }

    lines.push('');
    lines.push(`Total Bill: ${API.formatINR(bill.total_amount)}`);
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
      const hasBank = !!(tenant && (tenant.payment_account_no || tenant.payment_bank_name));
      if (upi || hasBank) {
        lines.push('');
        lines.push('Payment Details:');
        if (upi) lines.push(`- UPI ID: ${upi}`);
        if (hasBank) {
          const acctParts = [];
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
      subject: `Rent Bill ${bill.bill_number} - ${monthLabel}`,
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
      opt.dataset.due = due;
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
    loadPreview,
    togglePreviewWaterMode,
    updatePreviewRow,
    toggleAllPreview,
    createBatchSelected,
    createBatchAll,
    loadBills,
    renderBills,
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
    printBill,
    openCollectionModal,
  };
})();

var AppCollections = window.AppCollections = (() => {
  let editingBillId = null;

  function onBillSelect() {
    const sel = document.getElementById('coll-bill-select');
    const opt = sel.options[sel.selectedIndex];
    if (opt && opt.dataset.due !== undefined && !document.getElementById('coll-edit-id').value) {
      document.getElementById('coll-amount').value = opt.dataset.due;
    }
  }

  async function openEditPayment(paymentId, billId) {
    try {
      const payments = await API.getBillPayments(billId);
      const p = (payments || []).find((x) => x.id === paymentId);
      if (!p) return;
      editingBillId = billId;
      document.getElementById('coll-edit-id').value = paymentId;
      document.getElementById('coll-modal-title').textContent = 'Edit Payment';
      document.getElementById('coll-bill-group').style.display = 'none';
      document.getElementById('coll-amount').value = p.amount;
      document.getElementById('coll-method').value = p.payment_method;
      document.getElementById('coll-date').value = (p.payment_date || '').slice(0, 10);
      document.getElementById('coll-ref').value = p.reference_no || '';
      document.getElementById('coll-notes').value = p.notes || '';
      App.openModal('modal-collection');
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function savePayment() {
    const editId = document.getElementById('coll-edit-id').value;
    const billId = parseInt(document.getElementById('coll-bill-select').value);
    const amount = parseFloat(document.getElementById('coll-amount').value);
    const payment_method = document.getElementById('coll-method').value;
    const payment_date = document.getElementById('coll-date').value;
    const reference_no = document.getElementById('coll-ref').value.trim();
    const notes = document.getElementById('coll-notes').value.trim();

    if (!amount || amount <= 0) {
      App.showToast('Enter a positive payment amount', 'error');
      return;
    }

    try {
      if (editId) {
        await API.updatePayment(editId, { amount, payment_date, payment_method, reference_no, notes });
        App.closeModal('modal-collection');
        App.showToast('Payment updated', 'success');
        if (editingBillId && document.getElementById('modal-bill-detail').classList.contains('open')) {
          await AppBills.viewBill(editingBillId);
        }
      } else {
        if (!billId) {
          App.showToast('Select a bill', 'error');
          return;
        }
        await API.recordPayment(billId, { amount, payment_date, payment_method, reference_no, notes });
        App.closeModal('modal-collection');
        App.showToast('Payment recorded', 'success');
      }
      await AppBills.loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Payment failed: ' + err.message, 'error');
    }
  }

  async function deletePayment(paymentId, billId) {
    if (!confirm('Delete this payment record? Bill balance will be recalculated.')) return;
    try {
      await API.deletePayment(paymentId);
      App.showToast('Payment deleted', 'success');
      await AppBills.viewBill(billId);
      await AppBills.loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  return { onBillSelect, openEditPayment, savePayment, deletePayment };
})();
