/* RentBill — Tenant Vacate Settlement Module */

var AppVacate = window.AppVacate = (() => {
  let vacatePreview = null;
  let vacateSubmitting = false;
  let vacateState = {
    hasVacateConflict: false,
    hasMonthlyConflict: false,
    ebInvalid: false,
    waterInvalid: false,
    rentMode: 'prorated',
    editedMaint: false,
    editedWater: false,
  };

  const fromPaise = (p) => API.paiseToRupees(p);
  const toPaise = (r) => API.rupeesToPaise(r);
  const round2 = (v) => Math.round((Number(v) || 0) * 100) / 100;

  async function openModal(tenantId) {
    const today = new Date().toISOString().slice(0, 10);
    vacateState = {
      hasVacateConflict: false,
      hasMonthlyConflict: false,
      ebInvalid: false,
      waterInvalid: false,
      rentMode: 'prorated',
      editedMaint: false,
      editedWater: false,
    };
    document.getElementById('vac-tenant-id').value = tenantId;
    document.getElementById('vac-date').value = today;
    document.getElementById('vac-eb-curr').value = '';
    document.getElementById('vac-water-curr').value = '';
    document.getElementById('vac-extra').value = '0';
    document.getElementById('vac-extra-note').value = '';
    document.getElementById('vac-disc').value = '0';
    document.getElementById('vac-notes').value = '';
    document.getElementById('vac-apply-deposit').checked = true;
    document.getElementById('vac-deactivate').checked = true;
    document.getElementById('vac-eb-curr').classList.remove('is-invalid');
    document.getElementById('vac-water-curr').classList.remove('is-invalid');
    const loaded = await loadPreview(tenantId, today, { preserveInputs: false });
    if (loaded) {
      App.openModal('modal-vacate-tenant');
      setTimeout(() => document.getElementById('vac-eb-curr')?.focus(), 50);
    }
  }

  async function onDateChange() {
    const tid = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const vacDate = document.getElementById('vac-date').value;
    if (!tid || !vacDate) return;
    await loadPreview(tid, vacDate, { preserveInputs: true });
  }

  async function onMonthChange() {
    const tid = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const month = document.getElementById('vac-month').value;
    if (!tid || !month || !vacatePreview) return;
    try {
      const bills = (await API.getBills(month)) || [];
      vacateState.hasVacateConflict = bills.some((b) => b.tenant_id === tid && b.bill_type === 'VACATE');
      vacateState.hasMonthlyConflict = bills.some((b) => b.tenant_id === tid && b.bill_type !== 'VACATE');
      renderWarnings(month);
      syncRentChips();
      syncSubmitState();
    } catch (err) {
      App.showToast('Could not check existing bills for ' + month + ': ' + err.message, 'error');
    }
  }

  function renderWarnings(month) {
    const warnEl = document.getElementById('vac-warning-banner');
    const warnings = [];
    if (vacateState.hasVacateConflict) {
      warnings.push(`A vacate settlement bill already exists for ${month}. Pick another billing month or delete the existing vacate bill first.`);
    }
    if (vacateState.hasMonthlyConflict) {
      warnings.push(`A monthly bill already exists for ${month}. Use "₹0 (Already billed)" for Final Rent if that month's rent is already covered — any unpaid balance is included in Arrears.`);
    }
    if (warnings.length > 0) {
      warnEl.textContent = warnings.join(' ');
      warnEl.style.display = 'block';
    } else {
      warnEl.style.display = 'none';
    }
  }

  async function loadPreview(tenantId, vacDate, { preserveInputs = false } = {}) {
    try {
      const savedEbCurr = preserveInputs ? document.getElementById('vac-eb-curr').value : '';
      const savedWaterCurr = preserveInputs ? document.getElementById('vac-water-curr').value : '';

      vacatePreview = await API.getVacatePreview(tenantId, vacDate);
      const p = vacatePreview;
      vacateState.hasVacateConflict = !!p.has_vacate_bill;
      vacateState.hasMonthlyConflict = !!p.has_monthly_bill;

      document.getElementById('vac-modal-title').textContent = `Vacate Settlement — ${p.tenant_name}`;
      const bannerParts = [
        `<span><strong>${escapeHtml(p.tenant_name)}</strong>${p.property_name ? ` · ${escapeHtml(p.property_name)}` : ''}</span>`,
        p.move_in_date ? `<span>Move-in: <strong>${escapeHtml(String(p.move_in_date).slice(0, 10))}</strong></span>` : '',
        `<span>Monthly Rent: <strong>${API.formatINR(p.full_monthly_rent)}</strong></span>`,
        `<span>Deposit Held: <strong>${API.formatINR(p.security_deposit)}</strong></span>`,
      ].filter(Boolean);
      document.getElementById('vac-tenant-banner').innerHTML = bannerParts.join('');

      document.getElementById('vac-month').value = p.billing_month || vacDate.slice(0, 7);
      renderWarnings(p.billing_month || vacDate.slice(0, 7));

      // Rent & Maintenance: preserve user override when only changing vacate date.
      if (!preserveInputs) {
        vacateState.rentMode = p.has_monthly_bill ? 'zero' : 'prorated';
      }
      if (vacateState.rentMode === 'prorated') {
        document.getElementById('vac-rent').value = fromPaise(p.prorated_rent);
      } else if (vacateState.rentMode === 'full') {
        document.getElementById('vac-rent').value = fromPaise(p.full_monthly_rent);
      } else if (vacateState.rentMode === 'zero') {
        document.getElementById('vac-rent').value = 0;
      }
      document.getElementById('vac-rent-hint').textContent =
        `Pro-rated for ${p.days_stayed}/${p.days_in_month} days: ${API.formatINR(p.prorated_rent)} · Full month: ${API.formatINR(p.full_monthly_rent)}`;
      syncRentChips();

      if (!preserveInputs || !vacateState.editedMaint) {
        document.getElementById('vac-maint').value = p.has_monthly_bill ? 0 : fromPaise(p.maintenance_charge);
      }

      if (!preserveInputs) {
        document.getElementById('vac-eb-prev').value = p.eb_prev_reading || 0;
        document.getElementById('vac-eb-rate').value = fromPaise(p.eb_rate);
        document.getElementById('vac-eb-amount').value = '0';
        const wMode = p.water_mode || 'fixed';
        document.getElementById('vac-water-mode').value = wMode;
        document.getElementById('vac-water-prev').value = p.water_prev_reading || 0;
        document.getElementById('vac-water-rate').value = fromPaise(p.water_rate);
        document.getElementById('vac-water-amount').value = wMode === 'fixed' ? (p.has_monthly_bill ? 0 : fromPaise(p.water_fixed)) : 0;
      } else {
        document.getElementById('vac-eb-curr').value = savedEbCurr;
        document.getElementById('vac-water-curr').value = savedWaterCurr;
        if (!vacateState.editedWater && document.getElementById('vac-water-mode').value === 'fixed') {
          document.getElementById('vac-water-amount').value = p.has_monthly_bill ? 0 : fromPaise(p.water_fixed);
        }
      }

      const arrearsRow = document.getElementById('vac-arrears-row');
      document.getElementById('vac-prev').value = fromPaise(p.previous_balance);
      if (arrearsRow) arrearsRow.style.display = p.previous_balance > 0 ? 'block' : 'none';

      const hasDeposit = (p.security_deposit || 0) > 0;
      document.getElementById('vac-deposit-opt-wrap').style.display = hasDeposit ? 'block' : 'none';
      document.getElementById('vac-no-deposit-note').style.display = hasDeposit ? 'none' : 'block';
      document.getElementById('vac-sum-deposit-row').style.display = hasDeposit ? 'flex' : 'none';
      document.getElementById('vac-sum-dep-adj-row').style.display = hasDeposit ? 'flex' : 'none';

      toggleWaterMode();
      recalcEB();
      recalcSummary();
      return true;
    } catch (err) {
      App.showToast('Failed to load vacate preview: ' + err.message, 'error');
      return false;
    }
  }

  function setRentMode(mode) {
    if (!vacatePreview) return;
    vacateState.rentMode = mode;
    if (mode === 'prorated') {
      document.getElementById('vac-rent').value = fromPaise(vacatePreview.prorated_rent);
    } else if (mode === 'full') {
      document.getElementById('vac-rent').value = fromPaise(vacatePreview.full_monthly_rent);
    } else if (mode === 'zero') {
      document.getElementById('vac-rent').value = 0;
    }
    syncRentChips();
    recalcSummary();
  }

  function onRentInput() {
    if (vacatePreview) {
      const val = toPaise(document.getElementById('vac-rent').value);
      if (val === vacatePreview.prorated_rent) vacateState.rentMode = 'prorated';
      else if (val === vacatePreview.full_monthly_rent) vacateState.rentMode = 'full';
      else if (val === 0) vacateState.rentMode = 'zero';
      else vacateState.rentMode = 'custom';
    }
    syncRentChips();
    recalcSummary();
  }

  function syncRentChips() {
    const mode = vacateState.rentMode;
    const pr = document.getElementById('vac-chip-prorated');
    const fl = document.getElementById('vac-chip-full');
    const zr = document.getElementById('vac-chip-zero');
    if (pr) pr.classList.toggle('active', mode === 'prorated');
    if (fl) fl.classList.toggle('active', mode === 'full');
    if (zr) zr.classList.toggle('active', mode === 'zero');
  }

  function onFieldEdit(field) {
    if (field === 'maint') vacateState.editedMaint = true;
    if (field === 'water_amount') vacateState.editedWater = true;
    recalcSummary();
  }

  function recalcEB() {
    const prev = parseFloat(document.getElementById('vac-eb-prev').value) || 0;
    const currEl = document.getElementById('vac-eb-curr');
    const currRaw = currEl.value;
    const curr = currRaw !== '' ? (parseFloat(currRaw) || 0) : 0;
    const rate = parseFloat(document.getElementById('vac-eb-rate').value) || 0;
    const info = document.getElementById('vac-eb-units-info');
    if (currRaw !== '' && curr > 0 && curr < prev) {
      vacateState.ebInvalid = true;
      currEl.classList.add('is-invalid');
      info.textContent = 'Final < Prev!';
      info.style.color = 'var(--danger)';
      syncSubmitState();
      return;
    }
    vacateState.ebInvalid = false;
    currEl.classList.remove('is-invalid');
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    if (units > 0 && rate > 0) {
      const amt = round2(units * rate);
      document.getElementById('vac-eb-amount').value = amt;
      info.textContent = `${units} u = ${API.formatRupees(amt)}`;
    } else {
      if (currRaw !== '') {
        document.getElementById('vac-eb-amount').value = '0';
      }
      info.textContent = `${units} units`;
    }
    recalcSummary();
  }

  function toggleWaterMode() {
    const mode = document.getElementById('vac-water-mode').value;
    const isUnit = mode === 'unit';
    document.querySelectorAll('.vac-water-unit-col').forEach((el) => {
      el.style.display = isUnit ? 'block' : 'none';
    });
    const amtCol = document.getElementById('vac-water-amt-col');
    if (amtCol) amtCol.classList.toggle('vac-span-2', !isUnit);
    const info = document.getElementById('vac-water-units-info');
    if (isUnit) {
      recalcWater();
    } else {
      vacateState.waterInvalid = false;
      document.getElementById('vac-water-curr').classList.remove('is-invalid');
      info.textContent = 'Fixed monthly water charge';
      info.style.color = 'var(--text-muted)';
      recalcSummary();
    }
  }

  function recalcWater() {
    const prev = parseFloat(document.getElementById('vac-water-prev').value) || 0;
    const currEl = document.getElementById('vac-water-curr');
    const currRaw = currEl.value;
    const curr = currRaw !== '' ? (parseFloat(currRaw) || 0) : 0;
    const rate = parseFloat(document.getElementById('vac-water-rate').value) || 0;
    const info = document.getElementById('vac-water-units-info');
    if (currRaw !== '' && curr > 0 && curr < prev) {
      vacateState.waterInvalid = true;
      currEl.classList.add('is-invalid');
      info.textContent = 'Final reading cannot be less than previous reading';
      info.style.color = 'var(--danger)';
      syncSubmitState();
      return;
    }
    vacateState.waterInvalid = false;
    currEl.classList.remove('is-invalid');
    info.style.color = 'var(--text-muted)';
    const units = curr > prev ? round2(curr - prev) : 0;
    if (units > 0 && rate > 0) {
      const amt = round2(units * rate);
      document.getElementById('vac-water-amount').value = amt;
      info.textContent = `${units} u = ${API.formatRupees(amt)}`;
    } else {
      if (currRaw !== '') {
        document.getElementById('vac-water-amount').value = '0';
      }
      info.textContent = `${units} units`;
    }
    recalcSummary();
  }

  function computeTotals() {
    const rent = parseFloat(document.getElementById('vac-rent').value) || 0;
    const maint = parseFloat(document.getElementById('vac-maint').value) || 0;
    const eb = parseFloat(document.getElementById('vac-eb-amount').value) || 0;
    const water = parseFloat(document.getElementById('vac-water-amount').value) || 0;
    const prev = parseFloat(document.getElementById('vac-prev').value) || 0;
    const extra = parseFloat(document.getElementById('vac-extra').value) || 0;
    const disc = parseFloat(document.getElementById('vac-disc').value) || 0;
    const applyDeposit = document.getElementById('vac-apply-deposit').checked;
    const credit = vacatePreview ? fromPaise(vacatePreview.credit_note_amount) : 0;
    const deposit = vacatePreview ? fromPaise(vacatePreview.security_deposit) : 0;

    const gross = Math.max(0, round2(rent + maint + eb + water + prev + extra - disc));
    const afterCredit = Math.max(0, round2(gross - credit));
    let depositAdjusted = 0;
    let depositRefund = 0;
    if (applyDeposit && deposit > 0) {
      if (deposit >= afterCredit) {
        depositAdjusted = afterCredit;
        depositRefund = round2(deposit - afterCredit);
      } else {
        depositAdjusted = deposit;
        depositRefund = 0;
      }
    }
    const netPayable = Math.max(0, round2(afterCredit - depositAdjusted));
    return { rent, maint, eb, water, prev, extra, disc, applyDeposit, gross, credit, deposit, depositAdjusted, depositRefund, netPayable };
  }

  function syncSubmitState(totals = null) {
    const btn = document.getElementById('btn-submit-vacate');
    if (!btn) return;
    if (vacateSubmitting) {
      btn.disabled = true;
      btn.textContent = 'Generating...';
      return;
    }
    const t = totals || computeTotals();
    btn.disabled = vacateState.hasVacateConflict || vacateState.ebInvalid || vacateState.waterInvalid;
    if (vacateState.hasVacateConflict) {
      btn.textContent = 'Vacate Bill Exists';
    } else if (t.depositRefund > 0) {
      btn.textContent = `Settle & Refund ${API.formatRupees(t.depositRefund)}`;
    } else if (t.netPayable > 0) {
      btn.textContent = `Create Bill · Due ${API.formatRupees(t.netPayable)}`;
    } else {
      btn.textContent = 'Settle Bill (₹0.00)';
    }
  }

  function recalcSummary() {
    const t = computeTotals();

    const parts = [`Rent ${API.formatRupees(t.rent)}`];
    if (t.maint > 0) parts.push(`Maint ${API.formatRupees(t.maint)}`);
    if (t.eb > 0) parts.push(`EB ${API.formatRupees(t.eb)}`);
    if (t.water > 0) parts.push(`Water ${API.formatRupees(t.water)}`);
    if (t.prev > 0) parts.push(`Arrears ${API.formatRupees(t.prev)}`);
    if (t.extra > 0) parts.push(`Deductions ${API.formatRupees(t.extra)}`);
    if (t.disc > 0) parts.push(`− Discount ${API.formatRupees(t.disc)}`);
    document.getElementById('vac-formula-line').textContent = parts.join(' + ').replace(' + − ', ' − ');

    const extraNote = (document.getElementById('vac-extra-note')?.value || '').trim();
    document.getElementById('vac-extra-hint').style.display = (t.extra > 0 && !extraNote) ? 'block' : 'none';

    document.getElementById('vac-sum-gross').textContent = API.formatRupees(t.gross);
    const creditRow = document.getElementById('vac-sum-credit-row');
    if (t.credit > 0) {
      creditRow.style.display = 'flex';
      document.getElementById('vac-sum-credit').textContent = '-' + API.formatRupees(t.credit);
    } else {
      creditRow.style.display = 'none';
    }
    document.getElementById('vac-sum-deposit').textContent = API.formatRupees(t.deposit);
    const depAdjLabel = document.getElementById('vac-sum-dep-adj-label');
    const depAdjVal = document.getElementById('vac-sum-dep-adj');
    if (!t.applyDeposit && t.deposit > 0) {
      depAdjLabel.textContent = 'Deposit Not Adjusted (handle separately)';
      depAdjVal.textContent = API.formatRupees(0);
      depAdjVal.style.color = 'var(--text-muted)';
    } else {
      depAdjLabel.textContent = 'Deposit Adjusted Against Dues';
      depAdjVal.textContent = '-' + API.formatRupees(t.depositAdjusted);
      depAdjVal.style.color = 'var(--success)';
    }

    const lbl = document.getElementById('vac-sum-result-label');
    const val = document.getElementById('vac-sum-result-val');
    const pill = document.getElementById('vac-footer-pill');
    if (t.depositRefund > 0) {
      lbl.textContent = 'Refundable Deposit to Tenant';
      val.textContent = API.formatRupees(t.depositRefund);
      val.style.color = 'var(--success)';
      pill.textContent = `Refund ${API.formatRupees(t.depositRefund)}`;
      pill.className = 'vac-footer-pill is-refund';
    } else if (t.netPayable > 0) {
      lbl.textContent = 'Net Payable by Tenant';
      val.textContent = API.formatRupees(t.netPayable);
      val.style.color = 'var(--danger)';
      pill.textContent = `Net Due ${API.formatRupees(t.netPayable)}`;
      pill.className = 'vac-footer-pill is-due';
    } else {
      lbl.textContent = 'Final Balance (Settled)';
      val.textContent = API.formatRupees(0);
      val.style.color = 'var(--success)';
      pill.textContent = 'Settled · ₹0.00';
      pill.className = 'vac-footer-pill is-settled';
    }

    syncSubmitState(t);
  }

  async function submit() {
    if (vacateSubmitting || vacateState.hasVacateConflict) return;
    const tenantId = parseInt(document.getElementById('vac-tenant-id').value, 10);
    const vacate_date = document.getElementById('vac-date').value;
    const billing_month = document.getElementById('vac-month').value;
    if (!tenantId || !vacate_date || !billing_month) {
      App.showToast('Vacate date and billing month are required', 'error');
      return;
    }

    const ebPrev = parseFloat(document.getElementById('vac-eb-prev').value) || 0;
    const ebCurrRaw = document.getElementById('vac-eb-curr').value;
    const ebCurr = ebCurrRaw !== '' ? (parseFloat(ebCurrRaw) || 0) : 0;
    if (ebCurrRaw !== '' && ebCurr > 0 && ebCurr < ebPrev) {
      App.showToast('Final EB reading cannot be less than previous reading', 'error');
      document.getElementById('vac-eb-curr').focus();
      return;
    }

    const waterMode = document.getElementById('vac-water-mode').value || 'fixed';
    const wPrev = parseFloat(document.getElementById('vac-water-prev').value) || 0;
    const wCurrRaw = document.getElementById('vac-water-curr').value;
    const wCurr = wCurrRaw !== '' ? (parseFloat(wCurrRaw) || 0) : 0;
    if (waterMode === 'unit' && wCurrRaw !== '' && wCurr > 0 && wCurr < wPrev) {
      App.showToast('Final water reading cannot be less than previous reading', 'error');
      document.getElementById('vac-water-curr').focus();
      return;
    }

    const extraPaise = toPaise(document.getElementById('vac-extra').value);
    const rawExtraNote = document.getElementById('vac-extra-note').value.trim();

    const payload = {
      vacate_date,
      billing_month,
      rent: toPaise(document.getElementById('vac-rent').value),
      maintenance_charge: toPaise(document.getElementById('vac-maint').value),
      eb_prev_reading: ebPrev,
      eb_curr_reading: ebCurr,
      eb_rate: toPaise(document.getElementById('vac-eb-rate').value),
      eb_amount: toPaise(document.getElementById('vac-eb-amount').value),
      water_mode: waterMode,
      water_prev_reading: wPrev,
      water_curr_reading: wCurr,
      water_rate: toPaise(document.getElementById('vac-water-rate').value),
      water_amount: toPaise(document.getElementById('vac-water-amount').value),
      extra_charge: extraPaise,
      extra_charge_note: extraPaise > 0 && !rawExtraNote ? 'Move-out deduction' : rawExtraNote,
      discount_amount: toPaise(document.getElementById('vac-disc').value),
      apply_deposit: document.getElementById('vac-apply-deposit').checked,
      deactivate_tenant: document.getElementById('vac-deactivate').checked,
      notes: document.getElementById('vac-notes').value.trim(),
    };

    vacateSubmitting = true;
    syncSubmitState();
    try {
      const res = await API.vacateTenant(tenantId, payload);
      const b = res.bill;
      const msg = b.deposit_refund > 0
        ? `Vacate bill ${b.bill_number} created · Refund ${API.formatINR(b.deposit_refund)}`
        : `Vacate bill ${b.bill_number} created · Net Due ${API.formatINR(b.total_amount)}`;
      App.showToast(msg, 'success');
      App.closeModal('modal-vacate-tenant');
      if (window.AppTenants && AppTenants.loadTenants) await AppTenants.loadTenants();
      if (window.AppBills && AppBills.loadBills) await AppBills.loadBills();
      if (window.AppDashboard && AppDashboard.loadStats) AppDashboard.loadStats();
      if (window.AppBills && AppBills.viewBill && b && b.id) {
        await AppBills.viewBill(b.id);
      }
    } catch (err) {
      App.showToast(err.message, 'error');
    } finally {
      vacateSubmitting = false;
      syncSubmitState();
    }
  }

  return {
    openModal,
    onDateChange,
    onMonthChange,
    setRentMode,
    onRentInput,
    onFieldEdit,
    recalcEB,
    toggleWaterMode,
    recalcWater,
    recalcSummary,
    submit,
  };
})();
