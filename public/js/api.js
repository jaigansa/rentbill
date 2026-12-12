// REST API Client for RentBill with Session Authentication
// Robust request pipeline: auth headers, timeout, retry with backoff,
// offline detection + request queue, in-flight dedup, and 401 auto-lock.
const API = {
  RETRY_MAX: 2,
  RETRY_BASE_MS: 400,
  TIMEOUT_MS: 15000,
  OFFLINE_KEY: 'rb_offline_queue',
  inFlight: new Map(),

  // Persisted queue of failed mutations to retry when back online
  getOfflineQueue() {
    try {
      return JSON.parse(localStorage.getItem(this.OFFLINE_KEY) || '[]');
    } catch {
      return [];
    }
  },
  setOfflineQueue(queue) {
    try {
      localStorage.setItem(this.OFFLINE_KEY, JSON.stringify(queue));
    } catch {}
  },

  async flushOfflineQueue() {
    const queue = this.getOfflineQueue();
    if (!queue.length || !navigator.onLine) return;
    const remaining = [];
    for (const item of queue) {
      try {
        await this.fetchWithAuth(item.url, item.options);
      } catch (err) {
        remaining.push(item);
      }
    }
    this.setOfflineQueue(remaining);
  },

  isMutation(options = {}) {
    const m = (options.method || 'GET').toUpperCase();
    return m !== 'GET' && m !== 'HEAD';
  },

  // Centralized request wrapper with Bearer token header, credentials,
  // timeout, retry with exponential backoff, offline queueing, and 401 auto-lock.
  async fetchWithAuth(url, options = {}) {
    options = options || {};
    options.headers = options.headers || {};

    const token = localStorage.getItem('rentbill_session_token');
    if (token) {
      if (options.headers instanceof Headers) {
        if (!options.headers.has('Authorization')) options.headers.set('Authorization', `Bearer ${token}`);
      } else {
        if (!options.headers['Authorization']) options.headers['Authorization'] = `Bearer ${token}`;
      }
    }
    const appToken = sessionStorage.getItem('rb_app_token');
    if (appToken) {
      if (options.headers instanceof Headers) {
        if (!options.headers.has('X-RentBill-Token')) options.headers.set('X-RentBill-Token', appToken);
      } else {
        if (!options.headers['X-RentBill-Token']) options.headers['X-RentBill-Token'] = appToken;
      }
    }
    if (!options.credentials) {
      options.credentials = 'same-origin';
    }

    const key = `${(options.method || 'GET')}:${url}`;
    if (this.inFlight.has(key)) {
      return this.inFlight.get(key);
    }

    const controller = new AbortController();
    const timeoutId = setTimeout(() => controller.abort(), this.TIMEOUT_MS);
    options.signal = controller.signal;

    const attempt = async (tryNum) => {
      let res;
      try {
        res = await fetch(url, options);
      } catch (err) {
        clearTimeout(timeoutId);
        if (err.name === 'AbortError') {
          const e = new Error('Request timed out');
          e.code = 'TIMEOUT';
          throw e;
        }
        if (!navigator.onLine && this.isMutation(options)) {
          const queue = this.getOfflineQueue();
          queue.push({ url, options: { method: options.method, headers: options.headers, body: options.body }, ts: Date.now() });
          this.setOfflineQueue(queue);
          const e = new Error('You are offline. This change is queued and will sync when you reconnect.');
          e.code = 'OFFLINE';
          throw e;
        }
        if (tryNum < this.RETRY_MAX) {
          await new Promise((r) => setTimeout(r, this.RETRY_BASE_MS * Math.pow(2, tryNum)));
          return attempt(tryNum + 1);
        }
        const e = new Error('Network error: unable to reach RentBill server');
        e.code = 'NETWORK';
        throw e;
      }
      clearTimeout(timeoutId);

      if (res.status === 401 && !url.includes('/api/auth/status') && !url.includes('/api/auth/verify')) {
        localStorage.removeItem('rentbill_session_token');
        sessionStorage.removeItem('rb_unlocked');
        if (window.App && typeof window.App.lockApp === 'function') {
          window.App.isPINEnabled = true;
          window.App.lockApp();
        }
      }

      if ((res.status >= 500 || res.status === 429) && tryNum < this.RETRY_MAX) {
        await new Promise((r) => setTimeout(r, this.RETRY_BASE_MS * Math.pow(2, tryNum)));
        return attempt(tryNum + 1);
      }

      return res;
    };

    const promise = attempt(0);
    this.inFlight.set(key, promise);
    promise.finally(() => this.inFlight.delete(key));
    return promise;
  },

  async getNetworkInfo() {
    const res = await this.fetchWithAuth('/api/network/info');
    if (!res.ok) throw new Error('Failed to load network info');
    return res.json();
  },

  async getDashboard(month = '') {
    const url = month ? `/api/dashboard?month=${encodeURIComponent(month)}` : '/api/dashboard';
    const res = await this.fetchWithAuth(url);
    if (!res.ok) throw new Error('Failed to load dashboard data');
    return res.json();
  },

  // Properties
  async getProperties() {
    const res = await this.fetchWithAuth('/api/properties');
    if (!res.ok) throw new Error('Failed to load properties');
    return res.json();
  },

  async getProperty(id) {
    const res = await this.fetchWithAuth(`/api/properties/${id}`);
    if (!res.ok) throw new Error('Failed to load property');
    return res.json();
  },

  async createProperty(data) {
    const res = await this.fetchWithAuth('/api/properties', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json();
  },

  async updateProperty(id, data) {
    const res = await this.fetchWithAuth(`/api/properties/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json();
  },

  async deleteProperty(id) {
    const res = await this.fetchWithAuth(`/api/properties/${id}`, { method: 'DELETE' });
    if (!res.ok) {
      const err = await res.json().catch(() => ({}));
      throw new Error(err.error || 'Failed to delete property');
    }
    return res.json();
  },

  // Tenants
  async getTenants() {
    const res = await this.fetchWithAuth('/api/tenants');
    if (!res.ok) throw new Error('Failed to load tenants');
    return res.json();
  },

  async getTenant(id) {
    const res = await this.fetchWithAuth(`/api/tenants/${id}`);
    if (!res.ok) throw new Error('Failed to load tenant');
    return res.json();
  },

  async createTenant(data) {
    const res = await this.fetchWithAuth('/api/tenants', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json();
  },

  async updateTenant(id, data) {
    const res = await this.fetchWithAuth(`/api/tenants/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json();
  },

  async getTenantLastBill(tenantId) {
    const res = await this.fetchWithAuth(`/api/tenants/${tenantId}/last-bill`);
    if (!res.ok) return { curr_electricity_meter: 0, curr_water_meter: 0 };
    return res.json();
  },

  async getTenantLedger(tenantId) {
    const res = await this.fetchWithAuth(`/api/tenants/${tenantId}/ledger`);
    if (!res.ok) throw new Error('Failed to load tenant passbook ledger');
    return res.json();
  },

  async deleteTenant(id) {
    const res = await this.fetchWithAuth(`/api/tenants/${id}`, { method: 'DELETE' });
    if (!res.ok) {
      const err = await res.json().catch(() => ({}));
      throw new Error(err.error || 'Failed to delete tenant');
    }
    return res.json();
  },

  // Bills
  async getBills(tenantId = null) {
    const url = tenantId ? `/api/bills?tenant_id=${tenantId}` : '/api/bills';
    const res = await this.fetchWithAuth(url);
    if (!res.ok) throw new Error('Failed to load bills');
    return res.json();
  },

  async getBill(id) {
    const res = await this.fetchWithAuth(`/api/bills/${id}`);
    if (!res.ok) throw new Error('Failed to load bill');
    return res.json();
  },

  async createBill(data) {
    const res = await this.fetchWithAuth('/api/bills', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to create bill' }));
      throw new Error(err.error || 'Failed to create bill');
    }
    return res.json();
  },

  async getBatchBillPreview(billingMonth) {
    const res = await this.fetchWithAuth(`/api/bills/batch/preview?month=${encodeURIComponent(billingMonth)}`);
    if (!res.ok) return [];
    return res.json();
  },

  async batchCreateBills(billingMonth, dueDate, entries = []) {
    const res = await this.fetchWithAuth('/api/bills/batch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ billing_month: billingMonth, due_date: dueDate, entries })
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to batch generate bills' }));
      throw new Error(err.error || 'Failed to batch generate bills');
    }
    return res.json();
  },

  async updateBill(id, data) {
    const res = await this.fetchWithAuth(`/api/bills/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to update bill' }));
      throw new Error(err.error || 'Failed to update bill');
    }
    return res.json();
  },

  async deleteBill(id) {
    const res = await this.fetchWithAuth(`/api/bills/${id}`, { method: 'DELETE' });
    if (!res.ok) {
      const err = await res.json().catch(() => ({}));
      throw new Error(err.error || 'Failed to delete bill');
    }
    return res.json();
  },

  // Payments
  async getPayments() {
    const res = await this.fetchWithAuth('/api/payments');
    if (!res.ok) return [];
    return res.json();
  },

  async getPayment(id) {
    const res = await this.fetchWithAuth(`/api/payments/${id}`);
    if (!res.ok) throw new Error('Payment record not found');
    return res.json();
  },

  async recordPayment(data) {
    const res = await this.fetchWithAuth('/api/payments', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to save payment' }));
      throw new Error(err.error || 'Failed to save payment');
    }
    return res.json();
  },

  async updatePayment(id, data) {
    const res = await this.fetchWithAuth(`/api/payments/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to update payment' }));
      throw new Error(err.error || 'Failed to update payment');
    }
    return res.json();
  },

  async deletePayment(id) {
    const res = await this.fetchWithAuth(`/api/payments/${id}`, { method: 'DELETE' });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to delete payment' }));
      throw new Error(err.error || 'Failed to delete payment');
    }
    return res.json();
  },

  // Settings
  async getSettings() {
    const res = await this.fetchWithAuth('/api/settings');
    if (!res.ok) return { currency_symbol: '₹' };
    return res.json();
  },

  // Expenses (Per-Property)
  async getPropertyExpenses(propertyId) {
    const res = await this.fetchWithAuth(`/api/properties/${propertyId}/expenses`);
    if (!res.ok) throw new Error('Failed to load property expenses');
    return res.json();
  },

  async getExpenses() {
    const res = await this.fetchWithAuth('/api/expenses');
    if (!res.ok) return [];
    return res.json();
  },

  async createExpense(data) {
    const res = await this.fetchWithAuth('/api/expenses', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to create expense' }));
      throw new Error(err.error || 'Failed to create expense');
    }
    return res.json();
  },

  async updateExpense(id, data) {
    const res = await this.fetchWithAuth(`/api/expenses/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to update expense' }));
      throw new Error(err.error || 'Failed to update expense');
    }
    return res.json();
  },

  async deleteExpense(id) {
    const res = await this.fetchWithAuth(`/api/expenses/${id}`, { method: 'DELETE' });
    if (!res.ok) throw new Error('Failed to delete expense');
    return res.json();
  },

  // Backup & Restore
  async restoreBackup(backupData) {
    const res = await this.fetchWithAuth('/api/backup/restore', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(backupData)
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Restore failed' }));
      throw new Error(err.error || 'Restore failed');
    }
  },

  // 4-Digit Security PIN & Session Auth
  async getAuthStatus() {
    const res = await this.fetchWithAuth('/api/auth/status');
    if (!res.ok) return { pin_enabled: false, authenticated: false };
    return res.json();
  },

  async verifyPIN(pin) {
    const res = await this.fetchWithAuth('/api/auth/verify', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin: pin })
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Incorrect PIN' }));
      throw new Error(err.error || 'Incorrect PIN');
    }
    const data = await res.json();
    if (data.token) {
      localStorage.setItem('rentbill_session_token', data.token);
    }
    sessionStorage.setItem('rb_unlocked', 'true');
    return data;
  },

  async setPIN(newPin, currentPin = '') {
    const res = await this.fetchWithAuth('/api/auth/set-pin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ new_pin: newPin, current_pin: currentPin })
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to configure PIN' }));
      throw new Error(err.error || 'Failed to configure PIN');
    }
    const data = await res.json();
    if (data.token) {
      localStorage.setItem('rentbill_session_token', data.token);
    }
    sessionStorage.setItem('rb_unlocked', 'true');
    return data;
  },

  async disablePIN(currentPin = '') {
    const res = await this.fetchWithAuth('/api/auth/disable-pin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ current_pin: currentPin })
    });
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: 'Failed to disable PIN' }));
      throw new Error(err.error || 'Failed to disable PIN');
    }
    localStorage.removeItem('rentbill_session_token');
    sessionStorage.removeItem('rb_unlocked');
    return res.json();
  },

  async logout() {
    try {
      await this.fetchWithAuth('/api/auth/logout', { method: 'POST' });
    } catch (e) {
      console.warn('Logout request failed:', e);
    } finally {
      localStorage.removeItem('rentbill_session_token');
      sessionStorage.removeItem('rb_unlocked');
    }
  },

  getOfflineCount() {
    return this.getOfflineQueue().length;
  },

  // Wire up online/offline listeners to retry queued mutations on reconnect.
  initOfflineSync() {
    if (typeof window === 'undefined') return;
    const onOnline = () => this.flushOfflineQueue();
    window.addEventListener('online', onOnline, { passive: true });
    window.addEventListener('offline', () => {
      // Surface offline state so callers can show a banner
      if (window.App && typeof window.App.setOffline === 'function') {
        window.App.setOffline(true);
      }
    }, { passive: true });
    // Attempt a flush immediately in case we load already-online with stale queue
    this.flushOfflineQueue();
  }
};

API.initOfflineSync();
