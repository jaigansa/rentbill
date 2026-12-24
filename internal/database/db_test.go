package database_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rentbill/internal/database"
	"rentbill/internal/database/queries"
)

func setupTestDB(t *testing.T) *database.DB {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init test DB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func futureDate(days int) string {
	return time.Now().AddDate(0, 0, days).Format("2006-01-02")
}

func currentMonth() string {
	return time.Now().Format("2006-01")
}

func TestCreatePropertyAndTenant(t *testing.T) {
	db := setupTestDB(t)

	prop, err := queries.CreateProperty(db, "Green Apartments", "Flat 3B, MG Road", 800000)
	if err != nil {
		t.Fatalf("create property: %v", err)
	}
	if prop.ID == 0 {
		t.Fatal("expected property ID")
	}
	if prop.Name != "Green Apartments" {
		t.Errorf("expected name 'Green Apartments', got %s", prop.Name)
	}

	tenant, err := queries.CreateTenant(db, "Ramesh Kumar", "9876543210", "ramesh@example.com", prop.ID, 800000, "2026-01-01", 1000000, 0, true)
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if tenant.ID == 0 {
		t.Fatal("expected tenant ID")
	}
	if tenant.PropertyID != prop.ID {
		t.Errorf("expected property_id %d, got %d", prop.ID, tenant.PropertyID)
	}
}

func TestCreateBillAndPayment(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Test Property", "Addr", 500000)
	tenant, _ := queries.CreateTenant(db, "Test Tenant", "1234567890", "t@example.com", prop.ID, 500000, "2026-01-01", 0, 0, true)

	bill, err := queries.CreateBill(db, tenant.ID, prop.ID, currentMonth(), futureDate(0), futureDate(10), 500000, 0, 0, "")
	if err != nil {
		t.Fatalf("create bill: %v", err)
	}
	if bill.TotalAmount != 500000 {
		t.Errorf("expected total 500000, got %d", bill.TotalAmount)
	}
	if bill.Status != "DRAFT" {
		t.Errorf("expected status DRAFT, got %s", bill.Status)
	}

	// Mark SENT and verify preserved before due date.
	sentBill, err := queries.MarkBillSent(db, bill.ID)
	if err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	if sentBill.Status != "SENT" {
		t.Errorf("expected status SENT, got %s", sentBill.Status)
	}

	// Record payment.
	payment, err := queries.RecordPayment(db, bill.ID, 500000, futureDate(0), "UPI", "upi123", "")
	if err != nil {
		t.Fatalf("record payment: %v", err)
	}
	if payment.Amount != 500000 {
		t.Errorf("expected payment 500000, got %d", payment.Amount)
	}

	updatedBill, err := queries.GetBillByID(db, bill.ID)
	if err != nil {
		t.Fatalf("get bill: %v", err)
	}
	if updatedBill.Status != "PAID" {
		t.Errorf("expected status PAID, got %s", updatedBill.Status)
	}
	if updatedBill.PaidAmount != 500000 {
		t.Errorf("expected paid_amount 500000, got %d", updatedBill.PaidAmount)
	}
}

func TestBatchCreateIdempotentAndBillNumbering(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Prop", "Addr", 600000)
	var entries []database.BatchBillEntry
	for i := 1; i <= 5; i++ {
		ten, err := queries.CreateTenant(db, fmt.Sprintf("Tenant %d", i), "111", "", prop.ID, 600000, "2026-01-01", 0, 0, true)
		if err != nil {
			t.Fatalf("create tenant %d: %v", i, err)
		}
		entries = append(entries, database.BatchBillEntry{TenantID: ten.ID, Rent: 600000})
	}

	created, skipped, err := queries.BatchCreateMonthlyBills(db, "2026-12", entries)
	if err != nil {
		t.Fatalf("batch create: %v", err)
	}
	if len(created) != 5 {
		t.Fatalf("expected 5 created bills, got %d", len(created))
	}
	if len(skipped) != 0 {
		t.Fatalf("expected 0 skipped, got %d", len(skipped))
	}
	if created[4].BillNumber != "RB-202612-0005" {
		t.Errorf("expected 5th bill number RB-202612-0005, got %s", created[4].BillNumber)
	}

	// Second run must skip all 5.
	created2, skipped2, err := queries.BatchCreateMonthlyBills(db, "2026-12", entries)
	if err != nil {
		t.Fatalf("batch create again: %v", err)
	}
	if len(created2) != 0 || len(skipped2) != 5 {
		t.Errorf("expected 0 created and 5 skipped, got %d and %d", len(created2), len(skipped2))
	}
}

func TestArrearsCarryForwardNoDoubleCounting(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Prop", "Addr", 500000)
	// Tenant with rent=0 inherits property.default_rent=500000, opening_arrear=100000.
	tenant, _ := queries.CreateTenant(db, "Tenant", "111", "t@example.com", prop.ID, 0, "2026-01-01", 200000, 100000, true)

	// Month 1 (Oct): 500000 rent + 100000 opening_arrear = 600000. Pay 300000 -> unpaid 300000.
	created1, _, err := queries.BatchCreateMonthlyBills(db, "2026-10", []database.BatchBillEntry{{TenantID: tenant.ID}})
	if err != nil {
		t.Fatalf("batch Oct: %v", err)
	}
	octBill := created1[0]
	if octBill.Rent != 500000 || octBill.PreviousBalance != 100000 || octBill.TotalAmount != 600000 {
		t.Fatalf("unexpected Oct bill: %+v", octBill)
	}
	if _, err := queries.RecordPayment(db, octBill.ID, 300000, "2026-10-10", "UPI", "u1", ""); err != nil {
		t.Fatalf("pay Oct: %v", err)
	}

	// Month 2 (Nov): carries 300000 -> total 800000. Pay 0.
	created2, _, err := queries.BatchCreateMonthlyBills(db, "2026-11", []database.BatchBillEntry{{TenantID: tenant.ID}})
	if err != nil {
		t.Fatalf("batch Nov: %v", err)
	}
	novBill := created2[0]
	if novBill.PreviousBalance != 300000 || novBill.TotalAmount != 800000 {
		t.Fatalf("expected Nov prev=300000 total=800000, got prev=%d total=%d", novBill.PreviousBalance, novBill.TotalAmount)
	}

	// Check no double counting across arrears, dashboard, aging, ledger!
	arrears, err := queries.GetUnpaidArrearsByTenant(db, tenant.ID)
	if err != nil {
		t.Fatalf("get arrears: %v", err)
	}
	if arrears != 800000 {
		t.Errorf("expected arrears 800000 (not 1100000), got %d", arrears)
	}

	dash, _ := queries.GetDashboardSummary(db)
	if dash.TotalOutstanding != 800000 {
		t.Errorf("expected dashboard outstanding 800000, got %d", dash.TotalOutstanding)
	}
	if dash.OverdueBillsCount != 1 {
		t.Errorf("expected 1 active overdue bill (Nov), got %d", dash.OverdueBillsCount)
	}

	ledger, err := queries.GetTenantLedger(db, tenant.ID)
	if err != nil {
		t.Fatalf("get ledger: %v", err)
	}
	if ledger.Outstanding != 800000 {
		t.Errorf("expected ledger outstanding 800000, got %d", ledger.Outstanding)
	}

	// Month 3 (Dec): carries 800000 -> total 1300000. Pay full 1300000!
	created3, _, err := queries.BatchCreateMonthlyBills(db, "2026-12", []database.BatchBillEntry{{TenantID: tenant.ID}})
	if err != nil {
		t.Fatalf("batch Dec: %v", err)
	}
	decBill := created3[0]
	if decBill.PreviousBalance != 800000 || decBill.TotalAmount != 1300000 {
		t.Fatalf("expected Dec prev=800000 total=1300000, got prev=%d total=%d", decBill.PreviousBalance, decBill.TotalAmount)
	}
	if _, err := queries.RecordPayment(db, decBill.ID, 1300000, "2026-12-05", "Bank", "b1", ""); err != nil {
		t.Fatalf("pay Dec: %v", err)
	}

	dashAfter, _ := queries.GetDashboardSummary(db)
	if dashAfter.TotalOutstanding != 0 || dashAfter.OverdueBillsCount != 0 {
		t.Errorf("expected 0 outstanding and 0 overdue after full payment, got outstanding=%d overdue=%d",
			dashAfter.TotalOutstanding, dashAfter.OverdueBillsCount)
	}
}

func TestPaymentUpdateFloatAndCarryPropagation(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Prop", "Addr", 500000)
	tenant, _ := queries.CreateTenant(db, "Tenant", "111", "", prop.ID, 500000, "2026-01-01", 0, 0, true)

	b1List, _, _ := queries.BatchCreateMonthlyBills(db, "2026-10", []database.BatchBillEntry{{TenantID: tenant.ID}})
	p, err := queries.RecordPayment(db, b1List[0].ID, 123456, "2026-10-05", "UPI", "ref1", "")
	if err != nil {
		t.Fatalf("record payment: %v", err)
	}

	b2List, _, _ := queries.BatchCreateMonthlyBills(db, "2026-11", []database.BatchBillEntry{{TenantID: tenant.ID}})
	if b2List[0].PreviousBalance != 376544 {
		t.Fatalf("expected carried 376544, got %d", b2List[0].PreviousBalance)
	}

	// Update earlier payment to 200056 -> should propagate to b2!
	updatedP, err := queries.UpdatePayment(db, p.ID, 200056, "2026-10-05", "UPI", "ref1", "edited")
	if err != nil {
		t.Fatalf("update payment: %v", err)
	}
	if updatedP.Amount != 200056 {
		t.Errorf("expected updated amount 200056, got %d", updatedP.Amount)
	}
	b2Refreshed, _ := queries.GetBillByID(db, b2List[0].ID)
	if b2Refreshed.PreviousBalance != 299944 {
		t.Errorf("expected propagated prev balance 299944, got %d", b2Refreshed.PreviousBalance)
	}

	// Delete payment -> should propagate back to 500000!
	if err := queries.DeletePayment(db, p.ID); err != nil {
		t.Fatalf("delete payment: %v", err)
	}
	b2AfterDel, _ := queries.GetBillByID(db, b2List[0].ID)
	if b2AfterDel.PreviousBalance != 500000 {
		t.Errorf("expected propagated prev balance 500000 after delete, got %d", b2AfterDel.PreviousBalance)
	}
}

func TestSoftDeleteRestoresCarriedPriorBill(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Prop", "Addr", 500000)
	tenant, _ := queries.CreateTenant(db, "Tenant", "111", "t@example.com", prop.ID, 500000, "2026-01-01", 0, 0, true)

	b1List, _, _ := queries.BatchCreateMonthlyBills(db, "2026-11", []database.BatchBillEntry{{TenantID: tenant.ID}})
	b2List, _, _ := queries.BatchCreateMonthlyBills(db, "2026-12", []database.BatchBillEntry{{TenantID: tenant.ID}})

	// Soft-delete b2 -> b1 should be unlinked and become active outstanding again.
	if err := queries.DeleteBill(db, b2List[0].ID); err != nil {
		t.Fatalf("delete bill: %v", err)
	}
	arrears, _ := queries.GetUnpaidArrearsByTenant(db, tenant.ID)
	if arrears != 500000 {
		t.Errorf("expected arrears restored to 500000 after deleting b2, got %d", arrears)
	}
	b1Reloaded, _ := queries.GetBillByID(db, b1List[0].ID)
	if b1Reloaded.CarriedToBillID != nil {
		t.Errorf("expected b1 CarriedToBillID to be nil after deleting b2")
	}
}

func TestManualBillCarryForwardAndSettledStatus(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Prop", "Addr", 500000)
	tenant, _ := queries.CreateTenant(db, "Tenant", "111", "", prop.ID, 500000, "", 0, 0, true)

	// Nov bill: 500000, partial payment 300000 -> status PARTIAL.
	novBill, err := queries.CreateBill(db, tenant.ID, prop.ID, "2026-11", futureDate(0), futureDate(5), 500000, 0, 0, "")
	if err != nil {
		t.Fatalf("create nov: %v", err)
	}
	if _, err := queries.RecordPayment(db, novBill.ID, 300000, futureDate(0), "UPI", "u1", ""); err != nil {
		t.Fatalf("pay nov: %v", err)
	}

	// Dec bill created manually (+ New Bill) carrying 200000 arrear.
	decBill, err := queries.CreateBill(db, tenant.ID, prop.ID, "2026-12", futureDate(0), futureDate(10), 500000, 200000, 0, "")
	if err != nil {
		t.Fatalf("create dec: %v", err)
	}

	// While Dec bill is unpaid, Nov bill must show CARRIED (not PARTIAL) and link to Dec bill.
	novCarried, _ := queries.GetBillByID(db, novBill.ID)
	if novCarried.Status != "CARRIED" || novCarried.CarriedToBillID == nil || *novCarried.CarriedToBillID != decBill.ID {
		t.Fatalf("expected nov bill CARRIED to %d, got status=%s carried=%v", decBill.ID, novCarried.Status, novCarried.CarriedToBillID)
	}

	// Pay Dec bill in full (700000) -> BOTH Dec and Nov bills must report PAID!
	if _, err := queries.RecordPayment(db, decBill.ID, 700000, futureDate(0), "UPI", "u2", ""); err != nil {
		t.Fatalf("pay dec: %v", err)
	}
	novSettled, _ := queries.GetBillByID(db, novBill.ID)
	if novSettled.Status != "PAID" {
		t.Fatalf("expected nov bill status PAID after dec settled, got %s", novSettled.Status)
	}
}

func TestSettingsPersistAcrossRestartAndDueDate(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "persist.db")

	db1, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("init 1: %v", err)
	}
	if err := queries.SetSetting(db1, "due_date_day", "15"); err != nil {
		t.Fatalf("set due_date_day: %v", err)
	}
	_ = db1.Close()

	// Re-open DB (simulates server restart).
	db2, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("init 2: %v", err)
	}
	defer db2.Close()

	val, _ := queries.GetSetting(db2, "due_date_day")
	if val != "15" {
		t.Fatalf("expected persisted due_date_day '15', got %q", val)
	}

	prop, _ := queries.CreateProperty(db2, "Prop", "Addr", 400000)
	ten, _ := queries.CreateTenant(db2, "Ten", "111", "", prop.ID, 400000, "", 0, 0, true)
	created, _, err := queries.BatchCreateMonthlyBills(db2, "2026-11", []database.BatchBillEntry{{TenantID: ten.ID}})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	now := time.Now()
	expectedDue := time.Date(now.Year(), now.Month(), 15, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	if created[0].DueDate != expectedDue {
		t.Errorf("expected current-month due date %s, got %s", expectedDue, created[0].DueDate)
	}

	// Verify day clamping (e.g., day 31 in February) when issue_date falls in Feb
	if err := queries.SetSetting(db2, "due_date_day", "31"); err != nil {
		t.Fatalf("set due_date_day=31: %v", err)
	}
	febBill, err := queries.CreateBill(db2, ten.ID, prop.ID, "2027-01", "2027-02-01", "", 400000, 0, 0, "")
	if err != nil {
		t.Fatalf("create feb bill: %v", err)
	}
	if febBill.DueDate != "2027-02-28" {
		t.Errorf("expected clamped feb due date 2027-02-28, got %s", febBill.DueDate)
	}
}

