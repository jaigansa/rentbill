/* RentBill — Collections / Payments Module */

var AppCollections = window.AppCollections = (() => {
  let editingBillId = null;

  function onBillSelect() {
    const sel = document.getElementById('coll-bill-select');
    const opt = sel.options[sel.selectedIndex];
    const extraWrap = document.getElementById('coll-extra-wrap');
    const extraEl = document.getElementById('coll-extra');
    const extraNoteEl = document.getElementById('coll-extra-note');
    const hintEl = document.getElementById('coll-extra-hint');
    if (extraWrap) extraWrap.style.display = 'grid';
    if (extraEl) extraEl.value = '0';
    if (extraNoteEl) extraNoteEl.value = '';
    if (hintEl) hintEl.textContent = '';
    if (opt && opt.dataset.due !== undefined && !document.getElementById('coll-edit-id').value) {
      document.getElementById('coll-amount').value = opt.dataset.due;
    }
  }

  function onExtraChange() {
    if (document.getElementById('coll-edit-id').value) return;
    const sel = document.getElementById('coll-bill-select');
    const opt = sel.options[sel.selectedIndex];
    const due = parseFloat(opt && opt.dataset.due !== undefined ? opt.dataset.due : '0') || 0;
    const extra = Math.max(0, Math.round((parseFloat(document.getElementById('coll-extra')?.value) || 0) * 100) / 100);
    const total = Math.round((due + extra) * 100) / 100;
    document.getElementById('coll-amount').value = total;
    const hintEl = document.getElementById('coll-extra-hint');
    if (hintEl) {
      hintEl.textContent = extra > 0
        ? `Bill due ${API.formatRupees(due)} + Extra ${API.formatRupees(extra)} = Collect ${API.formatRupees(total)}`
        : '';
    }
  }

  async function openEditPayment(paymentId, billId) {
    try {
      const payments = await API.getBillPayments(billId);
      const p = (payments || []).find((x) => x.id === paymentId);
      if (!p) return;
      editingBillId = billId;
      document.getElementById('coll-edit-id').value = paymentId;
      document.getElementById('coll-modal-title').textContent = 'Edit Payment';
      document.getElementById('coll-bill-group').style.display = 'none';
      const extraWrap = document.getElementById('coll-extra-wrap');
      const hintEl = document.getElementById('coll-extra-hint');
      if (extraWrap) extraWrap.style.display = 'none';
      if (hintEl) hintEl.textContent = '';
      document.getElementById('coll-amount').value = API.paiseToRupees(p.amount);
      document.getElementById('coll-method').value = p.payment_method;
      document.getElementById('coll-date').value = (p.payment_date || '').slice(0, 10);
      document.getElementById('coll-ref').value = p.reference_no || '';
      document.getElementById('coll-notes').value = p.notes || '';
      App.openModal('modal-collection');
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  async function savePayment() {
    const editId = document.getElementById('coll-edit-id').value;
    const billId = parseInt(document.getElementById('coll-bill-select').value);
    const amount = API.rupeesToPaise(document.getElementById('coll-amount').value);
    const payment_method = document.getElementById('coll-method').value;
    const payment_date = document.getElementById('coll-date').value;
    const reference_no = document.getElementById('coll-ref').value.trim();
    const notes = document.getElementById('coll-notes').value.trim();

    if (!amount || amount <= 0) {
      App.showToast('Enter a positive payment amount', 'error');
      return;
    }

    try {
      if (editId) {
        await API.updatePayment(editId, { amount, payment_date, payment_method, reference_no, notes });
        App.closeModal('modal-collection');
        App.showToast('Payment updated', 'success');
        if (editingBillId && document.getElementById('modal-bill-detail').classList.contains('open')) {
          await AppBills.viewBill(editingBillId);
        }
      } else {
        if (!billId) {
          App.showToast('Select a bill', 'error');
          return;
        }
        const extra_charge = Math.max(0, API.rupeesToPaise(document.getElementById('coll-extra')?.value));
        const extra_charge_note = (document.getElementById('coll-extra-note')?.value || '').trim();
        await API.recordPayment(billId, {
          amount,
          payment_date,
          payment_method,
          reference_no,
          notes,
          extra_charge,
          extra_charge_note,
        });
        App.closeModal('modal-collection');
        App.showToast('Payment recorded', 'success');
      }
      await AppBills.loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast('Payment failed: ' + err.message, 'error');
    }
  }

  async function deletePayment(paymentId, billId) {
    if (!(await App.confirm('Delete this payment record? Bill balance will be recalculated.', { title: 'Delete Payment', confirmLabel: 'Delete' }))) return;
    try {
      await API.deletePayment(paymentId);
      App.showToast('Payment deleted', 'success');
      await AppBills.viewBill(billId);
      await AppBills.loadBills();
      if (window.AppDashboard) AppDashboard.loadStats();
    } catch (err) {
      App.showToast(err.message, 'error');
    }
  }

  return { onBillSelect, onExtraChange, openEditPayment, savePayment, deletePayment };
})();
