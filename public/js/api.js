/* RentBill — API Module (INR only) */

var API = window.API = (() => {
  const BASE = '';

  function buildHeaders(extra = {}) {
    const headers = {
      'Content-Type': 'application/json',
      ...extra,
    };
    const appToken = sessionStorage.getItem('rb_app_token');
    if (appToken) {
      headers['X-RentBill-Token'] = appToken;
    }
    return headers;
  }

  async function fetchRawWithAuth(path, options = {}) {
    const headers = buildHeaders(options.headers || {});
    const isAuthEndpoint = path.startsWith('/api/auth');

    const res = await fetch(BASE + path, {
      ...options,
      headers,
      credentials: 'same-origin',
    });

    if (res.status === 401 && !isAuthEndpoint) {
      if (window.App && App.Auth) App.Auth.lockApp();
      throw new Error('Session expired');
    }

    const ct = res.headers.get('content-type') || '';
    const payload = ct.includes('application/json') ? await res.json() : await res.text();

    if (!res.ok) {
      const msg = (payload && typeof payload === 'object' && payload.error)
        ? payload.error
        : (typeof payload === 'string' && payload ? payload : `Request failed (${res.status})`);
      throw new Error(msg);
    }

    return { res, payload };
  }

  async function fetchWithAuth(path, options = {}) {
    const { payload } = await fetchRawWithAuth(path, options);
    return payload;
  }

  async function fetchPagedWithAuth(path, options = {}) {
    const { res, payload } = await fetchRawWithAuth(path, options);
    const items = Array.isArray(payload) ? payload : [];
    const totalHdr = parseInt(res.headers.get('X-Total-Count') || '', 10);
    return {
      items,
      total: Number.isFinite(totalHdr) ? totalHdr : items.length,
    };
  }

  function buildQuery(paramsObj) {
    const params = [];
    for (const [k, v] of Object.entries(paramsObj || {})) {
      if (v === undefined || v === null || v === '' || v === false) continue;
      if (Array.isArray(v)) {
        if (v.length === 0) continue;
        params.push(`${encodeURIComponent(k)}=${encodeURIComponent(v.join(','))}`);
      } else {
        params.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
      }
    }
    return params.length ? `?${params.join('&')}` : '';
  }

  async function fetchBlobWithAuth(path) {
    const headers = buildHeaders();
    delete headers['Content-Type'];
    const res = await fetch(BASE + path, {
      headers,
      credentials: 'same-origin',
    });
    if (res.status === 401) {
      if (window.App && App.Auth) App.Auth.lockApp();
      throw new Error('Session expired');
    }
    if (!res.ok) {
      throw new Error(`Export failed (${res.status})`);
    }
    return res.blob();
  }

  // ── Health & Info ──
  const getHealth = () => fetchWithAuth('/api/health');
  const getInfo = () => fetchWithAuth('/api/info');

  // ── Auth ──
  const authStatus = () => fetchWithAuth('/api/auth/status');
  const authVerify = (pin) => fetchWithAuth('/api/auth/verify', { method: 'POST', body: JSON.stringify({ pin }) });
  const authSetPIN = (pin, current_pin = '') => fetchWithAuth('/api/auth/set-pin', { method: 'POST', body: JSON.stringify({ pin, current_pin }) });
  const authDisablePIN = (current_pin = '') => fetchWithAuth('/api/auth/disable-pin', { method: 'POST', body: JSON.stringify({ current_pin }) });
  const authLogout = () => fetchWithAuth('/api/auth/logout', { method: 'POST' });

  // ── Properties ──
  const getProperties = () => fetchWithAuth('/api/properties');
  const getPropertiesPaged = (limit = 20, offset = 0) => fetchPagedWithAuth('/api/properties' + buildQuery({ limit, offset }));
  const createProperty = (data) => fetchWithAuth('/api/properties', { method: 'POST', body: JSON.stringify(data) });
  const updateProperty = (id, data) => fetchWithAuth(`/api/properties/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteProperty = (id) => fetchWithAuth(`/api/properties/${id}`, { method: 'DELETE' });

  // ── Tenants ──
  const getTenants = (all = false) => fetchWithAuth(all ? '/api/tenants?all=true' : '/api/tenants');
  const getTenantsPaged = ({ includeInactive = false, q = '', propertyIds = [], limit = 20, offset = 0 } = {}) =>
    fetchPagedWithAuth('/api/tenants' + buildQuery({
      all: includeInactive ? 'true' : '',
      q,
      property_ids: propertyIds,
      limit,
      offset,
    }));
  const createTenant = (data) => fetchWithAuth('/api/tenants', { method: 'POST', body: JSON.stringify(data) });
  const getTenant = (id) => fetchWithAuth(`/api/tenants/${id}`);
  const updateTenant = (id, data) => fetchWithAuth(`/api/tenants/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteTenant = (id) => fetchWithAuth(`/api/tenants/${id}`, { method: 'DELETE' });
  const getTenantLedger = (id) => fetchWithAuth(`/api/tenants/${id}/ledger`);
  const getVacatePreview = (id, vacateDate = '') => {
    const qs = vacateDate ? `?vacate_date=${encodeURIComponent(vacateDate)}` : '';
    return fetchWithAuth(`/api/tenants/${id}/vacate/preview${qs}`);
  };
  const vacateTenant = (id, data) => fetchWithAuth(`/api/tenants/${id}/vacate`, { method: 'POST', body: JSON.stringify(data) });

  // ── Bills ──
  // ── Bills ──
  const getBills = (month = '', limit = 0, offset = 0) => {
    let url = '/api/bills';
    const params = [];
    if (month) params.push(`month=${encodeURIComponent(month)}`);
    if (limit > 0) params.push(`limit=${limit}`);
    if (offset > 0) params.push(`offset=${offset}`);
    if (params.length) url += '?' + params.join('&');
    return fetchWithAuth(url);
  };
  const getBillsPaged = ({ month = '', q = '', statuses = [], limit = 20, offset = 0 } = {}) =>
    fetchPagedWithAuth('/api/bills' + buildQuery({ month, q, statuses, limit, offset }));
  const createBill = (data) => fetchWithAuth('/api/bills', { method: 'POST', body: JSON.stringify(data) });
  const getBill = (id) => fetchWithAuth(`/api/bills/${id}`);
  const updateBill = (id, data) => fetchWithAuth(`/api/bills/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteBill = (id) => fetchWithAuth(`/api/bills/${id}`, { method: 'DELETE' });
  const sendBill = (id) => fetchWithAuth(`/api/bills/${id}/send`, { method: 'POST' });
  const getBatchPreview = (month) => fetchWithAuth(`/api/bills/batch/preview?month=${encodeURIComponent(month)}`);
  const batchCreateBills = (month, entries, issueDate = '') => fetchWithAuth('/api/bills/batch', { method: 'POST', body: JSON.stringify({ month, issue_date: issueDate, entries }) });
  const getBillPayments = (id) => fetchWithAuth(`/api/bills/${id}/payments`);
  const recordPayment = (billId, data) => fetchWithAuth(`/api/bills/${billId}/payments`, { method: 'POST', body: JSON.stringify(data) });
  const printBill = (id) => fetchWithAuth(`/api/bills/${id}/print`, { method: 'POST' });

  // ── Payments ──
  const getPayments = () => fetchWithAuth('/api/payments');
  const updatePayment = (id, data) => fetchWithAuth(`/api/payments/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deletePayment = (id) => fetchWithAuth(`/api/payments/${id}`, { method: 'DELETE' });

  // ── Expenses ──
  const getExpenses = () => fetchWithAuth('/api/expenses');
  const getExpensesPaged = ({ propertyIds = [], categories = [], limit = 20, offset = 0 } = {}) =>
    fetchPagedWithAuth('/api/expenses' + buildQuery({ property_ids: propertyIds, categories, limit, offset }));
  const createExpense = (data) => fetchWithAuth('/api/expenses', { method: 'POST', body: JSON.stringify(data) });
  const updateExpense = (id, data) => fetchWithAuth(`/api/expenses/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteExpense = (id) => fetchWithAuth(`/api/expenses/${id}`, { method: 'DELETE' });

  // ── Credit Notes ──
  const getCreditNotes = (tenantId = '') => fetchWithAuth(tenantId ? `/api/credit-notes?tenant_id=${tenantId}` : '/api/credit-notes');
  const getCreditNotesPaged = ({ tenantId = 0, limit = 20, offset = 0 } = {}) =>
    fetchPagedWithAuth('/api/credit-notes' + buildQuery({ tenant_id: tenantId > 0 ? tenantId : '', limit, offset }));
  const createCreditNote = (data) => fetchWithAuth('/api/credit-notes', { method: 'POST', body: JSON.stringify(data) });
  const updateCreditNote = (id, data) => fetchWithAuth(`/api/credit-notes/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteCreditNote = (id) => fetchWithAuth(`/api/credit-notes/${id}`, { method: 'DELETE' });

  // ── Reports ──
  const getDashboard = () => fetchWithAuth('/api/dashboard');
  const getReportSummary = (from = '', to = '') => {
    const params = [];
    if (from) params.push(`from=${encodeURIComponent(from)}`);
    if (to) params.push(`to=${encodeURIComponent(to)}`);
    return fetchWithAuth(params.length ? `/api/reports/summary?${params.join('&')}` : '/api/reports/summary');
  };
  const getReportAging = () => fetchWithAuth('/api/reports/aging');
  const getReportAgingPaged = (limit = 20, offset = 0) =>
    fetchPagedWithAuth('/api/reports/aging' + buildQuery({ limit, offset }));

  // ── Settings & Backup ──
  const getSettings = () => fetchWithAuth('/api/settings');
  const setSetting = (key, value) => fetchWithAuth('/api/settings', { method: 'POST', body: JSON.stringify({ key, value: String(value) }) });
  const setDBPath = (payload) => fetchWithAuth('/api/settings/db-path', { method: 'POST', body: JSON.stringify(payload) });
  const testPrinter = () => fetchWithAuth('/api/settings/test-printer', { method: 'POST' });
  const backupExportBlob = () => fetchBlobWithAuth('/api/backup/export');
  const backupRestore = (data) => fetchWithAuth('/api/backup/restore', { method: 'POST', body: JSON.stringify(data) });

  // Convert between backend integer paise and UI rupee numbers.
  const paiseToRupees = (paise) => Math.round(Number(paise) || 0) / 100;
  const rupeesToPaise = (rupees) => Math.round((Number(rupees) || 0) * 100);

  function formatRupees(rupees) {
    const v = Math.round((Number(rupees) || 0) * 100) / 100;
    return new Intl.NumberFormat('en-IN', {
      style: 'currency',
      currency: 'INR',
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(v === 0 ? 0 : v);
  }

  // formatINR formats an integer paise amount from the API as INR currency.
  function formatINR(paise) {
    return formatRupees(paiseToRupees(paise));
  }

  // Amount in words (Indian numbering: lakh, crore) from integer paise,
  // e.g. 500000 -> "Five Thousand Rupees Only". Negatives use absolute value.
  function amountInWords(paiseAmount) {
    const v = Math.abs(Math.round(Number(paiseAmount) || 0));
    const rupees = Math.floor(v / 100);
    const paise = v % 100;

    const ones = ['', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine'];
    const teens = ['Ten', 'Eleven', 'Twelve', 'Thirteen', 'Fourteen', 'Fifteen', 'Sixteen', 'Seventeen', 'Eighteen', 'Nineteen'];
    const tens = ['', '', 'Twenty', 'Thirty', 'Forty', 'Fifty', 'Sixty', 'Seventy', 'Eighty', 'Ninety'];

    const convertTwoDigit = (n) => {
      if (n === 0) return '';
      if (n < 10) return ones[n];
      if (n < 20) return teens[n - 10];
      const t = Math.floor(n / 10);
      const u = n % 10;
      return u === 0 ? tens[t] : tens[t] + ' ' + ones[u];
    };

    const convertThreeDigit = (n) => {
      if (n === 0) return '';
      const parts = [];
      const h = Math.floor(n / 100);
      const r = n % 100;
      if (h > 0) parts.push(ones[h] + ' Hundred');
      if (r > 0) parts.push(convertTwoDigit(r));
      return parts.join(' ');
    };

    const convertGroup = (n, unit) => {
      if (n === 0) return '';
      const w = convertThreeDigit(n);
      if (!w) return '';
      return unit ? w + ' ' + unit : w;
    };

    let remaining = rupees;
    const crore = Math.floor(remaining / 10000000); remaining %= 10000000;
    const lakh = Math.floor(remaining / 100000); remaining %= 100000;
    const thousand = Math.floor(remaining / 1000); remaining %= 1000;
    const hundred = remaining;

    const words = [];
    const c = convertGroup(crore, 'Crore'); if (c) words.push(c);
    const l = convertGroup(lakh, 'Lakh'); if (l) words.push(l);
    const th = convertGroup(thousand, 'Thousand'); if (th) words.push(th);
    const hu = convertThreeDigit(hundred); if (hu) words.push(hu);

    let rupeeWord = 'Rupees';
    if (rupees === 1) rupeeWord = 'Rupee';
    if (words.length === 0) words.push('Zero');

    let result = words.join(' ') + ' ' + rupeeWord;
    if (paise > 0) {
      const pw = convertTwoDigit(paise);
      result += ' and ' + pw + ' ' + (paise === 1 ? 'Paisa' : 'Paise');
    }
    result += ' Only';
    return result;
  }

  return {
    fetchWithAuth, fetchPagedWithAuth, getHealth, getInfo,
    authStatus, authVerify, authSetPIN, authDisablePIN, authLogout,
    getProperties, getPropertiesPaged, createProperty, updateProperty, deleteProperty,
    getTenants, getTenantsPaged, createTenant, getTenant, updateTenant, deleteTenant, getTenantLedger,
    getVacatePreview, vacateTenant,
    getBills, getBillsPaged, createBill, getBill, updateBill, deleteBill, sendBill,
    getBatchPreview, batchCreateBills, getBillPayments, recordPayment, printBill,
    getPayments, updatePayment, deletePayment,
    getExpenses, getExpensesPaged, createExpense, updateExpense, deleteExpense,
    getCreditNotes, getCreditNotesPaged, createCreditNote, updateCreditNote, deleteCreditNote,
    getDashboard, getReportSummary, getReportAging, getReportAgingPaged,
    getSettings, setSetting, testPrinter, backupExportBlob, backupRestore,
    paiseToRupees,
    rupeesToPaise,
    formatRupees,
    formatINR,
    amountInWords,
  };
})();