func TestAgingBucketsAndBackupRoundTrip(t *testing.T) {
	db := setupTestDB(t)

	p1, _ := queries.CreateProperty(db, "P1", "A1", 100000)
	t1, _ := queries.CreateTenant(db, "T1", "111", "", p1.ID, 100000, "", 0, 0, true)
	t2, _ := queries.CreateTenant(db, "T2", "222", "", p1.ID, 200000, "", 0, 0, true)
	t3, _ := queries.CreateTenant(db, "T3", "333", "", p1.ID, 300000, "", 0, 0, true)
	t4, _ := queries.CreateTenant(db, "T4", "444", "", p1.ID, 400000, "", 0, 0, true)

	_, _ = queries.CreateBill(db, t1.ID, p1.ID, "2026-12", futureDate(0), futureDate(5), 100000, 0, 0, "")
	_, _ = queries.CreateBill(db, t2.ID, p1.ID, "2026-11", futureDate(-20), futureDate(-10), 200000, 0, 0, "")
	_, _ = queries.CreateBill(db, t3.ID, p1.ID, "2026-10", futureDate(-50), futureDate(-40), 300000, 0, 0, "")
	_, _ = queries.CreateBill(db, t4.ID, p1.ID, "2026-09", futureDate(-80), futureDate(-70), 400000, 0, 0, "")

	aging, err := queries.GetReportAging(db, 0, 0)
	if err != nil {
		t.Fatalf("aging: %v", err)
	}
	if len(aging) != 4 {
		t.Fatalf("expected 4 aging rows, got %d", len(aging))
	}
	if aging[0].Current != 100000 || aging[1].Overdue30 != 200000 || aging[2].Overdue60 != 300000 || aging[3].Overdue90 != 400000 {
		t.Errorf("unexpected aging buckets: %+v %+v %+v %+v", aging[0], aging[1], aging[2], aging[3])
	}

	// Add property expense & credit note, then test backup/restore.
	_, err = queries.CreateExpense(db, &p1.ID, "Plumber", "Maintenance", 50000, futureDate(0), "Raju", "Cash", "")
	if err != nil {
		t.Fatalf("create expense: %v", err)
	}
	_, err = queries.CreateCreditNote(db, t1.ID, p1.ID, nil, 25000, "Goodwill", futureDate(0))
	if err != nil {
		t.Fatalf("create credit note: %v", err)
	}

	data, err := queries.ExportBackup(db)
	if err != nil {
		t.Fatalf("export backup: %v", err)
	}

	dbRestored := setupTestDB(t)
	if err := queries.RestoreBackup(dbRestored, data); err != nil {
		t.Fatalf("restore backup: %v", err)
	}

	cns, _ := queries.GetCreditNotes(dbRestored, 0, 0, 0)
	if len(cns) != 1 || cns[0].Amount != 25000 {
		t.Errorf("expected 1 credit note after restore, got %+v", cns)
	}
	exps, _ := queries.GetExpensesByProperty(dbRestored, p1.ID)
	if len(exps) != 1 || exps[0].Title != "Plumber" {
		t.Errorf("expected 1 property expense after restore, got %+v", exps)
	}
}

