/* RentBill — Reports & Backup Module */

var AppReports = window.AppReports = (() => {
  async function init() {
    await Promise.all([loadSummary(), loadAging()]);
  }

  async function loadSummary() {
    try {
      const data = await API.getReportSummary();
      document.getElementById('rep-collected').textContent = API.formatINR(data.total_collected || 0);
      document.getElementById('rep-outstanding').textContent = API.formatINR(data.total_outstanding || 0);
      document.getElementById('rep-expenses').textContent = API.formatINR(data.total_expenses || 0);
      document.getElementById('rep-net').textContent = API.formatINR(data.net_income || 0);

      // Monthly breakdown
      const mBody = document.getElementById('rep-monthly-body');
      const months = data.monthly_breakdown || [];
      mBody.innerHTML = months.length
        ? months.map((m) => `
            <tr>
              <td><strong>${escapeHtml(m.month)}</strong></td>
              <td class="amount-inr">${API.formatINR(m.billed)}</td>
              <td class="amount-inr" style="color:var(--success);">${API.formatINR(m.collected)}</td>
              <td class="amount-inr" style="color:var(--danger);">${API.formatINR(m.expenses)}</td>
              <td class="amount-inr"><strong>${API.formatINR(m.net)}</strong></td>
            </tr>`).join('')
        : `<tr><td colspan="5" style="text-align:center;color:var(--text-muted);">No monthly data yet.</td></tr>`;

      // Collections by method
      const methBody = document.getElementById('rep-methods-body');
      const methods = data.collection_by_method || [];
      methBody.innerHTML = methods.length
        ? methods.map((x) => `<tr><td>${escapeHtml(x.method)}</td><td class="amount-inr">${API.formatINR(x.total)}</td></tr>`).join('')
        : `<tr><td colspan="2" style="text-align:center;color:var(--text-muted);">No collections yet.</td></tr>`;

      // Expenses by category
      const catBody = document.getElementById('rep-categories-body');
      const cats = data.expense_by_category || [];
      catBody.innerHTML = cats.length
        ? cats.map((x) => `<tr><td>${escapeHtml(x.category)}</td><td class="amount-inr">${API.formatINR(x.total)}</td></tr>`).join('')
        : `<tr><td colspan="2" style="text-align:center;color:var(--text-muted);">No expenses yet.</td></tr>`;
    } catch (err) {
      console.error('Reports summary error:', err);
    }
  }

  async function loadAging() {
    try {
      const aging = (await API.getReportAging()) || [];
      const tbody = document.getElementById('aging-table-body');
      tbody.innerHTML = '';

      if (aging.length === 0) {
        tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No outstanding balances.</td></tr>`;
        return;
      }

      for (const a of aging) {
        const tr = document.createElement('tr');
        tr.innerHTML = `
          <td><strong>${escapeHtml(a.tenant_name)}</strong></td>
          <td>${escapeHtml(a.property_name || '-')}</td>
          <td class="amount-inr">${API.formatINR(a.current || 0)}</td>
          <td class="amount-inr">${API.formatINR(a.overdue_30 || 0)}</td>
          <td class="amount-inr">${API.formatINR(a.overdue_60 || 0)}</td>
          <td class="amount-inr" style="color:${a.overdue_90 > 0 ? 'var(--danger)' : 'inherit'};">${API.formatINR(a.overdue_90 || 0)}</td>
          <td class="amount-inr"><strong>${API.formatINR(a.total_outstanding || 0)}</strong></td>
        `;
        tbody.appendChild(tr);
      }
    } catch (err) {
      console.error('Aging error:', err);
    }
  }

  async function exportBackup() {
    try {
      const blob = await API.backupExportBlob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      const dateStr = new Date().toISOString().slice(0, 10);
      a.download = `rentbill_backup_${dateStr}.json`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      App.showToast('Backup downloaded', 'success');
    } catch (err) {
      App.showToast('Export failed: ' + err.message, 'error');
    }
  }

  async function doRestore() {
    const fileInput = document.getElementById('restore-file');
    if (!fileInput.files || fileInput.files.length === 0) {
      App.showToast('Select a JSON backup file', 'error');
      return;
    }
    if (!(await App.confirm('Restore will overwrite all current data. Continue?', { title: 'Restore Backup', confirmLabel: 'Restore' }))) return;

    try {
      const text = await fileInput.files[0].text();
      await API.backupRestore(JSON.parse(text));
      App.closeModal('modal-restore');
      fileInput.value = '';
      App.showToast('Backup restored successfully', 'success');
      await App.refreshAll();
    } catch (err) {
      App.showToast('Restore failed: ' + err.message, 'error');
    }
  }

  return { init, loadSummary, loadAging, exportBackup, doRestore };
})();
