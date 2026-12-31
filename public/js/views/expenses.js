/* RentBill — Expenses Module */

var AppExpenses = window.AppExpenses = (() => {
  let expenses = [];

  async function init() {
    if (window.AppTenants) {
      await AppTenants.loadProperties();
    }
    await loadExpenses();
  }

  async function loadExpenses() {
    try {
      expenses = (await API.getExpenses()) || [];
      renderExpenses();
    } catch (err) {
      App.showToast('Failed to load expenses: ' + err.message, 'error');
    }
  }

  function onFilterChange() {
    renderExpenses();
  }

  function renderExpenses() {
    const tbody = document.getElementById('expenses-table-body');
    if (!tbody) return;
    tbody.innerHTML = '';

    const propEl = document.getElementById('exp-prop-filter');
    const catEl = document.getElementById('exp-cat-filter');
    const propFilters = window.AppSelect ? AppSelect.getValues(propEl) : (propEl?.value ? [propEl.value] : []);
    const catFilters = window.AppSelect ? AppSelect.getValues(catEl) : (catEl?.value ? [catEl.value] : []);

    const filtered = expenses.filter((e) => {
      if (propFilters.length > 0 && !propFilters.includes(String(e.property_id || ''))) return false;
      if (catFilters.length > 0 && !catFilters.includes(e.category)) return false;
      return true;
    });

    if (filtered.length === 0) {
      tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No expenses found.</td></tr>`;
      return;
    }

    for (const e of filtered) {
      const actionHtml = App.actionMenuButton([
        { label: 'Edit', icon: 'pencil', tone: 'edit', onClick: () => openExpenseModal(e.id) },
        { label: 'Delete', icon: 'trash-2', danger: true, onClick: () => deleteExpense(e.id) },
      ]);
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td><strong>${escapeHtml(e.title)}</strong></td>
        <td>${escapeHtml(e.property_name || 'General')}</td>
        <td>${escapeHtml(e.category)}</td>
        <td class="amount-inr">${API.formatINR(e.amount || 0)}</td>
        <td>${escapeHtml((e.expense_date || '').slice(0, 10))}</td>
        <td>${escapeHtml(e.paid_to || '-')}</td>
        <td class="actions-cell">${actionHtml}</td>
      `;
      tbody.appendChild(tr);
    }
    App.refreshIcons();
  }

  async function openExpenseModal(id = null) {
    if (window.AppTenants) {
      await AppTenants.loadProperties();
    }
    document.getElementById('exp-edit-id').value = id || '';
    if (id) {
      const e = expenses.find((x) => x.id === id);
      if (!e) return;
      document.getElementById('exp-modal-title').textContent = 'Edit Expense';
      document.getElementById('exp-title').value = e.title;
      document.getElementById('exp-property').value = e.property_id || '';
      document.getElementById('exp-category').value = e.category;
      document.getElementById('exp-amount').value = API.paiseToRupees(e.amount);
      document.getElementById('exp-date').value = (e.expense_date || '').slice(0, 10);
      document.getElementById('exp-method').value = e.payment_method || 'Cash';
      document.getElementById('exp-paidto').value = e.paid_to || '';
      document.getElementById('exp-notes').value = e.notes || '';
    } else {
      document.getElementById('exp-modal-title').textContent = 'Add Expense';
      document.getElementById('exp-title').value = '';
      document.getElementById('exp-property').value = '';
      document.getElementById('exp-category').value = 'Maintenance';
      document.getElementById('exp-amount').value = '';
      document.getElementById('exp-date').value = new Date().toISOString().slice(0, 10);
      document.getElementById('exp-method').value = 'Cash';
      document.getElementById('exp-paidto').value = '';
      document.getElementById('exp-notes').value = '';
    }
    App.openModal('modal-expense');
  }

  async function saveExpense() {
    const id = document.getElementById('exp-edit-id').value;
    const propVal = document.getElementById('exp-property').value;
    const payload = {
      property_id: propVal ? parseInt(propVal) : null,
      title: document.getElementById('exp-title').value.trim(),
      category: document.getElementById('exp-category').value,
      amount: API.rupeesToPaise(document.getElementById('exp-amount').value),
      expense_date: document.getElementById('exp-date').value,
      payment_method: document.getElementById('exp-method').value,
      paid_to: document.getElementById('exp-paidto').value.trim(),
      notes: document.getElementById('exp-notes').value.trim(),
    };

    if (!payload.title || !payload.amount || payload.amount <= 0 || !payload.expense_date) {
      App.showToast('Title, positive amount, and date are required', 'error');
      return;
    }

    try {
      if (id) {
        await API.updateExpense(id, payload);
        App.showToast('Expense updated', 'success');
      } else {
        await API.createExpense(payload);
        App.showToast('Expense saved', 'success');
      }
      App.closeModal('modal-expense');
      await loadExpenses();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Save failed: ' + err.message, 'error');
    }
  }

  async function deleteExpense(id) {
    if (!(await App.confirm('Delete this expense?', { title: 'Delete Expense', confirmLabel: 'Delete' }))) return;
    try {
      await API.deleteExpense(id);
      App.showToast('Expense deleted', 'success');
      await loadExpenses();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Delete failed: ' + err.message, 'error');
    }
  }

  return { init, loadExpenses, renderExpenses, onFilterChange, openExpenseModal, saveExpense, deleteExpense };
})();