func TestPIN(t *testing.T) {
	db := setupTestDB(t)

	enabled, _ := queries.IsPINEnabled(db)
	if enabled {
		t.Error("expected PIN not enabled initially")
	}

	if err := queries.SetPIN(db, "1234"); err != nil {
		t.Fatalf("set PIN: %v", err)
	}

	enabled, _ = queries.IsPINEnabled(db)
	if !enabled {
		t.Error("expected PIN enabled")
	}

	ok, _ := queries.VerifyPIN(db, "1234")
	if !ok {
		t.Error("expected valid PIN")
	}

	ok, _ = queries.VerifyPIN(db, "0000")
	if ok {
		t.Error("expected invalid PIN")
	}

	if err := queries.DisablePIN(db); err != nil {
		t.Fatalf("disable PIN: %v", err)
	}

	enabled, _ = queries.IsPINEnabled(db)
	if enabled {
		t.Error("expected PIN disabled")
	}
}

func TestEBUnitAndWaterFixedAndUnitBilling(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Oak", "Addr", 800000)
	// Tenant 1: EB rate=800 paise/unit, initial reading=1000, Water fixed=35000 paise.
	t1, _ := queries.CreateTenant(db, "T1", "111", "", prop.ID, 800000, "", 0, 0, true)
	t1, err := queries.UpdateTenantUtilities(db, t1.ID, 800, 1000.0, "fixed", 35000, 0, 0.0)
	if err != nil {
		t.Fatalf("update t1 utilities: %v", err)
	}

	// Tenant 2: EB rate=900 paise/unit, Water unit-based rate=1500 paise/unit, initial reading=200.
	t2, _ := queries.CreateTenant(db, "T2", "222", "", prop.ID, 600000, "", 0, 0, true)
	_, err = queries.UpdateTenantUtilities(db, t2.ID, 900, 500.0, "unit", 0, 1500, 200.0)
	if err != nil {
		t.Fatalf("update t2 utilities: %v", err)
	}

	// Preview Nov: should prefill prev readings & fixed water.
	preview, err := queries.GetBatchBillPreview(db, "2026-11")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(preview) != 2 {
		t.Fatalf("expected 2 preview items, got %d", len(preview))
	}
	if preview[0].EBPrevReading != 1000 || preview[0].WaterMode != "fixed" || preview[0].WaterAmount != 35000 {
		t.Fatalf("unexpected t1 preview: %+v", preview[0])
	}
	if preview[1].EBPrevReading != 500 || preview[1].WaterMode != "unit" || preview[1].WaterPrevReading != 200 || preview[1].WaterRate != 1500 {
		t.Fatalf("unexpected t2 preview: %+v", preview[1])
	}

	// Batch generate Nov:
	// T1: EB 1000->1120 (120 units * 800 paise = 96000), Water fixed = 35000 => total = 800000 + 96000 + 35000 = 931000.
	// T2: EB 500->550 (50 units * 900 paise = 45000), Water 200->220 (20 units * 1500 paise = 30000) => total = 600000 + 45000 + 30000 = 675000.
	created, _, err := queries.BatchCreateMonthlyBills(db, "2026-11", []database.BatchBillEntry{
		{
			TenantID: t1.ID,
			UtilityCharges: database.UtilityCharges{
				EBCurrReading: 1120,
			},
		},
		{
			TenantID: t2.ID,
			UtilityCharges: database.UtilityCharges{
				EBCurrReading:    550,
				WaterMode:        "unit",
				WaterCurrReading: 220,
			},
		},
	})
	if err != nil {
		t.Fatalf("batch Nov: %v", err)
	}
	if created[0].EBUnits != 120 || created[0].EBAmount != 96000 || created[0].WaterAmount != 35000 || created[0].TotalAmount != 931000 {
		t.Fatalf("unexpected Nov bill t1: %+v", created[0])
	}
	if created[1].EBUnits != 50 || created[1].EBAmount != 45000 || created[1].WaterUnits != 20 || created[1].WaterAmount != 30000 || created[1].TotalAmount != 675000 {
		t.Fatalf("unexpected Nov bill t2: %+v", created[1])
	}

	// Preview Dec: previous readings must auto-advance to 1120 and (550, 220)!
	previewDec, err := queries.GetBatchBillPreview(db, "2026-12")
	if err != nil {
		t.Fatalf("preview Dec: %v", err)
	}
	if previewDec[0].EBPrevReading != 1120 {
		t.Errorf("expected Dec t1 EBPrevReading 1120, got %.2f", previewDec[0].EBPrevReading)
	}
	if previewDec[1].EBPrevReading != 550 || previewDec[1].WaterPrevReading != 220 {
		t.Errorf("expected Dec t2 prev readings (550, 220), got (%.2f, %.2f)", previewDec[1].EBPrevReading, previewDec[1].WaterPrevReading)
	}

	// Current reading < previous reading must fail cleanly.
	_, _, err = queries.BatchCreateMonthlyBills(db, "2026-12", []database.BatchBillEntry{
		{
			TenantID:       t1.ID,
			UtilityCharges: database.UtilityCharges{EBCurrReading: 1100},
		},
	})
	if err == nil {
		t.Fatal("expected error when EB current reading < previous reading")
	}
}

func TestLegacySchemaMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	legacyDDL := `
		CREATE TABLE properties (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			address TEXT,
			unit_type TEXT DEFAULT 'Apartment',
			default_rent REAL DEFAULT 0.0,
			electricity_rate REAL DEFAULT 0.0,
			water_billing_type TEXT DEFAULT 'FIXED',
			water_charge REAL DEFAULT 0.0,
			water_rate REAL DEFAULT 0.0,
			maintenance_charge REAL DEFAULT 0.0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE tenants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			phone TEXT NOT NULL,
			email TEXT,
			property_id INTEGER,
			security_deposit REAL DEFAULT 0.0,
			opening_arrear REAL DEFAULT 0.0,
			move_in_date TEXT,
			initial_elec_meter REAL DEFAULT 0.0,
			initial_water_meter REAL DEFAULT 0.0,
			is_active INTEGER DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE bills (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			bill_number TEXT UNIQUE,
			tenant_id INTEGER NOT NULL,
			property_id INTEGER NOT NULL,
			billing_month TEXT NOT NULL,
			due_date TEXT NOT NULL,
			base_rent REAL DEFAULT 0.0,
			prev_electricity_meter REAL DEFAULT 0.0,
			curr_electricity_meter REAL DEFAULT 0.0,
			electricity_rate REAL DEFAULT 0.0,
			electricity_units REAL DEFAULT 0.0,
			electricity_amount REAL DEFAULT 0.0,
			water_billing_type TEXT DEFAULT 'FIXED',
			prev_water_meter REAL DEFAULT 0.0,
			curr_water_meter REAL DEFAULT 0.0,
			water_rate REAL DEFAULT 0.0,
			water_units REAL DEFAULT 0.0,
			water_amount REAL DEFAULT 0.0,
			discount_amount REAL DEFAULT 0.0,
			previous_balance REAL DEFAULT 0.0,
			total_amount REAL NOT NULL,
			paid_amount REAL DEFAULT 0.0,
			status TEXT DEFAULT 'PENDING',
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE payments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			bill_id INTEGER NOT NULL,
			amount REAL NOT NULL,
			payment_date TEXT NOT NULL,
			payment_method TEXT DEFAULT 'UPI',
			reference_no TEXT,
			notes TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE expenses (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			property_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			category TEXT NOT NULL,
			amount REAL NOT NULL,
			expense_date TEXT NOT NULL,
			paid_to TEXT DEFAULT '',
			payment_method TEXT DEFAULT 'Cash',
			notes TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		CREATE TABLE app_sessions (token TEXT PRIMARY KEY, created_at DATETIME, last_active DATETIME);

		INSERT INTO properties (id, name, default_rent, electricity_rate, water_billing_type, water_charge, maintenance_charge)
		VALUES (1, 'HOME_1', 5000, 7, 'FIXED', 300, 400);
		INSERT INTO tenants (id, name, phone, property_id, security_deposit)
		VALUES (1, 'JAIGANESH', '9566082220', 1, 10000);
		INSERT INTO bills (id, bill_number, tenant_id, property_id, billing_month, due_date, base_rent,
			prev_electricity_meter, curr_electricity_meter, electricity_rate, electricity_units, electricity_amount,
			water_billing_type, water_amount, total_amount, paid_amount, status, created_at)
		VALUES (1, 'RB-202611-1449', 1, 1, '2026-11', '2026-12-05', 5000,
			100, 200, 7, 100, 700, 'FIXED', 300, 6000, 6000, 'PAID', '2026-11-03 04:50:49');
		INSERT INTO payments (id, bill_id, amount, payment_date, payment_method)
		VALUES (1, 1, 6000, '2026-11-03', 'UPI');
		INSERT INTO expenses (id, property_id, title, category, amount, expense_date)
		VALUES (1, 1, 'Repair', 'Maintenance', 500, '2026-11-03');
	`
	if _, err := raw.Exec(legacyDDL); err != nil {
		t.Fatalf("seed legacy: %v", err)
	}
	pinSum := sha256.Sum256([]byte("1234"))
	_, _ = raw.Exec(`INSERT INTO app_settings(key, value) VALUES ('app_pin_enabled', 'true'), ('app_pin_hash', ?)`, hex.EncodeToString(pinSum[:]))
	_ = raw.Close()

	// Run InitDB migration on legacy DB.
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB on legacy: %v", err)
	}
	defer db.Close()

	bills, err := queries.GetAllBills(db, "", 0, 0)
	if err != nil {
		t.Fatalf("GetAllBills after migration: %v", err)
	}
	if len(bills) != 1 || bills[0].Rent != 500000 || bills[0].EBAmount != 70000 || bills[0].WaterAmount != 30000 || bills[0].IssueDate != "2026-11-03" {
		t.Fatalf("unexpected migrated bill: %+v", bills[0])
	}

	ten, err := queries.GetTenantByID(db, 1)
	if err != nil {
		t.Fatalf("GetTenantByID: %v", err)
	}
	if ten.EBRate != 700 || ten.WaterFixed != 30000 || ten.EBLastReading != 200 || ten.MaintenanceCharge != 40000 {
		t.Fatalf("unexpected migrated tenant: %+v", ten)
	}

	// Verify tenant maintenance charge flows into batch preview and generated bill totals.
	preview, err := queries.GetBatchBillPreview(db, "2026-12")
	if err != nil {
		t.Fatalf("GetBatchBillPreview: %v", err)
	}
	if len(preview) != 1 || preview[0].MaintenanceCharge != 40000 || preview[0].TotalDue != 570000 {
		t.Fatalf("expected preview maintenance 40000 & total 570000, got %+v", preview)
	}
	created, _, err := queries.BatchCreateMonthlyBills(db, "2026-12", []database.BatchBillEntry{{TenantID: 1}})
	if err != nil {
		t.Fatalf("BatchCreateMonthlyBills: %v", err)
	}
	if len(created) != 1 || created[0].MaintenanceCharge != 40000 || created[0].TotalAmount != 570000 {
		t.Fatalf("expected generated bill maintenance 40000 & total 570000, got %+v", created)
	}

	if _, err := queries.CreateExpense(db, nil, "General", "Other", 10000, "2026-12-01", "", "Cash", ""); err != nil {
		t.Fatalf("general NULL property expense after migration failed: %v", err)
	}

	enabled, _ := queries.IsPINEnabled(db)
	if !enabled {
		t.Fatal("expected legacy PIN enabled")
	}
	ok, _ := queries.VerifyPIN(db, "1234")
	if !ok {
		t.Fatal("expected legacy PIN 1234 to verify")
	}
}

