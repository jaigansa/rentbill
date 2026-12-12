export function showToast(message, type = 'info', duration = 3200) {
  if (!message) return;
  let container = document.getElementById('toast-container');
  if (!container) {
    container = document.createElement('div');
    container.id = 'toast-container';
    container.className = 'toast-container';
    container.setAttribute('role', 'status');
    container.setAttribute('aria-live', 'polite');
    container.setAttribute('aria-atomic', 'true');
    document.body.appendChild(container);
  }

  const toastEl = document.createElement('div');
  toastEl.className = `toast-msg toast-${type}`;

  let iconName = 'info';
  if (type === 'success') iconName = 'check-circle-2';
  else if (type === 'warning') iconName = 'alert-triangle';
  else if (type === 'error' || type === 'danger') iconName = 'alert-circle';

  const iconEl = document.createElement('i');
  iconEl.setAttribute('data-lucide', iconName);
  iconEl.setAttribute('aria-hidden', 'true');
  iconEl.style.cssText = 'width:16px; height:16px; flex-shrink:0;';

  const textEl = document.createElement('span');
  textEl.textContent = message;

  toastEl.appendChild(iconEl);
  toastEl.appendChild(textEl);
  container.appendChild(toastEl);
  if (window.lucide && typeof window.lucide.createIcons === 'function') {
    window.lucide.createIcons();
  }

  setTimeout(() => {
    toastEl.classList.add('toast-out');
    setTimeout(() => {
      if (toastEl.parentNode) toastEl.remove();
    }, 220);
  }, duration);
}

export function toast(message, type = 'info') {
  return showToast(message, type);
}

