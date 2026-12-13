/* RentBill — Dashboard Module */

var AppDashboard = window.AppDashboard = (() => {
  let statsInterval = null;

  async function init() {
    await loadStats();
    if (statsInterval) clearInterval(statsInterval);
    statsInterval = setInterval(() => {
      if (document.getElementById('dashboard-view').classList.contains('active')) {
        loadStats();
      }
    }, 30000);
  }

  async function loadStats() {
    try {
      const [data, bills] = await Promise.all([
        API.getDashboard(),
        API.getBills(),
      ]);

      document.getElementById('stat-collected-month').textContent = API.formatINR(data.collected_this_month || 0);
      document.getElementById('stat-collected-all').textContent = 'All-time: ' + API.formatINR(data.total_collected || 0);
      document.getElementById('stat-outstanding').textContent = API.formatINR(data.total_outstanding || 0);
      document.getElementById('stat-unbilled-sub').textContent = `Unbilled this month: ${data.unbilled_tenants || 0}`;
      document.getElementById('stat-expenses-month').textContent = API.formatINR(data.expenses_this_month || 0);
      document.getElementById('stat-expenses-all').textContent = 'All-time: ' + API.formatINR(data.total_expenses || 0);
      document.getElementById('stat-net').textContent = API.formatINR(data.net_income || 0);
      document.getElementById('stat-overdue').textContent = data.overdue_bills_count || 0;
      document.getElementById('stat-deposits').textContent = API.formatINR(data.deposits_held || 0);

      const banner = document.getElementById('dash-unbilled-banner');
      if (data.unbilled_tenants > 0) {
        document.getElementById('dash-unbilled-text').textContent =
          `${data.unbilled_tenants} active tenant(s) have not been billed for the current month.`;
        banner.style.display = 'flex';
      } else {
        banner.style.display = 'none';
      }

      const tbody = document.getElementById('dash-pending-body');
      tbody.innerHTML = '';
      const pending = (bills || []).filter((b) => !b.carried_to_bill_id && b.status !== 'PAID').slice(0, 8);
      if (pending.length === 0) {
        tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">All bills settled!</td></tr>`;
        return;
      }
      for (const b of pending) {
        const balance = Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
        const actionHtml = App.actionMenuButton([
          { label: 'View', icon: 'eye', tone: 'view', onClick: () => AppBills.viewBill(b.id) },
          { label: 'Collect', icon: 'credit-card', tone: 'collect', onClick: () => AppBills.openCollectionModal(b.id) },
          { label: 'Print', icon: 'printer', tone: 'print', onClick: () => AppBills.printBill(b.id) },
        ]);
        const tr = document.createElement('tr');
        tr.innerHTML = `
          <td><code>${escapeHtml(b.bill_number)}</code></td>
          <td><strong>${escapeHtml(b.tenant_name || ('Tenant #' + b.tenant_id))}</strong></td>
          <td>${escapeHtml(b.billing_month)}</td>
          <td>${escapeHtml((b.due_date || '').slice(0, 10))}</td>
          <td class="amount-inr">${API.formatINR(balance)}</td>
          <td><span class="status-badge status-${b.status}">${b.status}</span></td>
          <td class="actions-cell">${actionHtml}</td>
        `;
        tbody.appendChild(tr);
      }
      App.refreshIcons();
    } catch (err) {
      if (err.message !== 'Session expired') {
        console.error('Dashboard load error:', err);
      }
    }
  }

  return { init, loadStats };
})();