func TestExtraChargeOptionalBatchEditAndCollect(t *testing.T) {
	db := setupTestDB(t)
	prop, err := queries.CreateProperty(db, "Maple Court", "", 500000)
	if err != nil {
		t.Fatalf("create prop: %v", err)
	}
	ten, err := queries.CreateTenant(db, "Arun", "9999999999", "", prop.ID, 500000, "2026-10-01", 0, 0, true)
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	// Optional extra charge on batch creation (0 for Nov, 25000 late fee for Dec after partial/unpaid).
	created, _, err := queries.BatchCreateMonthlyBills(db, "2026-11", []database.BatchBillEntry{
		{TenantID: ten.ID, Rent: 500000},
	})
	if err != nil || len(created) != 1 {
		t.Fatalf("batch nov: err=%v len=%d", err, len(created))
	}
	if created[0].ExtraCharge != 0 || created[0].TotalAmount != 500000 {
		t.Fatalf("expected default extra_charge=0 total=500000, got %+v", created[0])
	}

	// Update Nov bill with optional extra charge and confirm total updates cleanly.
	updated, err := queries.UpdateBill(db, created[0].ID, 500000, 0, 0, "2026-11-05", "", database.UtilityCharges{
		ExtraCharge:     20000,
		ExtraChargeNote: "Late fee",
	})
	if err != nil {
		t.Fatalf("update bill with extra: %v", err)
	}
	if updated.ExtraCharge != 20000 || updated.ExtraChargeNote != "Late fee" || updated.TotalAmount != 520000 {
		t.Fatalf("unexpected updated bill: %+v", updated)
	}

	// Record payment with an additional optional extra charge (e.g. Rs 100 = 10000 paise) atomically.
	if _, err := queries.RecordPaymentWithExtra(db, updated.ID, 530000, "2026-11-15", "UPI", "TXN1", "", 10000, "Extended delay"); err != nil {
		t.Fatalf("RecordPaymentWithExtra: %v", err)
	}
	after, err := queries.GetBillByID(db, updated.ID)
	if err != nil {
		t.Fatalf("GetBillByID: %v", err)
	}
	if after.ExtraCharge != 30000 || after.TotalAmount != 530000 || after.PaidAmount != 530000 || after.Status != "PAID" {
		t.Fatalf("expected extra=30000 total=530000 paid=530000 PAID, got %+v", after)
	}
	if after.ExtraChargeNote != "Late fee; Extended delay" {
		t.Fatalf("unexpected merged extra_charge_note: %q", after.ExtraChargeNote)
	}

	ledger, err := queries.GetTenantLedger(db, ten.ID)
	if err != nil {
		t.Fatalf("GetTenantLedger: %v", err)
	}
	if ledger.Outstanding != 0 {
		t.Fatalf("expected ledger outstanding 0 after settling bill+extra, got %v", ledger.Outstanding)
	}

	// Negative extra charge must be rejected.
	if _, err := queries.RecordPaymentWithExtra(db, updated.ID, 10000, "2026-11-16", "Cash", "", "", -5000, ""); err == nil {
		t.Fatal("expected error for negative extra charge")
	}
}