export const Utils = {
  bindVisualViewport() {
    if (window.visualViewport) {
      const updateViewport = () => {
        const vv = window.visualViewport;
        document.documentElement.style.setProperty('--vvh', `${vv.height}px`);
      };
      window.visualViewport.addEventListener('resize', updateViewport);
      window.visualViewport.addEventListener('scroll', updateViewport);
      updateViewport();
    }
  },

  refreshIcons() {
    if (window.lucide && typeof window.lucide.createIcons === 'function') {
      window.lucide.createIcons();
    }
    // Mark decorative icons as hidden from assistive tech when not explicitly labelled.
    document.querySelectorAll('i[data-lucide], svg.lucide').forEach((el) => {
      if (!el.hasAttribute('aria-label') && !el.hasAttribute('aria-labelledby') && el.getAttribute('role') !== 'img') {
        el.setAttribute('aria-hidden', 'true');
        el.setAttribute('focusable', 'false');
      }
    });
  },

  showToast(message, type = 'info', duration = 3000) {
    return showToast(message, type, duration);
  },

  toast(message, type = 'info') {
    return showToast(message, type);
  },

  // Smart currency formatter: cleanly formats large numbers (Crores, Lakhs, Thousands)
  formatMoney(amount, compact = false) {
    const curr = window.APP_CURRENCY || '₹';
    const num = Number(amount) || 0;
    const isNeg = num < 0;
    const abs = Math.abs(num);

    if (compact) {
      // 1 Crore = 10,000,000 (100 Lakhs)
      if (abs >= 10000000) {
        const cr = abs / 10000000;
        const formattedCr = cr >= 100 ? cr.toFixed(1) : cr.toFixed(2);
        return `${isNeg ? '-' : ''}${curr}${parseFloat(formattedCr)} Cr`;
      }
      // 1 Lakh = 100,000
      if (abs >= 100000) {
        const l = abs / 100000;
        const formattedL = l >= 100 ? l.toFixed(1) : l.toFixed(2);
        return `${isNeg ? '-' : ''}${curr}${parseFloat(formattedL)} L`;
      }
    }

    // Standard view with Indian comma grouping
    const hasPaise = (abs % 1) !== 0;
    const formatted = abs.toLocaleString('en-IN', {
      minimumFractionDigits: hasPaise ? 2 : 0,
      maximumFractionDigits: 2
    });
    return `${isNeg ? '-' : ''}${curr}${formatted}`;
  },

  formatFullMoney(amount) {
    const curr = window.APP_CURRENCY || '₹';
    const num = Number(amount) || 0;
    return `${num < 0 ? '-' : ''}${curr}${Math.abs(num).toLocaleString('en-IN', {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2
    })}`;
  },

  formatDate(dateStr, fallback = 'N/A') {
    if (typeof Share !== 'undefined' && typeof Share.formatDate === 'function') {
      return Share.formatDate(dateStr, fallback);
    }
    if (!dateStr) return fallback;
    const monthNames = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    if (dateStr instanceof Date && !isNaN(dateStr.getTime())) {
      const day = String(dateStr.getDate()).padStart(2, '0');
      const month = monthNames[dateStr.getMonth()] || '';
      return `${day} ${month} ${dateStr.getFullYear()}`;
    }
    const str = String(dateStr).trim();
    const match = str.match(/^(\d{4})-(\d{2})-(\d{2})(?:[T\s].*)?$/);
    if (match) {
      const month = monthNames[parseInt(match[2], 10) - 1] || match[2];
      return `${match[3]} ${month} ${match[1]}`;
    }
    return str || fallback;
  },

  getLocalISODate(date = new Date()) {
    const d = date instanceof Date ? date : new Date(date);
    const yyyy = d.getFullYear();
    const mm = String(d.getMonth() + 1).padStart(2, '0');
    const dd = String(d.getDate()).padStart(2, '0');
    return `${yyyy}-${mm}-${dd}`;
  },

  formatMonth(monthStr) {
    if (typeof Share !== 'undefined' && Share.formatMonth) {
      return Share.formatMonth(monthStr);
    }
    if (!monthStr) return '';
    const str = String(monthStr).trim();
    const match = str.match(/^(\d{4})-(\d{2})$/);
    if (match) {
      const year = parseInt(match[1], 10);
      const month = parseInt(match[2], 10) - 1;
      const d = new Date(year, month, 1);
      return d.toLocaleDateString('en-US', { month: 'long', year: 'numeric' });
    }
    return str;
  },

  setupDateBadge() {
    const today = new Date();
    const todayIso = this.getLocalISODate(today);
    const badge = document.getElementById('current-date-badge');
    if (badge) badge.textContent = this.formatDate(todayIso);

    // Billing Month default: previous month (YYYY-MM)
    const prevMonthDate = new Date(today.getFullYear(), today.getMonth() - 1, 1);
    const prevYyyy = prevMonthDate.getFullYear();
    const prevMm = String(prevMonthDate.getMonth() + 1).padStart(2, '0');
    const billMonth = document.getElementById('bill-month');
    if (billMonth) {
      billMonth.value = `${prevYyyy}-${prevMm}`;
      const monthText = document.getElementById('bill-month-text');
      if (monthText) monthText.textContent = this.formatMonth(billMonth.value);
    }

    // Due Date default: 5th day of current month (YYYY-MM-05)
    const currYyyy = today.getFullYear();
    const currMm = String(today.getMonth() + 1).padStart(2, '0');
    const dueDateStr = `${currYyyy}-${currMm}-05`;
    const dueDateInput = document.getElementById('bill-due-date');
    if (dueDateInput) dueDateInput.value = dueDateStr;

    const payDateInput = document.getElementById('pay-date');
    if (payDateInput) payDateInput.value = todayIso;

    const moveInInput = document.getElementById('tenant-move-in');
    if (moveInInput) moveInInput.value = todayIso;
  },

  // Client-side CSV/Excel spreadsheet generator with UTF-8 BOM
  downloadCSV(filename, headers, rows) {
    if (!headers || !headers.length) return;
    const escapeCol = (val) => {
      if (val === null || val === undefined) return '""';
      const str = String(val).replace(/"/g, '""');
      return `"${str}"`;
    };

    const headerLine = headers.map(escapeCol).join(',');
    const dataLines = (rows || []).map(row => row.map(escapeCol).join(','));
    const csvContent = '\uFEFF' + [headerLine, ...dataLines].join('\r\n');

    const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.setAttribute('href', url);
    link.setAttribute('download', filename.endsWith('.csv') ? filename : `${filename}.csv`);
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
  },

  clearFormErrors(form) {
    if (!form) return;
    form.querySelectorAll('.form-error-summary').forEach(el => el.remove());
    form.querySelectorAll('.field-error').forEach(el => el.remove());
    form.querySelectorAll('.is-invalid').forEach(el => {
      el.classList.remove('is-invalid');
      el.removeAttribute('aria-invalid');
      const errId = el.id ? `${el.id}-error` : '';
      if (errId && el.getAttribute('aria-describedby') === errId) {
        el.removeAttribute('aria-describedby');
      }
    });
  },

  validateForm(form, customRules = []) {
    if (!form) return true;
    this.clearFormErrors(form);

    const errors = [];
    const seen = new Set();

    const addError = (field, message) => {
      if (!field || seen.has(field)) return;
      seen.add(field);
      const labelEl = field.id ? form.querySelector(`label[for="${field.id}"]`) : field.closest('.form-group')?.querySelector('label');
      const label = labelEl ? labelEl.textContent.replace(/\s*\*\s*$/, '').trim() : (field.name || 'Field');
      errors.push({ field, label, message });
    };

    const controls = Array.from(form.querySelectorAll('input, select, textarea'));
    for (const field of controls) {
      if (field.disabled || field.type === 'hidden') continue;
      if (field.offsetParent === null) continue;
      if (!field.checkValidity()) {
        let msg = field.validationMessage || 'Please enter a valid value.';
        if (field.validity.valueMissing) msg = 'This field is required.';
        addError(field, msg);
      }
    }

    for (const rule of customRules) {
      if (!rule || !rule.field) continue;
      const msg = typeof rule.check === 'function' ? rule.check() : '';
      if (msg) addError(rule.field, msg);
    }

    if (errors.length === 0) return true;

    const summary = document.createElement('div');
    summary.className = 'form-error-summary';
    summary.setAttribute('role', 'alert');
    summary.setAttribute('tabindex', '-1');

    const title = document.createElement('div');
    title.className = 'form-error-summary-title';
    title.textContent = errors.length === 1 ? 'Please fix 1 issue before submitting:' : `Please fix ${errors.length} issues before submitting:`;
    summary.appendChild(title);

    const list = document.createElement('ul');
    errors.forEach(({ field, label, message }) => {
      field.classList.add('is-invalid');
      field.setAttribute('aria-invalid', 'true');

      const errId = field.id ? `${field.id}-error` : `err-${Math.random().toString(36).slice(2, 8)}`;
      const errEl = document.createElement('p');
      errEl.className = 'field-error';
      errEl.id = errId;
      errEl.textContent = message;

      const group = field.closest('.form-group');
      if (group) {
        group.appendChild(errEl);
      } else {
        field.insertAdjacentElement('afterend', errEl);
      }
      if (!field.hasAttribute('aria-describedby')) {
        field.setAttribute('aria-describedby', errId);
      }

      const clearOnFix = () => {
        if (field.checkValidity()) {
          field.classList.remove('is-invalid');
          field.removeAttribute('aria-invalid');
          errEl.remove();
        }
      };
      field.addEventListener('input', clearOnFix, { once: false });
      field.addEventListener('change', clearOnFix, { once: false });

      const li = document.createElement('li');
      const link = document.createElement('a');
      link.href = field.id ? `#${field.id}` : '#';
      link.textContent = `${label}: ${message}`;
      link.addEventListener('click', (ev) => {
        ev.preventDefault();
        field.focus();
      });
      li.appendChild(link);
      list.appendChild(li);
    });

    summary.appendChild(list);
    form.prepend(summary);
    summary.focus();
    return false;
  }
};
