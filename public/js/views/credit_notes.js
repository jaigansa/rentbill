/* RentBill — Credit Notes Module */

var AppCreditNotes = window.AppCreditNotes = (() => {
  let notes = [];
  let pageLimit = 20;
  let pageOffset = 0;
  let totalNotes = 0;

  async function init() {
    await loadCreditNotes();
  }

  async function loadCreditNotes() {
    try {
      const res = await API.getCreditNotesPaged({ limit: pageLimit, offset: pageOffset });
      notes = res.items || [];
      totalNotes = res.total || 0;
      if (notes.length === 0 && totalNotes > 0 && pageOffset > 0) {
        pageOffset = Math.max(0, Math.floor((totalNotes - 1) / pageLimit) * pageLimit);
        return loadCreditNotes();
      }

      const tbody = document.getElementById('credit-notes-table-body');
      if (!tbody) return;
      tbody.innerHTML = '';

      if (notes.length === 0) {
        tbody.innerHTML = `<tr><td colspan="8" style="text-align:center;color:var(--text-muted);">No credit notes found.</td></tr>`;
        App.renderPagination('cn-pagination', { total: 0 });
        return;
      }

      for (const cn of notes) {
        const actionHtml = App.actionMenuButton([
          { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => openModal(cn.id) },
          { label: 'Void', icon: 'ban', danger: true, onClick: () => deleteNote(cn.id) },
        ]);
        const tr = document.createElement('tr');
        tr.innerHTML = `
          <td><code>${escapeHtml(cn.credit_number)}</code></td>
          <td><strong>${escapeHtml(cn.tenant_name || ('Tenant #' + cn.tenant_id))}</strong></td>
          <td>${escapeHtml(cn.property_name || ('Property #' + cn.property_id))}</td>
          <td class="amount-inr">${API.formatINR(cn.amount || 0)}</td>
          <td>${escapeHtml((cn.issue_date || '').slice(0, 10))}</td>
          <td>${escapeHtml(cn.reason || '-')}</td>
          <td><span class="status-badge status-${escapeHtml(cn.status)}">${escapeHtml(cn.status)}</span></td>
          <td class="actions-cell">${actionHtml}</td>
        `;
        tbody.appendChild(tr);
      }
      App.refreshIcons();
      App.renderPagination('cn-pagination', {
        total: totalNotes,
        limit: pageLimit,
        offset: pageOffset,
        onPageChange: (page) => {
          pageOffset = (page - 1) * pageLimit;
          loadCreditNotes();
        },
        onLimitChange: (sz) => {
          pageLimit = sz;
          pageOffset = 0;
          loadCreditNotes();
        },
      });
    } catch (err) {
      App.showToast('Failed to load credit notes: ' + err.message, 'error');
    }
  }

  async function openModal(id = null) {
    const tenants = (await API.getTenants()) || [];
    const sel = document.getElementById('cn-tenant');
    sel.innerHTML = tenants.map((t) => `<option value="${t.id}">${escapeHtml(t.name)} (${escapeHtml(t.property_name || '')})</option>`).join('');

    document.getElementById('cn-edit-id').value = id || '';
    const statusGrp = document.getElementById('cn-status-group');

    if (id) {
      const cn = notes.find((x) => x.id === id);
      if (!cn) return;
      document.getElementById('cn-modal-title').textContent = 'Edit Credit Note ' + cn.credit_number;
      sel.value = cn.tenant_id;
      sel.disabled = true;
      document.getElementById('cn-amount').value = API.paiseToRupees(cn.amount);
      document.getElementById('cn-date').value = (cn.issue_date || '').slice(0, 10);
      document.getElementById('cn-reason').value = cn.reason || '';
      document.getElementById('cn-status').value = cn.status || 'ACTIVE';
      statusGrp.style.display = 'block';
    } else {
      if (tenants.length === 0) {
        App.showToast('Add a tenant first', 'warning');
        return;
      }
      document.getElementById('cn-modal-title').textContent = 'New Credit Note';
      sel.disabled = false;
      document.getElementById('cn-amount').value = '';
      document.getElementById('cn-date').value = new Date().toISOString().slice(0, 10);
      document.getElementById('cn-reason').value = '';
      statusGrp.style.display = 'none';
    }
    App.openModal('modal-credit-note');
  }

  async function saveNote() {
    const id = document.getElementById('cn-edit-id').value;
    const tenant_id = parseInt(document.getElementById('cn-tenant').value) || 0;
    const amount = API.rupeesToPaise(document.getElementById('cn-amount').value);
    const issue_date = document.getElementById('cn-date').value;
    const reason = document.getElementById('cn-reason').value.trim();
    const status = document.getElementById('cn-status').value;

    if (!amount || amount <= 0) {
      App.showToast('Enter a positive amount', 'error');
      return;
    }

    try {
      if (id) {
        await API.updateCreditNote(id, { amount, reason, issue_date, status });
        App.showToast('Credit note updated', 'success');
      } else {
        await API.createCreditNote({ tenant_id, amount, reason, issue_date });
        App.showToast('Credit note created', 'success');
      }
      App.closeModal('modal-credit-note');
      await loadCreditNotes();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function deleteNote(id) {
    if (!(await App.confirm('Void this credit note?', { title: 'Void Credit Note', confirmLabel: 'Void' }))) return;
    try {
      await API.deleteCreditNote(id);
      App.showToast('Credit note voided', 'success');
      await loadCreditNotes();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Void failed: ' + err.message, 'error');
    }
  }

  return { init, loadCreditNotes, openModal, saveNote, deleteNote };
})();