func TestDashboardUnbilledRespectsMoveInAndPrevCycle(t *testing.T) {
	db := setupTestDB(t)
	prop, err := queries.CreateProperty(db, "Oak Block", "", 700000)
	if err != nil {
		t.Fatalf("create prop: %v", err)
	}

	now := time.Now()
	prevMonth := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, now.Location()).Format("2006-01")
	curMonth := now.Format("2006-01")

	// Tenant A moved in before/during prevMonth -> unbilled until prevMonth bill exists.
	tenA, err := queries.CreateTenant(db, "Tenant A", "1111111111", "", prop.ID, 700000, prevMonth+"-01", 0, 0, true)
	if err != nil {
		t.Fatalf("create tenant A: %v", err)
	}
	// Tenant B moved in during current month -> should NOT be flagged unbilled for prevMonth.
	if _, err := queries.CreateTenant(db, "Tenant B", "2222222222", "", prop.ID, 700000, curMonth+"-05", 0, 0, true); err != nil {
		t.Fatalf("create tenant B: %v", err)
	}

	summary, err := queries.GetDashboardSummary(db)
	if err != nil {
		t.Fatalf("GetDashboardSummary: %v", err)
	}
	if summary.UnbilledTenants != 1 {
		t.Fatalf("expected 1 unbilled tenant for %s, got %d", prevMonth, summary.UnbilledTenants)
	}

	if _, _, err := queries.BatchCreateMonthlyBills(db, prevMonth, []database.BatchBillEntry{{TenantID: tenA.ID, Rent: 700000}}); err != nil {
		t.Fatalf("batch create prevMonth: %v", err)
	}
	summaryAfter, err := queries.GetDashboardSummary(db)
	if err != nil {
		t.Fatalf("GetDashboardSummary after: %v", err)
	}
	if summaryAfter.UnbilledTenants != 0 {
		t.Fatalf("expected 0 unbilled tenants after billing %s, got %d", prevMonth, summaryAfter.UnbilledTenants)
	}
}

