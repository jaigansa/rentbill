/* RentBill — Properties & Tenants Module */

var AppTenants = window.AppTenants = (() => {
  let properties = [];
  let tenants = [];
  let vacatePreview = null;
  let vacateSubmitting = false;
  let vacateState = {
    hasVacateConflict: false,
    hasMonthlyConflict: false,
    ebInvalid: false,
    waterInvalid: false,
    rentMode: 'prorated',
    editedMaint: false,
    editedWater: false,
  };
  let propertiesCollapsed = localStorage.getItem('rb_properties_collapsed') === 'true';

  const fromPaise = (p) => API.paiseToRupees(p);
  const toPaise = (r) => API.rupeesToPaise(r);
  const round2 = (v) => Math.round((Number(v) || 0) * 100) / 100;

  function applyPropertiesCollapse() {
    const wrap = document.getElementById('properties-table-wrap');
    const btn = document.getElementById('properties-collapse-btn');
    const label = document.getElementById('properties-collapse-label');
    if (wrap) wrap.classList.toggle('collapsed', propertiesCollapsed);
    if (btn) {
      btn.classList.toggle('collapsed', propertiesCollapsed);
      btn.setAttribute('aria-expanded', propertiesCollapsed ? 'false' : 'true');
    }
    if (label) label.textContent = propertiesCollapsed ? 'Expand' : 'Collapse';
  }

  function togglePropertiesCollapse() {
    propertiesCollapsed = !propertiesCollapsed;
    localStorage.setItem('rb_properties_collapsed', String(propertiesCollapsed));
    applyPropertiesCollapse();
  }

  async function init() {
    applyPropertiesCollapse();
    await Promise.all([loadProperties(), loadTenants()]);
    renderProperties();
  }

  async function loadProperties() {
    try {
      properties = (await API.getProperties()) || [];
      renderProperties();
      populatePropertySelects();
    } catch (err) {
      App.showToast('Failed to load properties: ' + err.message, 'error');
    }
  }

  function renderProperties() {
    const countEl = document.getElementById('properties-count');
    if (countEl) countEl.textContent = properties.length ? `(${properties.length})` : '';
    applyPropertiesCollapse();

    const tbody = document.getElementById('properties-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    if (properties.length === 0) {
      tbody.innerHTML = `<tr><td colspan="5" style="text-align:center;color:var(--text-muted);">No properties yet. Click "+ Add Property" to get started.</td></tr>`;
      return;
    }

    for (const p of properties) {
      const activeCount = tenants.filter((t) => t.property_id === p.id && t.is_active).length;
      const actionHtml = App.actionMenuButton([
        { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => openPropertyModal(p.id) },
        { label: 'Delete', icon: 'trash-2', danger: true, onClick: () => deleteProperty(p.id) },
      ]);
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td><strong>${escapeHtml(p.name)}</strong></td>
        <td>${escapeHtml(p.address || '-')}</td>
        <td class="amount-inr">${API.formatINR(p.default_rent || 0)}</td>
        <td>${activeCount}</td>
        <td class="actions-cell">${actionHtml}</td>
      `;
      tbody.appendChild(tr);
    }
    App.refreshIcons();
  }

  function populatePropertySelects() {
    const filterSel = document.getElementById('tenant-prop-filter');
    const modalSel = document.getElementById('ten-property');
    const expFilter = document.getElementById('exp-prop-filter');
    const expModal = document.getElementById('exp-property');

    if (filterSel) {
      const cur = filterSel.value;
      filterSel.innerHTML = '<option value="">All Properties</option>' +
        properties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      filterSel.value = cur;
    }
    if (modalSel) {
      modalSel.innerHTML = properties.length
        ? properties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)} (${API.formatINR(p.default_rent || 0)})</option>`).join('')
        : '<option value="">-- Add a property first --</option>';
    }
    if (expFilter) {
      const cur = expFilter.value;
      expFilter.innerHTML = '<option value="">All Properties</option>' +
        properties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      expFilter.value = cur;
    }
    if (expModal) {
      const cur = expModal.value;
      expModal.innerHTML = '<option value="">General (All Properties)</option>' +
        properties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      expModal.value = cur;
    }
  }

  function openPropertyModal(id = null) {
    document.getElementById('prop-edit-id').value = id || '';
    if (id) {
      const p = properties.find((x) => x.id === id);
      if (!p) return;
      document.getElementById('prop-modal-title').textContent = 'Edit Property';
      document.getElementById('prop-name').value = p.name;
      document.getElementById('prop-address').value = p.address || '';
      document.getElementById('prop-rent').value = fromPaise(p.default_rent || 0);
    } else {
      document.getElementById('prop-modal-title').textContent = 'Add Property';
      document.getElementById('prop-name').value = '';
      document.getElementById('prop-address').value = '';
      document.getElementById('prop-rent').value = '0';
    }
    App.openModal('modal-property');
  }

  async function saveProperty() {
    const id = document.getElementById('prop-edit-id').value;
    const name = document.getElementById('prop-name').value.trim();
    const address = document.getElementById('prop-address').value.trim();
    const default_rent = toPaise(document.getElementById('prop-rent').value);

    if (!name) {
      App.showToast('Property name is required', 'error');
      return;
    }

    try {
      if (id) {
        await API.updateProperty(id, { name, address, default_rent });
        App.showToast('Property updated', 'success');
      } else {
        await API.createProperty({ name, address, default_rent });
        App.showToast('Property created', 'success');
      }
      App.closeModal('modal-property');
      await init();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function deleteProperty(id) {
    if (!confirm('Delete this property? Tenants will be unlinked.')) return;
    try {
      await API.deleteProperty(id);
      App.showToast('Property deleted', 'success');
      await init();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function loadTenants() {
    try {
      const showInactive = document.getElementById('tenant-show-inactive')?.checked || false;
      tenants = (await API.getTenants(showInactive)) || [];
      renderTenants();
      renderProperties();
    } catch (err) {
      App.showToast('Failed to load tenants: ' + err.message, 'error');
    }
  }

  function renderTenants() {
    const tbody = document.getElementById('tenants-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    const search = (document.getElementById('tenant-search')?.value || '').trim().toLowerCase();
    const propFilter = document.getElementById('tenant-prop-filter')?.value || '';

    const filtered = tenants.filter((t) => {
      if (propFilter && String(t.property_id) !== propFilter) return false;
      if (search && !(t.name.toLowerCase().includes(search) || (t.phone || '').includes(search))) return false;
      return true;
    });

    if (filtered.length === 0) {
      tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No tenants found.</td></tr>`;
      return;
    }

    for (const t of filtered) {
      const prop = properties.find((p) => p.id === t.property_id);
      const effectiveRent = t.rent > 0 ? t.rent : (prop ? prop.default_rent : 0);
      const rentHint = t.rent > 0 ? '' : ' <small style="color:var(--text-muted);">(default)</small>';
      const maintHint = t.maintenance_charge > 0 ? `<div style="font-size:0.74rem;color:var(--text-muted);font-weight:400;">+ Maint ${API.formatINR(t.maintenance_charge)}</div>` : '';

      const actions = [
        { label: 'Ledger', icon: 'book-open', tone: 'ledger', onClick: () => viewLedger(t.id) },
        { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => openTenantModal(t.id) },
      ];
      if (t.is_active) {
        actions.push({ label: 'Vacate', icon: 'log-out', tone: 'vacate', onClick: () => openVacateModal(t.id) });
        actions.push({ label: 'Inactive', icon: 'user-x', danger: true, onClick: () => deactivateTenant(t.id) });
      }
      const vacatedBadge = t.move_out_date
        ? `<div style="font-size:0.72rem;color:var(--warning);margin-top:0.15rem;">Vacated ${escapeHtml(String(t.move_out_date).slice(0, 10))}</div>`
        : '';

      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td>
          <strong>${escapeHtml(t.name)}</strong>
          ${t.email ? `<div style="font-size:0.78rem;color:var(--text-muted);">${escapeHtml(t.email)}</div>` : ''}
        </td>
        <td>${escapeHtml(t.phone || '-')}</td>
        <td>${escapeHtml(t.property_name || (prop ? prop.name : '-'))}</td>
        <td class="amount-inr">${API.formatINR(effectiveRent)}${rentHint}${maintHint}</td>
        <td class="amount-inr">${API.formatINR(t.security_deposit || 0)}</td>
        <td><span class="status-badge status-${t.is_active ? 'PAID' : 'DRAFT'}">${t.is_active ? 'Active' : 'Inactive'}</span>${vacatedBadge}</td>
        <td class="actions-cell">${App.actionMenuButton(actions)}</td>
      `;
      tbody.appendChild(tr);
    }
    App.refreshIcons();
  }

  async function openTenantModal(id = null) {
    if (properties.length === 0) {
      await loadProperties();
    }
    if (properties.length === 0) {
      App.showToast('Please add a property first', 'warning');
      openPropertyModal();
      return;
    }

    document.getElementById('ten-edit-id').value = id || '';
    if (id) {
      let t = tenants.find((x) => x.id === id);
      if (!t) t = await API.getTenant(id);
      document.getElementById('tenant-modal-title').textContent = 'Edit Tenant';
      document.getElementById('ten-name').value = t.name;
      document.getElementById('ten-property').value = t.property_id || '';
      document.getElementById('ten-phone').value = t.phone || '';
      document.getElementById('ten-email').value = t.email || '';
      document.getElementById('ten-rent').value = fromPaise(t.rent || 0);
      document.getElementById('ten-maintenance').value = fromPaise(t.maintenance_charge || 0);
      document.getElementById('ten-movein').value = (t.move_in_date || '').slice(0, 10);
      document.getElementById('ten-deposit').value = fromPaise(t.security_deposit || 0);
      document.getElementById('ten-arrear').value = fromPaise(t.opening_arrear || 0);
      document.getElementById('ten-eb-rate').value = fromPaise(t.eb_rate || 0);
      document.getElementById('ten-eb-last').value = t.eb_last_reading || 0;
      document.getElementById('ten-water-mode').value = t.water_mode || 'fixed';
      document.getElementById('ten-water-fixed').value = fromPaise(t.water_fixed || 0);
      document.getElementById('ten-water-rate').value = fromPaise(t.water_rate || 0);
      document.getElementById('ten-water-last').value = t.water_last_reading || 0;
      document.getElementById('ten-pay-upi').value = t.payment_upi || '';
      document.getElementById('ten-pay-holder').value = t.payment_account_holder || '';
      document.getElementById('ten-pay-bank').value = t.payment_bank_name || '';
      document.getElementById('ten-pay-acc').value = t.payment_account_no || '';
      document.getElementById('ten-pay-ifsc').value = t.payment_ifsc || '';
      document.getElementById('ten-active').checked = !!t.is_active;
    } else {
      document.getElementById('tenant-modal-title').textContent = 'Add Tenant';
      document.getElementById('ten-name').value = '';
      document.getElementById('ten-phone').value = '';
      document.getElementById('ten-email').value = '';
      document.getElementById('ten-rent').value = '0';
      document.getElementById('ten-maintenance').value = '0';
      document.getElementById('ten-movein').value = new Date().toISOString().slice(0, 10);
      document.getElementById('ten-deposit').value = '0';
      document.getElementById('ten-arrear').value = '0';
      document.getElementById('ten-eb-rate').value = '0';
      document.getElementById('ten-eb-last').value = '0';
      document.getElementById('ten-water-mode').value = 'fixed';
      document.getElementById('ten-water-fixed').value = '0';
      document.getElementById('ten-water-rate').value = '0';
      document.getElementById('ten-water-last').value = '0';
      document.getElementById('ten-pay-upi').value = '';
      document.getElementById('ten-pay-holder').value = '';
      document.getElementById('ten-pay-bank').value = '';
      document.getElementById('ten-pay-acc').value = '';
      document.getElementById('ten-pay-ifsc').value = '';
      document.getElementById('ten-active').checked = true;
    }
    toggleTenantWaterFields();
    updatePaymentPreview();
    App.openModal('modal-tenant');
    App.refreshIcons();
  }

  function onIfscInput() {
    const el = document.getElementById('ten-pay-ifsc');
    if (el) {
      const pos = el.selectionStart;
      el.value = el.value.toUpperCase().replace(/[^A-Z0-9]/g, '');
      if (pos !== null && typeof el.setSelectionRange === 'function') {
        el.setSelectionRange(pos, pos);
      }
    }
    updatePaymentPreview();
  }

  function updatePaymentPreview() {
    const upiEl = document.getElementById('ten-pay-upi');
    const upiHint = document.getElementById('ten-pay-upi-hint');
    const ifscEl = document.getElementById('ten-pay-ifsc');
    const ifscHint = document.getElementById('ten-pay-ifsc-hint');
    const previewEl = document.getElementById('ten-pay-preview');
    if (!previewEl) return;

    const upi = (upiEl?.value || '').trim();
    const holder = (document.getElementById('ten-pay-holder')?.value || '').trim();
    const bank = (document.getElementById('ten-pay-bank')?.value || '').trim();
    const acc = (document.getElementById('ten-pay-acc')?.value || '').trim();
    const ifsc = (ifscEl?.value || '').trim().toUpperCase();

    if (upiHint && upiEl) {
      if (upi && !upi.includes('@')) {
        upiHint.textContent = 'UPI ID usually includes "@" (e.g. name@okhdfcbank).';
        upiHint.classList.add('is-error');
        upiEl.classList.add('is-invalid');
      } else {
        upiHint.textContent = 'Leave blank to fall back to your default UPI from Settings.';
        upiHint.classList.remove('is-error');
        upiEl.classList.remove('is-invalid');
      }
    }

    if (ifscHint && ifscEl) {
      if (ifsc && !/^[A-Z]{4}0[A-Z0-9]{6}$/.test(ifsc)) {
        ifscHint.textContent = 'Format: 11 chars (e.g. SBIN0001234)';
        ifscHint.classList.add('is-error');
        ifscHint.style.display = 'block';
        ifscEl.classList.add('is-invalid');
      } else {
        ifscHint.style.display = 'none';
        ifscHint.classList.remove('is-error');
        ifscEl.classList.remove('is-invalid');
      }
    }

    const parts = [];
    if (upi) parts.push(`UPI: <strong>${escapeHtml(upi)}</strong>`);
    if (holder) parts.push(`A/C Name: <strong>${escapeHtml(holder)}</strong>`);
    if (bank) parts.push(escapeHtml(bank));
    if (acc) parts.push(`A/C: <strong>${escapeHtml(acc)}</strong>`);
    if (ifsc) parts.push(`IFSC: <strong>${escapeHtml(ifsc)}</strong>`);

    if (parts.length > 0) {
      previewEl.innerHTML = `<span style="font-weight:600;color:var(--text);">Bill preview:</span> ${parts.join(' · ')}`;
      previewEl.style.display = 'block';
    } else {
      previewEl.style.display = 'none';
    }
  }

  function toggleTenantWaterFields() {
    const mode = document.getElementById('ten-water-mode').value;
    document.getElementById('ten-water-fixed-group').style.display = mode === 'fixed' ? 'block' : 'none';
    document.getElementById('ten-water-rate-group').style.display = mode === 'unit' ? 'block' : 'none';
    document.getElementById('ten-water-last-group').style.display = mode === 'unit' ? 'block' : 'none';
  }

  async function saveTenant() {
    const id = document.getElementById('ten-edit-id').value;
    const payload = {
      name: document.getElementById('ten-name').value.trim(),
      property_id: parseInt(document.getElementById('ten-property').value) || 0,
      phone: document.getElementById('ten-phone').value.trim(),
      email: document.getElementById('ten-email').value.trim(),
      rent: toPaise(document.getElementById('ten-rent').value),
      maintenance_charge: toPaise(document.getElementById('ten-maintenance').value),
      move_in_date: document.getElementById('ten-movein').value,
      security_deposit: toPaise(document.getElementById('ten-deposit').value),
      opening_arrear: toPaise(document.getElementById('ten-arrear').value),
      eb_rate: toPaise(document.getElementById('ten-eb-rate').value),
      eb_last_reading: parseFloat(document.getElementById('ten-eb-last').value) || 0,
      water_mode: document.getElementById('ten-water-mode').value || 'fixed',
      water_fixed: toPaise(document.getElementById('ten-water-fixed').value),
      water_rate: toPaise(document.getElementById('ten-water-rate').value),
      water_last_reading: parseFloat(document.getElementById('ten-water-last').value) || 0,
      payment_upi: document.getElementById('ten-pay-upi').value.trim(),
      payment_account_holder: document.getElementById('ten-pay-holder').value.trim(),
      payment_bank_name: document.getElementById('ten-pay-bank').value.trim(),
      payment_account_no: document.getElementById('ten-pay-acc').value.trim(),
      payment_ifsc: document.getElementById('ten-pay-ifsc').value.trim().toUpperCase(),
      is_active: document.getElementById('ten-active').checked,
    };

    if (!payload.name) {
      App.showToast('Tenant name is required', 'error');
      return;
    }
    if (!payload.property_id) {
      App.showToast('Select a property', 'error');
      return;
    }

    try {
      if (id) {
        await API.updateTenant(id, payload);
        App.showToast('Tenant updated', 'success');
      } else {
        await API.createTenant(payload);
        App.showToast('Tenant added', 'success');
      }
      App.closeModal('modal-tenant');
      await loadTenants();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function deactivateTenant(id) {
    if (!confirm('Deactivate this tenant? Historical bills and ledgers remain intact.')) return;
    try {
      await API.deleteTenant(id);
      App.showToast('Tenant deactivated', 'success');
      await loadTenants();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function viewLedger(tenantId) {
    try {
      const ledger = await API.getTenantLedger(tenantId);
      const existing = document.getElementById('modal-ledger');
      if (existing) existing.remove();

      const rowsHtml = (ledger.entries && ledger.entries.length > 0)
        ? ledger.entries.map((e) => `
            <tr>
              <td>${escapeHtml(e.date)}</td>
              <td><span class="status-badge status-${(e.type === 'payment' || e.type === 'deposit') ? 'PAID' : (e.type === 'opening' ? 'PARTIAL' : 'SENT')}">${escapeHtml(e.type.toUpperCase())}</span></td>
              <td><code>${escapeHtml(e.bill_number || '-')}</code></td>
              <td class="amount-inr">${e.amount > 0 ? API.formatINR(e.amount) : '-'}</td>
              <td class="amount-inr">${e.paid > 0 ? API.formatINR(e.paid) : '-'}</td>
              <td class="amount-inr"><strong>${API.formatINR(e.balance)}</strong></td>
              <td>${escapeHtml(e.description)}</td>
            </tr>`).join('')
        : `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No ledger transactions yet.</td></tr>`;

      const html = `
        <div class="modal-overlay open" id="modal-ledger">
          <div class="modal modal-lg">
            <div class="modal-header">
              <div class="modal-title">Ledger — ${escapeHtml(ledger.tenant_name)}</div>
              <button class="modal-close" onclick="document.getElementById('modal-ledger').remove()"><span data-lucide="x"></span></button>
            </div>
            <div class="modal-body">
              <div style="margin-bottom:1rem;display:flex;justify-content:space-between;align-items:center;">
                <span><strong>Current Outstanding:</strong> <span class="amount-inr" style="font-size:1.1rem;color:var(--warning);">${API.formatINR(ledger.outstanding || 0)}</span></span>
              </div>
              <div class="table-wrap">
                <table>
                  <thead>
                    <tr><th>Date</th><th>Type</th><th>Bill #</th><th>Charge (₹)</th><th>Paid (₹)</th><th>Balance (₹)</th><th>Description</th></tr>
                  </thead>
                  <tbody>${rowsHtml}</tbody>
                </table>
              </div>
            </div>
            <div class="modal-footer">
              <button class="btn btn-primary" onclick="document.getElementById('modal-ledger').remove()">Close</button>
            </div>
          </div>
        </div>`;
      document.body.insertAdjacentHTML('beforeend', html);
      App.refreshIcons();
    } catch (err) {
      App.showToast('Failed to load ledger: ' + err.message, 'error');
    }
  }

  async function openVacateModal(tenantId) {
    const today = new Date().toISOString().slice(0, 10);
    vacateState = {
      hasVacateConflict: false,
      hasMonthlyConflict: false,
      ebInvalid: false,
      waterInvalid: false,
      rentMode: 'prorated',
      editedMaint: false,
      editedWater: false,
    };
    document.getElementById('vac-tenant-id').value = tenantId;
    document.getElementById('vac-date').value = today;
    document.getElementById('vac-eb-curr').value = '';
    document.getElementById('vac-water-curr').value = '';
    document.getElementById('vac-extra').value = '0';
    document.getElementById('vac-extra-note').value = '';
    document.getElementById('vac-disc').value = '0';
    document.getElementById('vac-notes').value = '';
    document.getElementById('vac-apply-deposit').checked = true;
    document.getElementById('vac-deactivate').checked = true;
    document.getElementById('vac-eb-curr').classList.remove('is-invalid');
    document.getElementById('vac-water-curr').classList.remove('is-invalid');
    const loaded = await loadVacatePreview(tenantId, today, { preserveInputs: false });
    if (loaded) {
      App.openModal('modal-vacate-tenant');
      setTimeout(() => document.getElementById('vac-eb-curr')?.focus(), 50);
    }
  }

  async function onVacateDateChange() {
    const tid = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const vacDate = document.getElementById('vac-date').value;
    if (!tid || !vacDate) return;
    await loadVacatePreview(tid, vacDate, { preserveInputs: true });
  }

  async function onVacateMonthChange() {
    const tid = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const month = document.getElementById('vac-month').value;
    if (!tid || !month || !vacatePreview) return;
    try {
      const bills = (await API.getBills(month)) || [];
      vacateState.hasVacateConflict = bills.some((b) => b.tenant_id === tid && b.bill_type === 'VACATE');
      vacateState.hasMonthlyConflict = bills.some((b) => b.tenant_id === tid && b.bill_type !== 'VACATE');
      renderVacateWarnings(month);
      syncVacateRentChips();
      syncVacateSubmitState();
    } catch (err) {
      App.showToast('Could not check existing bills for ' + month + ': ' + err.message, 'error');
    }
  }

  function renderVacateWarnings(month) {
    const warnEl = document.getElementById('vac-warning-banner');
    const warnings = [];
    if (vacateState.hasVacateConflict) {
      warnings.push(`A vacate settlement bill already exists for ${month}. Pick another billing month or delete the existing vacate bill first.`);
    }
    if (vacateState.hasMonthlyConflict) {
      warnings.push(`A monthly bill already exists for ${month}. Use "₹0 (Already billed)" for Final Rent if that month's rent is already covered — any unpaid balance is included in Arrears.`);
    }
    if (warnings.length > 0) {
      warnEl.textContent = warnings.join(' ');
      warnEl.style.display = 'block';
    } else {
      warnEl.style.display = 'none';
    }
  }

  async function loadVacatePreview(tenantId, vacDate, { preserveInputs = false } = {}) {
    try {
      const savedEbCurr = preserveInputs ? document.getElementById('vac-eb-curr').value : '';
      const savedWaterCurr = preserveInputs ? document.getElementById('vac-water-curr').value : '';

      vacatePreview = await API.getVacatePreview(tenantId, vacDate);
      const p = vacatePreview;
      vacateState.hasVacateConflict = !!p.has_vacate_bill;
      vacateState.hasMonthlyConflict = !!p.has_monthly_bill;

      document.getElementById('vac-modal-title').textContent = `Vacate Settlement — ${p.tenant_name}`;
      const bannerParts = [
        `<span><strong>${escapeHtml(p.tenant_name)}</strong>${p.property_name ? ` · ${escapeHtml(p.property_name)}` : ''}</span>`,
        p.move_in_date ? `<span>Move-in: <strong>${escapeHtml(String(p.move_in_date).slice(0, 10))}</strong></span>` : '',
        `<span>Monthly Rent: <strong>${API.formatINR(p.full_monthly_rent)}</strong></span>`,
        `<span>Deposit Held: <strong>${API.formatINR(p.security_deposit)}</strong></span>`,
      ].filter(Boolean);
      document.getElementById('vac-tenant-banner').innerHTML = bannerParts.join('');

      document.getElementById('vac-month').value = p.billing_month || vacDate.slice(0, 7);
      renderVacateWarnings(p.billing_month || vacDate.slice(0, 7));

      // Rent & Maintenance: preserve user override when only changing vacate date.
      if (!preserveInputs) {
        vacateState.rentMode = p.has_monthly_bill ? 'zero' : 'prorated';
      }
      if (vacateState.rentMode === 'prorated') {
        document.getElementById('vac-rent').value = fromPaise(p.prorated_rent);
      } else if (vacateState.rentMode === 'full') {
        document.getElementById('vac-rent').value = fromPaise(p.full_monthly_rent);
      } else if (vacateState.rentMode === 'zero') {
        document.getElementById('vac-rent').value = 0;
      }
      document.getElementById('vac-rent-hint').textContent =
        `Pro-rated for ${p.days_stayed}/${p.days_in_month} days: ${API.formatINR(p.prorated_rent)} · Full month: ${API.formatINR(p.full_monthly_rent)}`;
      syncVacateRentChips();

      if (!preserveInputs || !vacateState.editedMaint) {
        document.getElementById('vac-maint').value = p.has_monthly_bill ? 0 : fromPaise(p.maintenance_charge);
      }

      if (!preserveInputs) {
        document.getElementById('vac-eb-prev').value = p.eb_prev_reading || 0;
        document.getElementById('vac-eb-rate').value = fromPaise(p.eb_rate);
        document.getElementById('vac-eb-amount').value = '0';
        const wMode = p.water_mode || 'fixed';
        document.getElementById('vac-water-mode').value = wMode;
        document.getElementById('vac-water-prev').value = p.water_prev_reading || 0;
        document.getElementById('vac-water-rate').value = fromPaise(p.water_rate);
        document.getElementById('vac-water-amount').value = wMode === 'fixed' ? (p.has_monthly_bill ? 0 : fromPaise(p.water_fixed)) : 0;
      } else {
        document.getElementById('vac-eb-curr').value = savedEbCurr;
        document.getElementById('vac-water-curr').value = savedWaterCurr;
        if (!vacateState.editedWater && document.getElementById('vac-water-mode').value === 'fixed') {
          document.getElementById('vac-water-amount').value = p.has_monthly_bill ? 0 : fromPaise(p.water_fixed);
        }
      }

      const arrearsRow = document.getElementById('vac-arrears-row');
      document.getElementById('vac-prev').value = fromPaise(p.previous_balance);
      if (arrearsRow) arrearsRow.style.display = p.previous_balance > 0 ? 'block' : 'none';

      const hasDeposit = (p.security_deposit || 0) > 0;
      document.getElementById('vac-deposit-opt-wrap').style.display = hasDeposit ? 'block' : 'none';
      document.getElementById('vac-no-deposit-note').style.display = hasDeposit ? 'none' : 'block';
      document.getElementById('vac-sum-deposit-row').style.display = hasDeposit ? 'flex' : 'none';
      document.getElementById('vac-sum-dep-adj-row').style.display = hasDeposit ? 'flex' : 'none';

      toggleVacateWaterMode();
      recalcVacateEB();
      recalcVacateSummary();
      return true;
    } catch (err) {
      App.showToast('Failed to load vacate preview: ' + err.message, 'error');
      return false;
    }
  }

  function setVacateRentMode(mode) {
    if (!vacatePreview) return;
    vacateState.rentMode = mode;
    if (mode === 'prorated') {
      document.getElementById('vac-rent').value = fromPaise(vacatePreview.prorated_rent);
    } else if (mode === 'full') {
      document.getElementById('vac-rent').value = fromPaise(vacatePreview.full_monthly_rent);
    } else if (mode === 'zero') {
      document.getElementById('vac-rent').value = 0;
    }
    syncVacateRentChips();
    recalcVacateSummary();
  }

  function onVacateRentInput() {
    if (vacatePreview) {
      const val = toPaise(document.getElementById('vac-rent').value);
      if (val === vacatePreview.prorated_rent) vacateState.rentMode = 'prorated';
      else if (val === vacatePreview.full_monthly_rent) vacateState.rentMode = 'full';
      else if (val === 0) vacateState.rentMode = 'zero';
      else vacateState.rentMode = 'custom';
    }
    syncVacateRentChips();
    recalcVacateSummary();
  }

  function syncVacateRentChips() {
    const mode = vacateState.rentMode;
    const pr = document.getElementById('vac-chip-prorated');
    const fl = document.getElementById('vac-chip-full');
    const zr = document.getElementById('vac-chip-zero');
    if (pr) pr.classList.toggle('active', mode === 'prorated');
    if (fl) fl.classList.toggle('active', mode === 'full');
    if (zr) zr.classList.toggle('active', mode === 'zero');
  }

  function onVacateFieldEdit(field) {
    if (field === 'maint') vacateState.editedMaint = true;
    if (field === 'water_amount') vacateState.editedWater = true;
    recalcVacateSummary();
  }

  function recalcVacateEB() {
    const prev = parseFloat(document.getElementById('vac-eb-prev').value) || 0;
    const currEl = document.getElementById('vac-eb-curr');
    const currRaw = currEl.value;
    const curr = currRaw !== '' ? (parseFloat(currRaw) || 0) : 0;
    const rate = parseFloat(document.getElementById('vac-eb-rate').value) || 0;
    const info = document.getElementById('vac-eb-units-info');
    if (currRaw !== '' && curr > 0 && curr < prev) {
      vacateState.ebInvalid = true;
      currEl.classList.add('is-invalid');
      info.textContent = 'Final < Prev!';
      info.style.color = 'var(--danger)';
      syncVacateSubmitState();
      return;
    }
    vacateState.ebInvalid = false;
    currEl.classList.remove('is-invalid');
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    if (units > 0 && rate > 0) {
      const amt = round2(units * rate);
      document.getElementById('vac-eb-amount').value = amt;
      info.textContent = `${units} u = ${API.formatRupees(amt)}`;
    } else {
      if (currRaw !== '') {
        document.getElementById('vac-eb-amount').value = '0';
      }
      info.textContent = `${units} units`;
    }
    recalcVacateSummary();
  }

  function toggleVacateWaterMode() {
    const mode = document.getElementById('vac-water-mode').value;
    const isUnit = mode === 'unit';
    document.querySelectorAll('.vac-water-unit-col').forEach((el) => {
      el.style.display = isUnit ? 'block' : 'none';
    });
    const amtCol = document.getElementById('vac-water-amt-col');
    if (amtCol) amtCol.classList.toggle('vac-span-2', !isUnit);
    const info = document.getElementById('vac-water-units-info');
    if (isUnit) {
      recalcVacateWater();
    } else {
      vacateState.waterInvalid = false;
      document.getElementById('vac-water-curr').classList.remove('is-invalid');
      info.textContent = 'Fixed monthly water charge';
      info.style.color = 'var(--text-muted)';
      recalcVacateSummary();
    }
  }

  function recalcVacateWater() {
    const prev = parseFloat(document.getElementById('vac-water-prev').value) || 0;
    const currEl = document.getElementById('vac-water-curr');
    const currRaw = currEl.value;
    const curr = currRaw !== '' ? (parseFloat(currRaw) || 0) : 0;
    const rate = parseFloat(document.getElementById('vac-water-rate').value) || 0;
    const info = document.getElementById('vac-water-units-info');
    if (currRaw !== '' && curr > 0 && curr < prev) {
      vacateState.waterInvalid = true;
      currEl.classList.add('is-invalid');
      info.textContent = 'Final reading cannot be less than previous reading';
      info.style.color = 'var(--danger)';
      syncVacateSubmitState();
      return;
    }
    vacateState.waterInvalid = false;
    currEl.classList.remove('is-invalid');
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    if (units > 0 && rate > 0) {
      const amt = round2(units * rate);
      document.getElementById('vac-water-amount').value = amt;
      info.textContent = `${units} u = ${API.formatRupees(amt)}`;
    } else {
      if (currRaw !== '') {
        document.getElementById('vac-water-amount').value = '0';
      }
      info.textContent = `${units} units`;
    }
    recalcVacateSummary();
  }

  function computeVacateTotals() {
    const rent = parseFloat(document.getElementById('vac-rent').value) || 0;
    const maint = parseFloat(document.getElementById('vac-maint').value) || 0;
    const eb = parseFloat(document.getElementById('vac-eb-amount').value) || 0;
    const water = parseFloat(document.getElementById('vac-water-amount').value) || 0;
    const prev = parseFloat(document.getElementById('vac-prev').value) || 0;
    const extra = parseFloat(document.getElementById('vac-extra').value) || 0;
    const disc = parseFloat(document.getElementById('vac-disc').value) || 0;
    const applyDeposit = document.getElementById('vac-apply-deposit').checked;
    const credit = vacatePreview ? fromPaise(vacatePreview.credit_note_amount) : 0;
    const deposit = vacatePreview ? fromPaise(vacatePreview.security_deposit) : 0;

    const gross = Math.max(0, round2(rent + maint + eb + water + prev + extra - disc));
    const afterCredit = Math.max(0, round2(gross - credit));
    let depositAdjusted = 0;
    let depositRefund = 0;
    if (applyDeposit && deposit > 0) {
      if (deposit >= afterCredit) {
        depositAdjusted = afterCredit;
        depositRefund = round2(deposit - afterCredit);
      } else {
        depositAdjusted = deposit;
        depositRefund = 0;
      }
    }
    const netPayable = Math.max(0, round2(afterCredit - depositAdjusted));
    return { rent, maint, eb, water, prev, extra, disc, applyDeposit, gross, credit, deposit, depositAdjusted, depositRefund, netPayable };
  }

  function syncVacateSubmitState(totals = null) {
    const btn = document.getElementById('btn-submit-vacate');
    if (!btn) return;
    if (vacateSubmitting) {
      btn.disabled = true;
      btn.textContent = 'Generating...';
      return;
    }
    const t = totals || computeVacateTotals();
    btn.disabled = vacateState.hasVacateConflict || vacateState.ebInvalid || vacateState.waterInvalid;
    if (vacateState.hasVacateConflict) {
      btn.textContent = 'Vacate Bill Exists';
    } else if (t.depositRefund > 0) {
      btn.textContent = `Settle & Refund ${API.formatRupees(t.depositRefund)}`;
    } else if (t.netPayable > 0) {
      btn.textContent = `Create Bill · Due ${API.formatRupees(t.netPayable)}`;
    } else {
      btn.textContent = 'Settle Bill (₹0.00)';
    }
  }

  function recalcVacateSummary() {
    const t = computeVacateTotals();

    const parts = [`Rent ${API.formatRupees(t.rent)}`];
    if (t.maint > 0) parts.push(`Maint ${API.formatRupees(t.maint)}`);
    if (t.eb > 0) parts.push(`EB ${API.formatRupees(t.eb)}`);
    if (t.water > 0) parts.push(`Water ${API.formatRupees(t.water)}`);
    if (t.prev > 0) parts.push(`Arrears ${API.formatRupees(t.prev)}`);
    if (t.extra > 0) parts.push(`Deductions ${API.formatRupees(t.extra)}`);
    if (t.disc > 0) parts.push(`− Discount ${API.formatRupees(t.disc)}`);
    document.getElementById('vac-formula-line').textContent = parts.join(' + ').replace(' + − ', ' − ');

    const extraNote = (document.getElementById('vac-extra-note')?.value || '').trim();
    document.getElementById('vac-extra-hint').style.display = (t.extra > 0 && !extraNote) ? 'block' : 'none';

    document.getElementById('vac-sum-gross').textContent = API.formatRupees(t.gross);
    const creditRow = document.getElementById('vac-sum-credit-row');
    if (t.credit > 0) {
      creditRow.style.display = 'flex';
      document.getElementById('vac-sum-credit').textContent = '-' + API.formatRupees(t.credit);
    } else {
      creditRow.style.display = 'none';
    }
    document.getElementById('vac-sum-deposit').textContent = API.formatRupees(t.deposit);
    const depAdjLabel = document.getElementById('vac-sum-dep-adj-label');
    const depAdjVal = document.getElementById('vac-sum-dep-adj');
    if (!t.applyDeposit && t.deposit > 0) {
      depAdjLabel.textContent = 'Deposit Not Adjusted (handle separately)';
      depAdjVal.textContent = API.formatRupees(0);
      depAdjVal.style.color = 'var(--text-muted)';
    } else {
      depAdjLabel.textContent = 'Deposit Adjusted Against Dues';
      depAdjVal.textContent = '-' + API.formatRupees(t.depositAdjusted);
      depAdjVal.style.color = 'var(--success)';
    }

    const lbl = document.getElementById('vac-sum-result-label');
    const val = document.getElementById('vac-sum-result-val');
    const pill = document.getElementById('vac-footer-pill');
    if (t.depositRefund > 0) {
      lbl.textContent = 'Refundable Deposit to Tenant';
      val.textContent = API.formatRupees(t.depositRefund);
      val.style.color = 'var(--success)';
      pill.textContent = `Refund ${API.formatRupees(t.depositRefund)}`;
      pill.className = 'vac-footer-pill is-refund';
    } else if (t.netPayable > 0) {
      lbl.textContent = 'Net Payable by Tenant';
      val.textContent = API.formatRupees(t.netPayable);
      val.style.color = 'var(--danger)';
      pill.textContent = `Net Due ${API.formatRupees(t.netPayable)}`;
      pill.className = 'vac-footer-pill is-due';
    } else {
      lbl.textContent = 'Final Balance (Settled)';
      val.textContent = API.formatRupees(0);
      val.style.color = 'var(--success)';
      pill.textContent = 'Settled · ₹0.00';
      pill.className = 'vac-footer-pill is-settled';
    }

    syncVacateSubmitState(t);
  }

  async function submitVacate() {
    if (vacateSubmitting || vacateState.hasVacateConflict) return;
    const tenantId = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const vacate_date = document.getElementById('vac-date').value;
    const billing_month = document.getElementById('vac-month').value;
    if (!tenantId || !vacate_date || !billing_month) {
      App.showToast('Vacate date and billing month are required', 'error');
      return;
    }

    const ebPrev = parseFloat(document.getElementById('vac-eb-prev').value) || 0;
    const ebCurrRaw = document.getElementById('vac-eb-curr').value;
    const ebCurr = ebCurrRaw !== '' ? (parseFloat(ebCurrRaw) || 0) : 0;
    if (ebCurrRaw !== '' && ebCurr > 0 && ebCurr < ebPrev) {
      App.showToast('Final EB reading cannot be less than previous reading', 'error');
      document.getElementById('vac-eb-curr').focus();
      return;
    }

    const waterMode = document.getElementById('vac-water-mode').value || 'fixed';
    const wPrev = parseFloat(document.getElementById('vac-water-prev').value) || 0;
    const wCurrRaw = document.getElementById('vac-water-curr').value;
    const wCurr = wCurrRaw !== '' ? (parseFloat(wCurrRaw) || 0) : 0;
    if (waterMode === 'unit' && wCurrRaw !== '' && wCurr > 0 && wCurr < wPrev) {
      App.showToast('Final water reading cannot be less than previous reading', 'error');
      document.getElementById('vac-water-curr').focus();
      return;
    }

    const extraPaise = toPaise(document.getElementById('vac-extra').value);
    const rawExtraNote = document.getElementById('vac-extra-note').value.trim();

    const payload = {
      vacate_date,
      billing_month,
      rent: toPaise(document.getElementById('vac-rent').value),
      maintenance_charge: toPaise(document.getElementById('vac-maint').value),
      eb_prev_reading: ebPrev,
      eb_curr_reading: ebCurr,
      eb_rate: toPaise(document.getElementById('vac-eb-rate').value),
      eb_amount: toPaise(document.getElementById('vac-eb-amount').value),
      water_mode: waterMode,
      water_prev_reading: wPrev,
      water_curr_reading: wCurr,
      water_rate: toPaise(document.getElementById('vac-water-rate').value),
      water_amount: toPaise(document.getElementById('vac-water-amount').value),
      extra_charge: extraPaise,
      extra_charge_note: extraPaise > 0 && !rawExtraNote ? 'Move-out deduction' : rawExtraNote,
      discount_amount: toPaise(document.getElementById('vac-disc').value),
      apply_deposit: document.getElementById('vac-apply-deposit').checked,
      deactivate_tenant: document.getElementById('vac-deactivate').checked,
      notes: document.getElementById('vac-notes').value.trim(),
    };

    vacateSubmitting = true;
    syncVacateSubmitState();
    try {
      const res = await API.vacateTenant(tenantId, payload);
      const b = res.bill;
      const msg = b.deposit_refund > 0
        ? `Vacate bill ${b.bill_number} created · Refund ${API.formatINR(b.deposit_refund)}`
        : `Vacate bill ${b.bill_number} created · Net Due ${API.formatINR(b.total_amount)}`;
      App.showToast(msg, 'success');
      App.closeModal('modal-vacate-tenant');
      await loadTenants();
      if (window.AppBills && AppBills.loadBills) await AppBills.loadBills();
      if (window.AppDashboard && AppDashboard.loadStats) AppDashboard.loadStats();
      if (window.AppBills && AppBills.viewBill && b && b.id) {
        await AppBills.viewBill(b.id);
      }
    } catch (err) {
      App.showToast(err.message, 'error');
    } finally {
      vacateSubmitting = false;
      syncVacateSubmitState();
    }
  }

  return {
    init,
    togglePropertiesCollapse,
    loadProperties,
    openPropertyModal,
    saveProperty,
    deleteProperty,
    loadTenants,
    renderTenants,
    openTenantModal,
    toggleTenantWaterFields,
    onIfscInput,
    updatePaymentPreview,
    saveTenant,
    deactivateTenant,
    viewLedger,
    openVacateModal,
    onVacateDateChange,
    onVacateMonthChange,
    setVacateRentMode,
    onVacateRentInput,
    onVacateFieldEdit,
    recalcVacateEB,
    toggleVacateWaterMode,
    recalcVacateWater,
    recalcVacateSummary,
    submitVacate,
  };
})();
