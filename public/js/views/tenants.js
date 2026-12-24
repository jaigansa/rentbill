/* RentBill — Properties & Tenants Module */

var AppTenants = window.AppTenants = (() => {
  let properties = [];
  let allProperties = [];
  let activeCountsByProp = new Map();
  let tenants = [];
  let propLimit = 10;
  let propOffset = 0;
  let propTotal = 0;
  let tenLimit = 20;
  let tenOffset = 0;
  let tenTotal = 0;
  let searchTimer = null;
  let propertiesCollapsed = localStorage.getItem('rb_properties_collapsed') === 'true';

  const fromPaise = (p) => API.paiseToRupees(p);
  const toPaise = (r) => API.rupeesToPaise(r);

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
      const [paged, allProps, activeList] = await Promise.all([
        API.getPropertiesPaged(propLimit, propOffset),
        API.getProperties(),
        API.getTenants(false).catch(() => []),
      ]);
      properties = paged.items || [];
      propTotal = paged.total || 0;
      allProperties = allProps || properties;
      activeCountsByProp = new Map();
      for (const t of (activeList || [])) {
        if (t.is_active) {
          activeCountsByProp.set(t.property_id, (activeCountsByProp.get(t.property_id) || 0) + 1);
        }
      }
      if (properties.length === 0 && propTotal > 0 && propOffset > 0) {
        propOffset = Math.max(0, Math.floor((propTotal - 1) / propLimit) * propLimit);
        return loadProperties();
      }
      renderProperties();
      populatePropertySelects();
    } catch (err) {
      App.showToast('Failed to load properties: ' + err.message, 'error');
    }
  }

  function renderProperties() {
    const countEl = document.getElementById('properties-count');
    if (countEl) countEl.textContent = propTotal ? `(${propTotal})` : '';
    applyPropertiesCollapse();

    const tbody = document.getElementById('properties-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    if (properties.length === 0) {
      tbody.innerHTML = `<tr><td colspan="5" style="text-align:center;color:var(--text-muted);">No properties yet. Click "+ Add Property" to get started.</td></tr>`;
      App.renderPagination('props-pagination', { total: 0 });
      return;
    }

    for (const p of properties) {
      const activeCount = activeCountsByProp.get(p.id) || 0;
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
    App.renderPagination('props-pagination', {
      total: propTotal,
      limit: propLimit,
      offset: propOffset,
      onPageChange: (page) => {
        propOffset = (page - 1) * propLimit;
        loadProperties();
      },
      onLimitChange: (sz) => {
        propLimit = sz;
        propOffset = 0;
        loadProperties();
      },
    });
  }

  function populatePropertySelects() {
    const filterSel = document.getElementById('tenant-prop-filter');
    const modalSel = document.getElementById('ten-property');
    const expFilter = document.getElementById('exp-prop-filter');
    const expModal = document.getElementById('exp-property');

    if (filterSel) {
      const cur = window.AppSelect ? AppSelect.getValues(filterSel) : (filterSel.value ? [filterSel.value] : []);
      filterSel.innerHTML = '<option value="">All Properties</option>' +
        allProperties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      if (window.AppSelect) AppSelect.setValues(filterSel, cur);
      else filterSel.value = cur[0] || '';
    }
    if (modalSel) {
      modalSel.innerHTML = allProperties.length
        ? allProperties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)} (${API.formatINR(p.default_rent || 0)})</option>`).join('')
        : '<option value="">-- Add a property first --</option>';
    }
    if (expFilter) {
      const cur = window.AppSelect ? AppSelect.getValues(expFilter) : (expFilter.value ? [expFilter.value] : []);
      expFilter.innerHTML = '<option value="">All Properties</option>' +
        allProperties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      if (window.AppSelect) AppSelect.setValues(expFilter, cur);
      else expFilter.value = cur[0] || '';
    }
    if (expModal) {
      const cur = expModal.value;
      expModal.innerHTML = '<option value="">General (All Properties)</option>' +
        allProperties.map((p) => `<option value="${p.id}">${escapeHtml(p.name)}</option>`).join('');
      expModal.value = cur;
    }
  }

  function openPropertyModal(id = null) {
    document.getElementById('prop-edit-id').value = id || '';
    if (id) {
      const p = allProperties.find((x) => x.id === id) || properties.find((x) => x.id === id);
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
    if (!(await App.confirm('Delete this property? Tenants will be unlinked.', { title: 'Delete Property', confirmLabel: 'Delete' }))) return;
    try {
      await API.deleteProperty(id);
      App.showToast('Property deleted', 'success');
      await init();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  function onFilterChange() {
    tenOffset = 0;
    loadTenants();
  }

  function onSearchInput() {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      tenOffset = 0;
      loadTenants();
    }, 220);
  }

  async function loadTenants() {
    try {
      const showInactive = document.getElementById('tenant-show-inactive')?.checked || false;
      const search = (document.getElementById('tenant-search')?.value || '').trim();
      const propEl = document.getElementById('tenant-prop-filter');
      const propertyIds = window.AppSelect ? AppSelect.getValues(propEl) : (propEl?.value ? [propEl.value] : []);

      const res = await API.getTenantsPaged({
        includeInactive: showInactive,
        q: search,
        propertyIds,
        limit: tenLimit,
        offset: tenOffset,
      });
      tenants = res.items || [];
      tenTotal = res.total || 0;
      if (tenants.length === 0 && tenTotal > 0 && tenOffset > 0) {
        tenOffset = Math.max(0, Math.floor((tenTotal - 1) / tenLimit) * tenLimit);
        return loadTenants();
      }
      renderTenants();
    } catch (err) {
      App.showToast('Failed to load tenants: ' + err.message, 'error');
    }
  }

  function renderTenants() {
    const tbody = document.getElementById('tenants-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    if (tenants.length === 0) {
      tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No tenants found.</td></tr>`;
      App.renderPagination('tenants-pagination', { total: 0 });
      return;
    }

    for (const t of tenants) {
      const prop = allProperties.find((p) => p.id === t.property_id) || properties.find((p) => p.id === t.property_id);
      const effectiveRent = t.rent > 0 ? t.rent : (prop ? prop.default_rent : 0);
      const rentHint = t.rent > 0 ? '' : ' <small style="color:var(--text-muted);">(default)</small>';
      const maintHint = t.maintenance_charge > 0 ? `<div style="font-size:0.74rem;color:var(--text-muted);font-weight:400;">+ Maint ${API.formatINR(t.maintenance_charge)}</div>` : '';

      const actions = [
        { label: 'Ledger', icon: 'book-open', tone: 'ledger', onClick: () => viewLedger(t.id) },
        { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => openTenantModal(t.id) },
      ];
      if (t.is_active) {
        actions.push({ label: 'Vacate', icon: 'log-out', tone: 'vacate', onClick: () => AppVacate.openModal(t.id) });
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
    App.renderPagination('tenants-pagination', {
      total: tenTotal,
      limit: tenLimit,
      offset: tenOffset,
      onPageChange: (page) => {
        tenOffset = (page - 1) * tenLimit;
        loadTenants();
      },
      onLimitChange: (sz) => {
        tenLimit = sz;
        tenOffset = 0;
        loadTenants();
      },
    });
  }

  async function openTenantModal(id = null) {
    if (allProperties.length === 0) {
      await loadProperties();
    }
    if (allProperties.length === 0) {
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
    if (!(await App.confirm('Deactivate this tenant? Historical bills and ledgers remain intact.', { title: 'Deactivate Tenant', confirmLabel: 'Deactivate' }))) return;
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
              <button class="modal-close" data-remove-el="modal-ledger"><span data-lucide="x"></span></button>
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
              <button class="btn btn-primary" data-remove-el="modal-ledger">Close</button>
            </div>
          </div>
        </div>`;
      document.body.insertAdjacentHTML('beforeend', html);
      App.refreshIcons();
    } catch (err) {
      App.showToast('Failed to load ledger: ' + err.message, 'error');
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
    onFilterChange,
    onSearchInput,
    openTenantModal,
    toggleTenantWaterFields,
    onIfscInput,
    updatePaymentPreview,
    saveTenant,
    deactivateTenant,
    viewLedger,
  };
})();