func TestVacateBillDepositRefundAndDeactivate(t *testing.T) {
	db := setupTestDB(t)

	prop, err := queries.CreateProperty(db, "Sunrise Villa", "Main St", 1000000)
	if err != nil {
		t.Fatalf("create prop: %v", err)
	}
	ten, err := queries.CreateTenant(db, "Priya", "9999999999", "p@example.com", prop.ID, 1000000, "2026-01-01", 2000000, 0, true)
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if _, err := queries.UpdateTenantUtilities(db, ten.ID, 800, 100, "fixed", 20000, 0, 0); err != nil {
		t.Fatalf("update utilities: %v", err)
	}
	if _, err := queries.UpdateTenantMaintenance(db, ten.ID, 50000); err != nil {
		t.Fatalf("update maintenance: %v", err)
	}

	// Add an active credit note to verify credit notes + deposit both work cleanly.
	if _, err := queries.CreateCreditNote(db, ten.ID, prop.ID, nil, 100000, "Overpayment credit", "2026-11-10"); err != nil {
		t.Fatalf("create credit note: %v", err)
	}

	// Preview vacate on 2026-11-15 (15/30 days = Rs.5,000.00 prorated rent).
	preview, err := queries.GetVacateBillPreview(db, ten.ID, "2026-11-15")
	if err != nil {
		t.Fatalf("GetVacateBillPreview: %v", err)
	}
	if preview.DaysStayed != 15 || preview.DaysInMonth != 30 {
		t.Fatalf("unexpected days: %d/%d", preview.DaysStayed, preview.DaysInMonth)
	}
	if preview.ProratedRent != 500000 {
		t.Fatalf("expected prorated rent 500000, got %d", preview.ProratedRent)
	}
	if preview.GrossDue != 570000 { // 5000 + 500 maint + 200 water
		t.Fatalf("expected gross due 570000, got %d", preview.GrossDue)
	}
	if preview.DepositAdjusted != 470000 || preview.DepositRefund != 1530000 || preview.NetPayable != 0 {
		t.Fatalf("unexpected deposit settlement in preview: %+v", preview)
	}

	// Create vacate bill with final EB reading (100 -> 150 = 50u * Rs.8 = Rs.400) + Rs.1,500 painting deduction.
	// Gross = 5000 + 500 + 400 + 200 + 1500 = Rs.7,600 (760000)
	// After credit note (100000) = 660000
	// Deposit = 2000000 -> DepositAdjusted = 660000, DepositRefund = 1340000, TotalAmount = 0 (PAID).
	bill, updatedTen, err := queries.CreateVacateBill(db, ten.ID, database.VacateBillRequest{
		VacateDate:       "2026-11-15",
		Rent:             500000,
		ApplyDeposit:     true,
		DeactivateTenant: true,
		Notes:            "Final settlement",
		UtilityCharges: database.UtilityCharges{
			MaintenanceCharge: 50000,
			EBPrevReading:     100,
			EBCurrReading:     150,
			EBRate:            800,
			WaterMode:         "fixed",
			WaterAmount:       20000,
			ExtraCharge:       150000,
			ExtraChargeNote:   "Painting & cleaning",
		},
	})
	if err != nil {
		t.Fatalf("CreateVacateBill: %v", err)
	}
	if bill.BillType != "VACATE" || bill.VacateDate != "2026-11-15" {
		t.Fatalf("expected VACATE bill type and date, got %+v", bill)
	}
	if len(bill.BillNumber) < 3 || bill.BillNumber[:3] != "VS-" {
		t.Fatalf("expected VS- prefix, got %s", bill.BillNumber)
	}
	if bill.DepositAdjusted != 660000 || bill.DepositRefund != 1340000 || bill.TotalAmount != 0 || bill.Status != "PAID" {
		t.Fatalf("unexpected settlement totals: %+v", bill)
	}
	if updatedTen.IsActive || updatedTen.MoveOutDate != "2026-11-15" || updatedTen.EBLastReading != 150 {
		t.Fatalf("unexpected updated tenant: %+v", updatedTen)
	}

	// Duplicate vacate bill for same month must fail.
	if _, _, err := queries.CreateVacateBill(db, ten.ID, database.VacateBillRequest{
		VacateDate:   "2026-11-20",
		Rent:         500000,
		ApplyDeposit: true,
	}); err != queries.ErrDuplicateVacateBill {
		t.Fatalf("expected ErrDuplicateVacateBill, got %v", err)
	}

	// Editing the vacate bill must preserve deposit_adjusted in total_amount.
	edited, err := queries.UpdateBill(db, bill.ID, 500000, 0, 0, bill.DueDate, "Updated", database.UtilityCharges{
		MaintenanceCharge: 50000,
		EBPrevReading:     100,
		EBCurrReading:     150,
		EBRate:            800,
		WaterMode:         "fixed",
		WaterAmount:       20000,
		ExtraCharge:       200000,
		ExtraChargeNote:   "Painting & repair",
	})
	if err != nil {
		t.Fatalf("UpdateBill on vacate bill: %v", err)
	}
	// Gross = 5000+500+400+200+2000 = 8100 (810000); minus deposit_adjusted (660000) = 150000.
	if edited.TotalAmount != 150000 || edited.DepositAdjusted != 660000 {
		t.Fatalf("expected preserved deposit_adjusted=660000 total=150000, got %+v", edited)
	}

	// Backup round-trip must preserve vacate columns.
	exported, err := queries.ExportBackup(db)
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	db2 := setupTestDB(t)
	if err := queries.RestoreBackup(db2, exported); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	restoredBill, err := queries.GetBillByID(db2, bill.ID)
	if err != nil {
		t.Fatalf("GetBillByID restored: %v", err)
	}
	if restoredBill.BillType != "VACATE" || restoredBill.VacateDate != "2026-11-15" || restoredBill.DepositAdjusted != 660000 || restoredBill.DepositRefund != 1340000 {
		t.Fatalf("restored vacate bill mismatch: %+v", restoredBill)
	}
	restoredTen, err := queries.GetTenantByID(db2, ten.ID)
	if err != nil {
		t.Fatalf("GetTenantByID restored: %v", err)
	}
	if restoredTen.MoveOutDate != "2026-11-15" || restoredTen.IsActive {
		t.Fatalf("restored tenant mismatch: %+v", restoredTen)
	}
}

