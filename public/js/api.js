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
    const sessionToken = localStorage.getItem('rb_session_token');
    if (sessionToken) {
      headers['Authorization'] = `Bearer ${sessionToken}`;
    }
    return headers;
  }

  async function fetchWithAuth(path, options = {}) {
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

    return payload;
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
  const createProperty = (data) => fetchWithAuth('/api/properties', { method: 'POST', body: JSON.stringify(data) });
  const updateProperty = (id, data) => fetchWithAuth(`/api/properties/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteProperty = (id) => fetchWithAuth(`/api/properties/${id}`, { method: 'DELETE' });

  // ── Tenants ──
  const getTenants = (all = false) => fetchWithAuth(all ? '/api/tenants?all=true' : '/api/tenants');
  const createTenant = (data) => fetchWithAuth('/api/tenants', { method: 'POST', body: JSON.stringify(data) });
  const getTenant = (id) => fetchWithAuth(`/api/tenants/${id}`);
  const updateTenant = (id, data) => fetchWithAuth(`/api/tenants/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteTenant = (id) => fetchWithAuth(`/api/tenants/${id}`, { method: 'DELETE' });
  const getTenantLedger = (id) => fetchWithAuth(`/api/tenants/${id}/ledger`);

  // ── Bills ──
  const getBills = (month = '') => fetchWithAuth(month ? `/api/bills?month=${encodeURIComponent(month)}` : '/api/bills');
  const createBill = (data) => fetchWithAuth('/api/bills', { method: 'POST', body: JSON.stringify(data) });
  const getBill = (id) => fetchWithAuth(`/api/bills/${id}`);
  const updateBill = (id, data) => fetchWithAuth(`/api/bills/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteBill = (id) => fetchWithAuth(`/api/bills/${id}`, { method: 'DELETE' });
  const sendBill = (id) => fetchWithAuth(`/api/bills/${id}/send`, { method: 'POST' });
  const getBatchPreview = (month) => fetchWithAuth(`/api/bills/batch/preview?month=${encodeURIComponent(month)}`);
  const batchCreateBills = (month, entries) => fetchWithAuth('/api/bills/batch', { method: 'POST', body: JSON.stringify({ month, entries }) });
  const getBillPayments = (id) => fetchWithAuth(`/api/bills/${id}/payments`);
  const recordPayment = (billId, data) => fetchWithAuth(`/api/bills/${billId}/payments`, { method: 'POST', body: JSON.stringify(data) });
  const printBill = (id) => fetchWithAuth(`/api/bills/${id}/print`, { method: 'POST' });

  // ── Payments ──
  const getPayments = () => fetchWithAuth('/api/payments');
  const updatePayment = (id, data) => fetchWithAuth(`/api/payments/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deletePayment = (id) => fetchWithAuth(`/api/payments/${id}`, { method: 'DELETE' });

  // ── Expenses ──
  const getExpenses = () => fetchWithAuth('/api/expenses');
  const createExpense = (data) => fetchWithAuth('/api/expenses', { method: 'POST', body: JSON.stringify(data) });
  const updateExpense = (id, data) => fetchWithAuth(`/api/expenses/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteExpense = (id) => fetchWithAuth(`/api/expenses/${id}`, { method: 'DELETE' });

  // ── Credit Notes ──
  const getCreditNotes = (tenantId = '') => fetchWithAuth(tenantId ? `/api/credit-notes?tenant_id=${tenantId}` : '/api/credit-notes');
  const createCreditNote = (data) => fetchWithAuth('/api/credit-notes', { method: 'POST', body: JSON.stringify(data) });
  const updateCreditNote = (id, data) => fetchWithAuth(`/api/credit-notes/${id}`, { method: 'PUT', body: JSON.stringify(data) });
  const deleteCreditNote = (id) => fetchWithAuth(`/api/credit-notes/${id}`, { method: 'DELETE' });

  // ── Reports ──
  const getDashboard = () => fetchWithAuth('/api/dashboard');
  const getReportSummary = () => fetchWithAuth('/api/reports/summary');
  const getReportAging = () => fetchWithAuth('/api/reports/aging');

  // ── Settings & Backup ──
  const getSettings = () => fetchWithAuth('/api/settings');
  const setSetting = (key, value) => fetchWithAuth('/api/settings', { method: 'POST', body: JSON.stringify({ key, value: String(value) }) });
  const setDBPath = (payload) => fetchWithAuth('/api/settings/db-path', { method: 'POST', body: JSON.stringify(payload) });
  const testPrinter = () => fetchWithAuth('/api/settings/test-printer', { method: 'POST' });
  const backupExportBlob = () => fetchBlobWithAuth('/api/backup/export');
  const backupRestore = (data) => fetchWithAuth('/api/backup/restore', { method: 'POST', body: JSON.stringify(data) });

  function formatINR(amount) {
    return new Intl.NumberFormat('en-IN', {
      style: 'currency',
      currency: 'INR',
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(Number(amount || 0));
  }

  return {
    fetchWithAuth, getHealth, getInfo,
    authStatus, authVerify, authSetPIN, authDisablePIN, authLogout,
    getProperties, createProperty, updateProperty, deleteProperty,
    getTenants, createTenant, getTenant, updateTenant, deleteTenant, getTenantLedger,
    getBills, createBill, getBill, updateBill, deleteBill, sendBill,
    getBatchPreview, batchCreateBills, getBillPayments, recordPayment, printBill,
    getPayments, updatePayment, deletePayment,
    getExpenses, createExpense, updateExpense, deleteExpense,
    getCreditNotes, createCreditNote, updateCreditNote, deleteCreditNote,
    getDashboard, getReportSummary, getReportAging,
    getSettings, setSetting, testPrinter, backupExportBlob, backupRestore,
    formatINR,
  };
})();
