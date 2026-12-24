/* RentBill — Reports & Audit Module */

var AppReports = window.AppReports = (() => {
  let listenersBound = false;
  let lastSummary = null;
  let lastAging = [];
  let agingLimit = 20;
  let agingOffset = 0;
  let agingTotal = 0;
  let lastSettings = {};
  let lastBills = [];
  let lastPayments = [];
  let lastExpenses = [];
  let lastCreditNotes = [];

  function bindListeners() {
    if (listenersBound) return;
    listenersBound = true;
    document.getElementById('rep-period')?.addEventListener('change', onPeriodChange);
    document.getElementById('rep-from')?.addEventListener('change', () => reloadAll());
    document.getElementById('rep-to')?.addEventListener('change', () => reloadAll());
    document.getElementById('rep-include-aging')?.addEventListener('change', () => toggleAgingSection());
    document.getElementById('rep-include-ledger')?.addEventListener('change', () => toggleDetailedLedger());
  }

  function computeFinancialYear(offsetYears = 0) {
    const now = new Date();
    const m = now.getMonth() + 1;
    const fyStartYear = (m >= 4 ? now.getFullYear() : now.getFullYear() - 1) + offsetYears;
    return {
      from: `${fyStartYear}-04-01`,
      to: `${fyStartYear + 1}-03-31`,
      label: `FY ${fyStartYear}-${String(fyStartYear + 1).slice(-2)} (01 Apr ${fyStartYear} – 31 Mar ${fyStartYear + 1})`,
    };
  }

  function getSelectedRange() {
    const period = document.getElementById('rep-period')?.value || 'ALL';
    if (period === 'FY_CURRENT') return computeFinancialYear(0);
    if (period === 'FY_PREV') return computeFinancialYear(-1);
    if (period === 'THIS_MONTH') {
      const now = new Date();
      const y = now.getFullYear();
      const m = now.getMonth() + 1;
      const lastDay = new Date(y, m, 0).getDate();
      const ym = `${y}-${String(m).padStart(2, '0')}`;
      return {
        from: `${ym}-01`,
        to: `${ym}-${String(lastDay).padStart(2, '0')}`,
        label: now.toLocaleDateString('en-IN', { month: 'short', year: 'numeric' }),
      };
    }
    if (period === 'CUSTOM') {
      const from = document.getElementById('rep-from')?.value || '';
      const to = document.getElementById('rep-to')?.value || '';
      let label = 'Custom Range';
      if (from && to) label = `${from} to ${to}`;
      else if (from) label = `From ${from}`;
      else if (to) label = `Up to ${to}`;
      return { from, to, label };
    }
    return { from: '', to: '', label: 'All Time' };
  }

  async function onPeriodChange() {
    const period = document.getElementById('rep-period')?.value || 'ALL';
    const customWrap = document.getElementById('rep-custom-range');
    if (customWrap) {
      customWrap.style.display = period === 'CUSTOM' ? 'inline-flex' : 'none';
      if (period === 'CUSTOM') {
        const fromEl = document.getElementById('rep-from');
        const toEl = document.getElementById('rep-to');
        if (fromEl && !fromEl.value) fromEl.value = computeFinancialYear(0).from;
        if (toEl && !toEl.value) toEl.value = new Date().toISOString().slice(0, 10);
      }
    }
    await reloadAll();
  }

  async function init() {
    bindListeners();
    await reloadAll();
  }

  async function reloadAll() {
    const range = getSelectedRange();
    if (range.from && range.to && range.from > range.to) {
      App.showToast('From date cannot be after To date', 'error');
      return;
    }
    const labelEl = document.getElementById('rep-period-label');
    if (labelEl) labelEl.textContent = range.label;
    const auditPeriodEl = document.getElementById('rep-audit-period');
    if (auditPeriodEl) auditPeriodEl.textContent = `Period: ${range.label}`;
    const docPeriodEl = document.getElementById('rep-doc-period');
    if (docPeriodEl) docPeriodEl.textContent = range.label;

    const jobs = [loadHeaderSettings(), loadSummary(range)];
    if (document.getElementById('rep-include-aging')?.checked) {
      jobs.push(loadAging());
    }
    await Promise.all(jobs);
    if (document.getElementById('rep-include-ledger')?.checked) {
      await loadDetailedRegisters(range);
    }
  }

  async function loadHeaderSettings() {
    try {
      const s = (await API.getSettings()) || {};
      lastSettings = s;
      const entityEl = document.getElementById('rep-audit-entity');
      const contactEl = document.getElementById('rep-audit-contact');
      if (entityEl) entityEl.textContent = s.landlord_name || 'RentBill Financial Statement';
      const signoffEntityEl = document.getElementById('rep-signoff-entity');
      if (signoffEntityEl) signoffEntityEl.textContent = s.landlord_name || 'Authorised Signatory';
      if (contactEl) {
        const parts = [];
        if (s.landlord_phone) parts.push(`Phone: ${s.landlord_phone}`);
        if (s.landlord_upi) parts.push(`UPI: ${s.landlord_upi}`);
        contactEl.textContent = parts.join(' | ');
      }
    } catch (_) {}
  }

  async function loadSummary(range = getSelectedRange()) {
    try {
      const data = await API.getReportSummary(range.from, range.to);
      lastSummary = data;
      const collectedText = API.formatINR(data.total_collected || 0);
      const outstandingText = API.formatINR(data.total_outstanding || 0);
      const expensesText = API.formatINR(data.total_expenses || 0);
      const net = data.net_income || 0;
      const netText = API.formatINR(net);
      const depositsText = API.formatINR(data.deposits_held || 0);

      document.getElementById('rep-collected').textContent = collectedText;
      document.getElementById('rep-outstanding').textContent = outstandingText;
      document.getElementById('rep-expenses').textContent = expensesText;
      const netEl = document.getElementById('rep-net');
      netEl.textContent = netText;
      netEl.className = 'stat-value ' + (net >= 0 ? 'success' : 'danger');
      const depEl = document.getElementById('rep-deposits');
      if (depEl) depEl.textContent = depositsText;

      const setDoc = (id, val) => {
        const el = document.getElementById(id);
        if (el) el.textContent = val;
      };
      setDoc('rep-doc-collected', collectedText);
      setDoc('rep-doc-expenses', expensesText);
      setDoc('rep-doc-net', netText);
      const docNetEl = document.getElementById('rep-doc-net');
      if (docNetEl) docNetEl.className = 'amount-inr ' + (net >= 0 ? 'rep-income' : 'rep-expense');
      setDoc('rep-doc-outstanding', outstandingText);
      setDoc('rep-doc-deposits', depositsText);

      // Monthly breakdown
      const mBody = document.getElementById('rep-monthly-body');
      const mFoot = document.getElementById('rep-monthly-foot');
      const months = data.monthly_breakdown || [];
      let sumBilled = 0, sumColl = 0, sumExp = 0, sumNet = 0;
      mBody.innerHTML = months.length
        ? months.map((m) => {
            sumBilled += m.billed || 0;
            sumColl += m.collected || 0;
            sumExp += m.expenses || 0;
            sumNet += m.net || 0;
            const netCls = (m.net || 0) >= 0 ? 'rep-income' : 'rep-expense';
            return `
            <tr>
              <td><strong>${escapeHtml(m.month)}</strong></td>
              <td class="amount-inr">${API.formatINR(m.billed)}</td>
              <td class="amount-inr rep-income">${API.formatINR(m.collected)}</td>
              <td class="amount-inr rep-expense">${API.formatINR(m.expenses)}</td>
              <td class="amount-inr ${netCls}"><strong>${API.formatINR(m.net)}</strong></td>
            </tr>`;
          }).join('')
        : `<tr><td colspan="5" style="text-align:center;color:var(--text-muted);">No monthly data in selected period.</td></tr>`;
      if (mFoot) {
        const sumNetCls = sumNet >= 0 ? 'rep-income' : 'rep-expense';
        mFoot.innerHTML = months.length
          ? `<tr class="table-total-row">
              <td>Total (${months.length} ${months.length === 1 ? 'month' : 'months'})</td>
              <td class="amount-inr">${API.formatINR(sumBilled)}</td>
              <td class="amount-inr rep-income">${API.formatINR(sumColl)}</td>
              <td class="amount-inr rep-expense">${API.formatINR(sumExp)}</td>
              <td class="amount-inr ${sumNetCls}">${API.formatINR(sumNet)}</td>
            </tr>`
          : '';
      }

      // Collections by method
      const methBody = document.getElementById('rep-methods-body');
      const methFoot = document.getElementById('rep-methods-foot');
      const methods = data.collection_by_method || [];
      let sumMethods = 0;
      methBody.innerHTML = methods.length
        ? methods.map((x) => {
            sumMethods += x.total || 0;
            return `<tr><td>${escapeHtml(x.method)}</td><td class="amount-inr rep-income">${API.formatINR(x.total)}</td></tr>`;
          }).join('')
        : `<tr><td colspan="2" style="text-align:center;color:var(--text-muted);">No collections in period.</td></tr>`;
      if (methFoot) {
        methFoot.innerHTML = methods.length
          ? `<tr class="table-total-row"><td>Total</td><td class="amount-inr rep-income">${API.formatINR(sumMethods)}</td></tr>`
          : '';
      }

      // Expenses by category
      const catBody = document.getElementById('rep-categories-body');
      const catFoot = document.getElementById('rep-categories-foot');
      const cats = data.expense_by_category || [];
      let sumCats = 0;
      catBody.innerHTML = cats.length
        ? cats.map((x) => {
            sumCats += x.total || 0;
            return `<tr><td>${escapeHtml(x.category)}</td><td class="amount-inr rep-expense">${API.formatINR(x.total)}</td></tr>`;
          }).join('')
        : `<tr><td colspan="2" style="text-align:center;color:var(--text-muted);">No expenses in period.</td></tr>`;
      if (catFoot) {
        catFoot.innerHTML = cats.length
          ? `<tr class="table-total-row"><td>Total</td><td class="amount-inr rep-expense">${API.formatINR(sumCats)}</td></tr>`
          : '';
      }
    } catch (err) {
      App.showToast('Failed to load report summary: ' + err.message, 'error');
    }
  }

  async function loadAging() {
    try {
      const res = await API.getReportAgingPaged(agingLimit, agingOffset);
      const aging = res.items || [];
      agingTotal = res.total || 0;
      if (aging.length === 0 && agingTotal > 0 && agingOffset > 0) {
        agingOffset = Math.max(0, Math.floor((agingTotal - 1) / agingLimit) * agingLimit);
        return loadAging();
      }
      lastAging = aging;
      const tbody = document.getElementById('aging-table-body');
      const tfoot = document.getElementById('aging-table-foot');
      tbody.innerHTML = '';

      if (aging.length === 0) {
        tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No outstanding balances.</td></tr>`;
        if (tfoot) tfoot.innerHTML = '';
        App.renderPagination('aging-pagination', { total: 0 });
        return;
      }

      let sCurr = 0, s30 = 0, s60 = 0, s90 = 0, sTot = 0;
      for (const a of aging) {
        sCurr += a.current || 0;
        s30 += a.overdue_30 || 0;
        s60 += a.overdue_60 || 0;
        s90 += a.overdue_90 || 0;
        sTot += a.total_outstanding || 0;
        const tr = document.createElement('tr');
        tr.innerHTML = `
          <td><strong>${escapeHtml(a.tenant_name)}</strong></td>
          <td>${escapeHtml(a.property_name || '-')}</td>
          <td class="amount-inr">${API.formatINR(a.current || 0)}</td>
          <td class="amount-inr">${API.formatINR(a.overdue_30 || 0)}</td>
          <td class="amount-inr">${API.formatINR(a.overdue_60 || 0)}</td>
          <td class="amount-inr${a.overdue_90 > 0 ? ' rep-expense' : ''}">${API.formatINR(a.overdue_90 || 0)}</td>
          <td class="amount-inr"><strong>${API.formatINR(a.total_outstanding || 0)}</strong></td>
        `;
        tbody.appendChild(tr);
      }
      if (tfoot) {
        tfoot.innerHTML = `<tr class="table-total-row">
          <td colspan="2">${agingTotal > aging.length ? `Page Subtotal (${aging.length} of ${agingTotal})` : `Total (${aging.length} ${aging.length === 1 ? 'tenant' : 'tenants'})`}</td>
          <td class="amount-inr">${API.formatINR(sCurr)}</td>
          <td class="amount-inr">${API.formatINR(s30)}</td>
          <td class="amount-inr">${API.formatINR(s60)}</td>
          <td class="amount-inr${s90 > 0 ? ' rep-expense' : ''}">${API.formatINR(s90)}</td>
          <td class="amount-inr">${API.formatINR(sTot)}</td>
        </tr>`;
      }
      App.renderPagination('aging-pagination', {
        total: agingTotal,
        limit: agingLimit,
        offset: agingOffset,
        onPageChange: (page) => {
          agingOffset = (page - 1) * agingLimit;
          loadAging();
        },
        onLimitChange: (sz) => {
          agingLimit = sz;
          agingOffset = 0;
          loadAging();
        },
      });
    } catch (err) {
      console.error('Aging error:', err);
    }
  }

  function inDateRange(dateStr, from, to) {
    const d = String(dateStr || '').slice(0, 10);
    if (!d) return !from && !to;
    if (from && d < from) return false;
    if (to && d > to) return false;
    return true;
  }

  function inMonthRange(ym, from, to) {
    const m = String(ym || '').slice(0, 7);
    if (!m) return !from && !to;
    if (from && m < from.slice(0, 7)) return false;
    if (to && m > to.slice(0, 7)) return false;
    return true;
  }

  async function fetchRegisters(range) {
    const [bills, payments, expenses, creditNotes] = await Promise.all([
      API.getBills().catch(() => []),
      API.getPayments().catch(() => []),
      API.getExpenses().catch(() => []),
      API.getCreditNotes().catch(() => []),
    ]);

    const billById = new Map();
    for (const b of (bills || [])) {
      billById.set(b.id, b);
    }

    lastBills = (bills || []).filter((b) => inMonthRange(b.billing_month, range.from, range.to));
    lastPayments = (payments || [])
      .filter((p) => inDateRange(p.payment_date, range.from, range.to))
      .map((p) => {
        const b = billById.get(p.bill_id);
        return {
          ...p,
          bill_number: b ? b.bill_number : `#${p.bill_id}`,
          tenant_name: b ? (b.tenant_name || `Tenant #${b.tenant_id}`) : '-',
        };
      });
    lastExpenses = (expenses || []).filter((e) => inDateRange(e.expense_date, range.from, range.to));
    lastCreditNotes = (creditNotes || []).filter((c) => inDateRange(c.issue_date, range.from, range.to));
  }

  async function loadDetailedRegisters(range = getSelectedRange()) {
    await fetchRegisters(range);

    // 1. Bills Register
    const bBody = document.getElementById('rep-bills-body');
    const bFoot = document.getElementById('rep-bills-foot');
    const bCount = document.getElementById('rep-bills-count');
    if (bCount) bCount.textContent = `(${lastBills.length})`;
    let bTot = 0, bPaid = 0, bBal = 0;
    bBody.innerHTML = lastBills.length
      ? lastBills.map((b) => {
          const bal = b.carried_to_bill_id ? 0 : Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
          bTot += b.total_amount || 0;
          bPaid += b.paid_amount || 0;
          bBal += bal;
          return `
            <tr>
              <td>${escapeHtml(String(b.issue_date || '').slice(0, 10))}</td>
              <td><code>${escapeHtml(b.bill_number)}</code></td>
              <td>${escapeHtml(b.tenant_name || ('Tenant #' + b.tenant_id))}</td>
              <td>${escapeHtml(b.billing_month)}</td>
              <td>${escapeHtml(b.bill_type || 'MONTHLY')}</td>
              <td class="amount-inr">${API.formatINR(b.total_amount || 0)}</td>
              <td class="amount-inr rep-income">${API.formatINR(b.paid_amount || 0)}</td>
              <td class="amount-inr ${bal > 0 ? 'rep-expense' : ''}">${API.formatINR(bal)}</td>
              <td><span class="status-badge status-${escapeHtml(b.status)}">${escapeHtml(b.status)}</span></td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="9" style="text-align:center;color:var(--text-muted);">No bills in selected period.</td></tr>`;
    if (bFoot) {
      bFoot.innerHTML = lastBills.length
        ? `<tr class="table-total-row">
            <td colspan="5">Total</td>
            <td class="amount-inr">${API.formatINR(bTot)}</td>
            <td class="amount-inr rep-income">${API.formatINR(bPaid)}</td>
            <td class="amount-inr ${bBal > 0 ? 'rep-expense' : ''}">${API.formatINR(bBal)}</td>
            <td></td>
          </tr>`
        : '';
    }

    // 2. Payments Register
    const pBody = document.getElementById('rep-payments-body');
    const pFoot = document.getElementById('rep-payments-foot');
    const pCount = document.getElementById('rep-payments-count');
    if (pCount) pCount.textContent = `(${lastPayments.length})`;
    let pTot = 0;
    pBody.innerHTML = lastPayments.length
      ? lastPayments.map((p) => {
          pTot += p.amount || 0;
          return `
            <tr>
              <td>${escapeHtml(String(p.payment_date || '').slice(0, 10))}</td>
              <td><code>${escapeHtml(p.bill_number)}</code></td>
              <td>${escapeHtml(p.tenant_name)}</td>
              <td>${escapeHtml(p.payment_method)}</td>
              <td>${escapeHtml(p.reference_no || '-')}</td>
              <td class="amount-inr rep-income">${API.formatINR(p.amount || 0)}</td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="6" style="text-align:center;color:var(--text-muted);">No payments in selected period.</td></tr>`;
    if (pFoot) {
      pFoot.innerHTML = lastPayments.length
        ? `<tr class="table-total-row"><td colspan="5">Total</td><td class="amount-inr rep-income">${API.formatINR(pTot)}</td></tr>`
        : '';
    }

    // 3. Expenses Register
    const eBody = document.getElementById('rep-expenses-body');
    const eFoot = document.getElementById('rep-expenses-foot');
    const eCount = document.getElementById('rep-expenses-count');
    if (eCount) eCount.textContent = `(${lastExpenses.length})`;
    let eTot = 0;
    eBody.innerHTML = lastExpenses.length
      ? lastExpenses.map((e) => {
          eTot += e.amount || 0;
          return `
            <tr>
              <td>${escapeHtml(String(e.expense_date || '').slice(0, 10))}</td>
              <td>${escapeHtml(e.title)}</td>
              <td>${escapeHtml(e.property_name || 'General')}</td>
              <td>${escapeHtml(e.category)}</td>
              <td>${escapeHtml(e.paid_to || '-')}</td>
              <td>${escapeHtml(e.payment_method || '-')}</td>
              <td class="amount-inr rep-expense">${API.formatINR(e.amount || 0)}</td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="7" style="text-align:center;color:var(--text-muted);">No expenses in selected period.</td></tr>`;
    if (eFoot) {
      eFoot.innerHTML = lastExpenses.length
        ? `<tr class="table-total-row"><td colspan="6">Total</td><td class="amount-inr rep-expense">${API.formatINR(eTot)}</td></tr>`
        : '';
    }

    // 4. Credit Notes Register
    const cBody = document.getElementById('rep-cn-body');
    const cFoot = document.getElementById('rep-cn-foot');
    const cCount = document.getElementById('rep-cn-count');
    if (cCount) cCount.textContent = `(${lastCreditNotes.length})`;
    let cTot = 0;
    cBody.innerHTML = lastCreditNotes.length
      ? lastCreditNotes.map((cn) => {
          cTot += cn.amount || 0;
          return `
            <tr>
              <td>${escapeHtml(String(cn.issue_date || '').slice(0, 10))}</td>
              <td><code>${escapeHtml(cn.credit_number)}</code></td>
              <td>${escapeHtml(cn.tenant_name || ('Tenant #' + cn.tenant_id))}</td>
              <td>${escapeHtml(cn.reason || '-')}</td>
              <td><span class="status-badge status-${escapeHtml(cn.status)}">${escapeHtml(cn.status)}</span></td>
              <td class="amount-inr">${API.formatINR(cn.amount || 0)}</td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="6" style="text-align:center;color:var(--text-muted);">No credit notes in selected period.</td></tr>`;
    if (cFoot) {
      cFoot.innerHTML = lastCreditNotes.length
        ? `<tr class="table-total-row"><td colspan="5">Total</td><td class="amount-inr">${API.formatINR(cTot)}</td></tr>`
        : '';
    }
  }

  async function toggleAgingSection() {
    const checked = !!document.getElementById('rep-include-aging')?.checked;
    const sec = document.getElementById('rep-aging-section');
    if (!sec) return;
    sec.style.display = checked ? 'block' : 'none';
    if (checked) {
      await loadAging();
    }
  }

  async function toggleDetailedLedger() {
    const checked = !!document.getElementById('rep-include-ledger')?.checked;
    const sec = document.getElementById('rep-ledger-section');
    if (!sec) return;
    sec.style.display = checked ? 'block' : 'none';
    if (checked) {
      await loadDetailedRegisters();
    }
  }

  function csvCell(val) {
    let s = val === null || val === undefined ? '' : String(val);
    if (/^[=+\-@\t\r]/.test(s)) {
      s = "'" + s;
    }
    if (/[",\n\r]/.test(s)) {
      s = '"' + s.replace(/"/g, '""') + '"';
    }
    return s;
  }

  function formatINRPlainCSV(paise) {
    return (Math.round(Number(paise) || 0) / 100).toFixed(2);
  }

  async function exportCSV() {
    try {
      const range = getSelectedRange();
      if (!lastSummary) await loadSummary(range);
      await fetchRegisters(range);

      const rows = [];
      const addRow = (arr) => rows.push(arr.map(csvCell).join(','));

      addRow(['RentBill Financial & Audit Report']);
      addRow(['Entity', lastSettings.landlord_name || 'RentBill']);
      if (lastSettings.landlord_phone) addRow(['Phone', lastSettings.landlord_phone]);
      addRow(['Period', range.label]);
      addRow(['Generated On', new Date().toISOString().slice(0, 10)]);
      addRow([]);

      addRow(['SUMMARY (INR)']);
      addRow(['Total Collected', formatINRPlainCSV(lastSummary?.total_collected || 0)]);
      addRow(['Total Expenses', formatINRPlainCSV(lastSummary?.total_expenses || 0)]);
      addRow(['Net Cashflow', formatINRPlainCSV(lastSummary?.net_income || 0)]);
      addRow(['Active Receivables (Current)', formatINRPlainCSV(lastSummary?.total_outstanding || 0)]);
      addRow(['Security Deposits Held (Liability)', formatINRPlainCSV(lastSummary?.deposits_held || 0)]);
      addRow([]);

      addRow(['MONTHLY BREAKDOWN (INR)']);
      addRow(['Month', 'Billed', 'Collected', 'Expenses', 'Net Cashflow']);
      for (const m of (lastSummary?.monthly_breakdown || [])) {
        addRow([m.month, formatINRPlainCSV(m.billed), formatINRPlainCSV(m.collected), formatINRPlainCSV(m.expenses), formatINRPlainCSV(m.net)]);
      }
      addRow([]);

      addRow(['BILLS']);
      addRow(['Issue Date', 'Bill #', 'Tenant', 'Property', 'Month', 'Type', 'Total (INR)', 'Paid (INR)', 'Balance (INR)', 'Status']);
      for (const b of lastBills) {
        const bal = b.carried_to_bill_id ? 0 : Math.max(0, (b.total_amount || 0) - (b.paid_amount || 0));
        addRow([String(b.issue_date || '').slice(0, 10), b.bill_number, b.tenant_name || '', b.property_name || '', b.billing_month, b.bill_type || 'MONTHLY', formatINRPlainCSV(b.total_amount), formatINRPlainCSV(b.paid_amount), formatINRPlainCSV(bal), b.status]);
      }
      addRow([]);

      addRow(['PAYMENTS']);
      addRow(['Date', 'Bill #', 'Tenant', 'Method', 'Reference / UTR', 'Amount (INR)', 'Notes']);
      for (const p of lastPayments) {
        addRow([String(p.payment_date || '').slice(0, 10), p.bill_number, p.tenant_name, p.payment_method, p.reference_no || '', formatINRPlainCSV(p.amount), p.notes || '']);
      }
      addRow([]);

      addRow(['EXPENSES']);
      addRow(['Date', 'Title', 'Property', 'Category', 'Paid To', 'Method', 'Amount (INR)', 'Notes']);
      for (const e of lastExpenses) {
        addRow([String(e.expense_date || '').slice(0, 10), e.title, e.property_name || 'General', e.category, e.paid_to || '', e.payment_method || '', formatINRPlainCSV(e.amount), e.notes || '']);
      }
      addRow([]);

      addRow(['CREDIT NOTES']);
      addRow(['Issue Date', 'Credit #', 'Tenant', 'Reason', 'Status', 'Amount (INR)']);
      for (const c of lastCreditNotes) {
        addRow([String(c.issue_date || '').slice(0, 10), c.credit_number, c.tenant_name || '', c.reason || '', c.status, formatINRPlainCSV(c.amount)]);
      }

      const blob = new Blob(['\uFEFF' + rows.join('\r\n')], { type: 'text/csv;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `rentbill_audit_${new Date().toISOString().slice(0, 10)}.csv`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      App.showToast('Audit CSV exported', 'success');
    } catch (err) {
      App.showToast('CSV export failed: ' + err.message, 'error');
    }
  }

  function printReport() {
    const metaEl = document.getElementById('rep-print-meta');
    const signDateEl = document.getElementById('rep-signoff-date');
    const now = new Date();
    const dateStr = now.toISOString().slice(0, 10);
    const formattedDate = now.toLocaleDateString('en-IN', { day: '2-digit', month: 'short', year: 'numeric' });
    const formattedTime = now.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit' });
    if (metaEl) {
      metaEl.textContent = `Generated: ${formattedDate}, ${formattedTime}`;
    }
    if (signDateEl) {
      signDateEl.textContent = formattedDate;
    }
    const existingStyle = document.getElementById('rep-print-page-style');
    if (existingStyle) existingStyle.remove();
    const pageStyle = document.createElement('style');
    pageStyle.id = 'rep-print-page-style';
    pageStyle.textContent = `@media print {
      @page {
        size: A4 portrait;
        margin: 12mm 12mm 16mm 12mm;
        @bottom-left {
          content: "RentBill — Statement of Accounts";
          font-family: sans-serif;
          font-size: 7.5pt;
          color: #000;
        }
        @bottom-right {
          content: "Page " counter(page) " of " counter(pages);
          font-family: sans-serif;
          font-size: 7.5pt;
          font-weight: 700;
          color: #000;
        }
      }
    }`;
    document.head.appendChild(pageStyle);

    const prevTitle = document.title;
    document.title = `RentBill Audit Report - ${dateStr}`;
    const restore = () => {
      document.title = prevTitle;
      pageStyle.remove();
      window.removeEventListener('afterprint', restore);
    };
    window.addEventListener('afterprint', restore);
    window.print();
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

  return { init, loadSummary, loadAging, printReport, exportCSV, exportBackup, doRestore };
})();
