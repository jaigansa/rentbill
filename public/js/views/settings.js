/* RentBill — Settings Module */

var AppSettings = window.AppSettings = (() => {
  let pinEnabled = false;

  async function init() {
    await Promise.all([loadSettings(), loadPINStatus(), loadLANInfo()]);
  }

  async function loadSettings() {
    try {
      const s = (await API.getSettings()) || {};
      document.getElementById('set-landlord-name').value = s.landlord_name || '';
      document.getElementById('set-landlord-phone').value = s.landlord_phone || '';
      document.getElementById('set-landlord-upi').value = s.landlord_upi || '';
      document.getElementById('set-due-day').value = s.due_date_day || '5';
      document.getElementById('set-eb-rate').value = s.default_eb_rate || '0';
      document.getElementById('set-water-mode').value = s.default_water_mode || 'fixed';
      document.getElementById('set-water-fixed').value = s.default_water_fixed || '0';
      document.getElementById('set-water-rate').value = s.default_water_rate || '0';

      document.getElementById('set-printer-enabled').checked = s.printer_enabled === 'true';
      document.getElementById('set-printer-host').value = s.printer_host || '';
      document.getElementById('set-printer-port').value = s.printer_port || '9100';
      document.getElementById('set-printer-width').value = s.printer_paper_width || '58';
    } catch (err) {
      App.showToast('Failed to load settings: ' + err.message, 'error');
    }
  }

  async function loadPINStatus() {
    try {
      const st = await API.authStatus();
      pinEnabled = !!st.pin_enabled;
      const badge = document.getElementById('set-pin-badge');
      badge.textContent = pinEnabled ? 'Enabled' : 'Disabled';
      badge.className = 'status-badge ' + (pinEnabled ? 'status-PAID' : 'status-DRAFT');
      document.getElementById('set-cur-pin-group').style.display = pinEnabled ? 'block' : 'none';
      document.getElementById('btn-disable-pin').style.display = pinEnabled ? 'inline-flex' : 'none';
      document.getElementById('set-cur-pin').value = '';
      document.getElementById('set-new-pin').value = '';
    } catch (_) {}
  }

  function formatBytes(bytes) {
    if (!bytes || bytes <= 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }

  async function loadLANInfo() {
    const el = document.getElementById('set-lan-info');
    try {
      const info = await API.getInfo();
      if (info.is_lan_shared && info.lan_urls && info.lan_urls.length > 0) {
        el.innerHTML = `LAN sharing is <strong>active</strong> on port ${escapeHtml(info.port)}:<br>` +
          info.lan_urls.map((u) => `<code class="selectable">${escapeHtml(u)}</code>`).join('<br>');
      } else {
        el.innerHTML = `Server is bound locally (<code>${escapeHtml(window.location.origin)}</code>). Start with <code>-share</code> for LAN phone access.`;
      }

      const dbInput = document.getElementById('set-db-path');
      const dbSize = document.getElementById('set-db-size');
      const dbNote = document.getElementById('set-db-note');
      const dbCopy = document.getElementById('set-db-copy');
      const btnSave = document.getElementById('btn-db-save');
      const btnReset = document.getElementById('btn-db-reset');

      if (dbInput) dbInput.value = info.db_path || '';
      if (dbSize) dbSize.textContent = formatBytes(info.db_size_bytes || 0);
      if (dbNote) {
        if (info.db_path_locked) {
          dbNote.textContent = 'Locked by -db-path CLI flag or RENTBILL_DB_PATH environment variable.';
        } else if (info.default_db_path) {
          dbNote.innerHTML = `Default path: <code>${escapeHtml(info.default_db_path)}</code>`;
        } else {
          dbNote.textContent = '';
        }
      }
      const locked = !!info.db_path_locked;
      if (dbInput) dbInput.disabled = locked;
      if (dbCopy) dbCopy.disabled = locked;
      if (btnSave) btnSave.disabled = locked;
      if (btnReset) btnReset.disabled = locked;
    } catch (_) {
      el.textContent = '';
    }
  }

  async function saveBilling() {
    const dueDay = parseInt(document.getElementById('set-due-day').value);
    if (!dueDay || dueDay < 1 || dueDay > 31) {
      App.showToast('Due date day must be between 1 and 31', 'error');
      return;
    }
    try {
      await Promise.all([
        API.setSetting('landlord_name', document.getElementById('set-landlord-name').value.trim()),
        API.setSetting('landlord_phone', document.getElementById('set-landlord-phone').value.trim()),
        API.setSetting('landlord_upi', document.getElementById('set-landlord-upi').value.trim()),
        API.setSetting('due_date_day', String(dueDay)),
        API.setSetting('default_eb_rate', String(parseFloat(document.getElementById('set-eb-rate').value) || 0)),
        API.setSetting('default_water_mode', document.getElementById('set-water-mode').value || 'fixed'),
        API.setSetting('default_water_fixed', String(parseFloat(document.getElementById('set-water-fixed').value) || 0)),
        API.setSetting('default_water_rate', String(parseFloat(document.getElementById('set-water-rate').value) || 0)),
      ]);
      App.showToast('Billing settings saved', 'success');
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function savePrinter() {
    const enabled = document.getElementById('set-printer-enabled').checked ? 'true' : 'false';
    const host = document.getElementById('set-printer-host').value.trim();
    const port = document.getElementById('set-printer-port').value.trim() || '9100';
    const width = document.getElementById('set-printer-width').value || '58';

    if (enabled === 'true' && !host) {
      App.showToast('Enter printer IP/host to enable printer', 'error');
      return;
    }

    try {
      await Promise.all([
        API.setSetting('printer_enabled', enabled),
        API.setSetting('printer_host', host),
        API.setSetting('printer_port', port),
        API.setSetting('printer_paper_width', width),
      ]);
      App.showToast('Printer settings saved', 'success');
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function testPrinter() {
    try {
      await savePrinter();
      await API.testPrinter();
      App.showToast('Test receipt sent to printer!', 'success');
    } catch (err) {
      App.showToast('Printer test failed: ' + err.message, 'error');
    }
  }

  async function setPIN() {
    const newPin = document.getElementById('set-new-pin').value.trim();
    const curPin = document.getElementById('set-cur-pin').value.trim();
    if (!/^\d{4}$/.test(newPin)) {
      App.showToast('New PIN must be exactly 4 digits', 'error');
      return;
    }
    try {
      const res = await API.authSetPIN(newPin, curPin);
      if (res.token) {
        localStorage.setItem('rb_session_token', res.token);
      }
      App.showToast('PIN enabled & saved', 'success');
      await loadPINStatus();
      await App.Auth.check();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function disablePIN() {
    const curPin = document.getElementById('set-cur-pin').value.trim();
    if (!confirm('Disable PIN protection?')) return;
    try {
      await API.authDisablePIN(curPin);
      localStorage.removeItem('rb_session_token');
      App.showToast('PIN disabled', 'success');
      await loadPINStatus();
      await App.Auth.check();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function saveDBPath() {
    const path = document.getElementById('set-db-path').value.trim();
    const copyCurrent = document.getElementById('set-db-copy').checked;
    if (!path) {
      App.showToast('Enter a valid database file path', 'error');
      return;
    }
    try {
      const res = await API.setDBPath({ path, copy_current: copyCurrent, reset: false });
      App.showToast(`Database switched to ${res.db_path}`, 'success');
      await init();
      await App.Auth.check();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function resetDBPath() {
    if (!confirm('Switch back to the default RentBill database path?')) return;
    try {
      const res = await API.setDBPath({ reset: true, copy_current: false });
      App.showToast(`Database reset to ${res.db_path}`, 'success');
      await init();
      await App.Auth.check();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  return { init, saveBilling, savePrinter, testPrinter, setPIN, disablePIN, saveDBPath, resetDBPath };
})();