func TestVacateBillSameMonthAsMonthlyAndKeepActiveSkipsFutureBatch(t *testing.T) {
	db := setupTestDB(t)

	prop, _ := queries.CreateProperty(db, "Maple Court", "", 800000)
	ten, _ := queries.CreateTenant(db, "Arjun", "8888888888", "", prop.ID, 800000, "2026-01-01", 500000, 0, true)

	// Existing unpaid monthly bill for 2026-11 (Rs.8,000).
	monthly, err := queries.CreateBill(db, ten.ID, prop.ID, "2026-11", "2026-11-01", "2026-11-05", 800000, 0, 0, "")
	if err != nil {
		t.Fatalf("create monthly bill: %v", err)
	}

	// Vacate in SAME month (2026-11-20), keep tenant active until balance paid.
	// Previous balance carries the unpaid Rs.8,000 monthly bill + Rs.1,000 damage = Rs.9,000 gross.
	// Deposit Rs.5,000 adjusted -> Net payable Rs.4,000 (DRAFT).
	vacBill, updatedTen, err := queries.CreateVacateBill(db, ten.ID, database.VacateBillRequest{
		VacateDate:       "2026-11-20",
		Rent:             0,
		ApplyDeposit:     true,
		DeactivateTenant: false,
		UtilityCharges: database.UtilityCharges{
			ExtraCharge:     100000,
			ExtraChargeNote: "Repair",
		},
	})
	if err != nil {
		t.Fatalf("CreateVacateBill same month: %v", err)
	}
	if vacBill.PreviousBalance != 800000 || vacBill.DepositAdjusted != 500000 || vacBill.DepositRefund != 0 || vacBill.TotalAmount != 400000 {
		t.Fatalf("unexpected vacate bill with carried monthly bill: %+v", vacBill)
	}
	if !updatedTen.IsActive || updatedTen.MoveOutDate != "2026-11-20" {
		t.Fatalf("expected tenant active with move_out_date set, got %+v", updatedTen)
	}

	// Monthly bill must be marked carried to vacate bill.
	mAfter, _ := queries.GetBillByID(db, monthly.ID)
	if mAfter.CarriedToBillID == nil || *mAfter.CarriedToBillID != vacBill.ID {
		t.Fatalf("expected monthly bill carried to vacate bill %d, got %+v", vacBill.ID, mAfter)
	}

	// Next month batch preview (2026-12) must skip vacated tenant even though is_active = 1.
	previewItems, err := queries.GetBatchBillPreview(db, "2026-12")
	if err != nil {
		t.Fatalf("GetBatchBillPreview 2026-12: %v", err)
	}
	if len(previewItems) != 0 {
		t.Fatalf("expected vacated tenant skipped in next month preview, got %+v", previewItems)
	}

	// Ledger outstanding must equal net payable (400000).
	ledger, err := queries.GetTenantLedger(db, ten.ID)
	if err != nil {
		t.Fatalf("GetTenantLedger: %v", err)
	}
	if ledger.Outstanding != 400000 {
		t.Fatalf("expected ledger outstanding 400000, got %d", ledger.Outstanding)
	}

	// Deleting the vacate bill clears move_out_date.
	if err := queries.DeleteBill(db, vacBill.ID); err != nil {
		t.Fatalf("DeleteBill vacate: %v", err)
	}
	afterDelTen, _ := queries.GetTenantByID(db, ten.ID)
	if afterDelTen.MoveOutDate != "" {
		t.Fatalf("expected move_out_date cleared after deleting vacate bill, got %q", afterDelTen.MoveOutDate)
	}
}

func TestBackupExcludesPINAndValidatesEnums(t *testing.T) {
	db := setupTestDB(t)
	if err := queries.SetPIN(db, "4321"); err != nil {
		t.Fatalf("SetPIN: %v", err)
	}
	if err := queries.SetSetting(db, "landlord_name", "Owner"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	raw, err := queries.ExportBackup(db)
	if err != nil {
		t.Fatalf("ExportBackup: %v", err)
	}
	if strings.Contains(string(raw), "app_pin") {
		t.Fatalf("exported backup leaked app_pin setting: %s", string(raw))
	}

	// Restoring a backup containing app_pin entries must not overwrite the existing PIN.
	var parsed queries.BackupData
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	parsed.Settings = append(parsed.Settings, queries.SettingEntry{Key: "app_pin", Value: "tampered"})
	parsed.Settings = append(parsed.Settings, queries.SettingEntry{Key: "app_pin_hash", Value: "tampered"})
	tampered, _ := json.Marshal(parsed)
	if err := queries.RestoreBackup(db, tampered); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	ok, err := queries.VerifyPIN(db, "4321")
	if err != nil || !ok {
		t.Fatalf("expected original PIN 4321 preserved after restore, ok=%v err=%v", ok, err)
	}

	// Invalid bill status in backup must be rejected.
	parsed.Bills = append(parsed.Bills, &database.Bill{
		ID:           1,
		BillNumber:   "RB-1",
		TenantID:     1,
		PropertyID:   1,
		BillingMonth: "2026-12",
		Status:       "<script>alert(1)</script>",
	})
	badBackup, _ := json.Marshal(parsed)
	if err := queries.RestoreBackup(db, badBackup); err == nil {
		t.Fatal("expected RestoreBackup to reject invalid bill status")
	}
}

func TestDBFilePermissions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "perm.db")
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat db: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected DB file mode 0600, got %04o", perm)
	}

	if err := database.SaveDBPath(dbPath); err != nil {
		t.Fatalf("SaveDBPath: %v", err)
	}
	cfgInfo, err := os.Stat(database.ResolveConfigDBPathFile())
	if err != nil {
		t.Fatalf("stat db_path config: %v", err)
	}
	if perm := cfgInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected db_path config mode 0600, got %04o", perm)
	}
}
