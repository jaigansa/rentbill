package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"rentbill/internal/api"
	"rentbill/internal/database"
)

func futureDateStr(days int) string {
	return time.Now().AddDate(0, 0, days).Format("2006-01-02")
}

func currentMonthStr() string {
	return time.Now().Format("2006-01")
}

func TestHealth(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	res := GET(t, server, "/api/health")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status ok, got %s", body["status"])
	}
}

func TestCRUDProperty(t *testing.T) {
	server, db := setupTestServer(t)
	defer server.Close()

	res := POSTJSON(t, server, "/api/properties", map[string]interface{}{
		"name":         "Green Apartments",
		"address":      "Flat 3B, MG Road",
		"default_rent": 800000,
	})
	var prop database.Property
	requireCreated(t, res, &prop)
	if prop.Name != "Green Apartments" || prop.ID == 0 {
		t.Fatalf("unexpected property: %+v", prop)
	}

	res = GET(t, server, "/api/properties")
	var props []database.Property
	requireOK(t, res, &props)
	if len(props) != 1 {
		t.Fatalf("expected 1 property, got %d", len(props))
	}

	res = DELETE(t, server, "/api/properties/"+jsonID(prop.ID))
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 200, got %d: %s", res.StatusCode, string(body))
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM properties`).Scan(&count); err != nil {
		t.Fatalf("query count: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 properties in DB after delete, got %d", count)
	}
}

func TestCRUDTenant(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	propRes := POSTJSON(t, server, "/api/properties", map[string]interface{}{
		"name":         "Test Property",
		"address":      "Addr",
		"default_rent": 500000,
	})
	var prop database.Property
	requireCreated(t, propRes, &prop)

	// Omit is_active -> should default to true! Optional owner UPI & bank details.
	res := POSTJSON(t, server, "/api/tenants", map[string]interface{}{
		"name":                   "Ramesh Kumar",
		"phone":                  "9876543210",
		"email":                  "ramesh@example.com",
		"property_id":            prop.ID,
		"rent":                   500000,
		"payment_upi":            "owner@upi",
		"payment_account_holder": "Ramesh Landlord",
		"payment_bank_name":      "SBI",
		"payment_account_no":     "1234567890",
		"payment_ifsc":           "sbin0001234",
	})
	var tenant database.Tenant
	requireCreated(t, res, &tenant)
	if tenant.Name != "Ramesh Kumar" || !tenant.IsActive || tenant.PaymentUPI != "owner@upi" || tenant.PaymentAccountHolder != "Ramesh Landlord" || tenant.PaymentIFSC != "SBIN0001234" {
		t.Fatalf("unexpected tenant: %+v", tenant)
	}

	res = GET(t, server, "/api/tenants")
	var tenants []database.Tenant
	requireOK(t, res, &tenants)
	if len(tenants) != 1 {
		t.Fatalf("expected 1 tenant, got %d", len(tenants))
	}
}

func TestBillLifecycleAndEdit(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	propRes := POSTJSON(t, server, "/api/properties", map[string]interface{}{
		"name":         "Prop",
		"address":      "Addr",
		"default_rent": 500000,
	})
	var prop database.Property
	requireCreated(t, propRes, &prop)

	tenantRes := POSTJSON(t, server, "/api/tenants", map[string]interface{}{
		"name":        "Tenant",
		"property_id": prop.ID,
		"rent":        500000,
		"is_active":   true,
	})
	var tenant database.Tenant
	requireCreated(t, tenantRes, &tenant)

	billRes := POSTJSON(t, server, "/api/bills", map[string]interface{}{
		"tenant_id":     tenant.ID,
		"property_id":   prop.ID,
		"billing_month": currentMonthStr(),
		"issue_date":    futureDateStr(0),
		"due_date":      futureDateStr(10),
		"rent":          500000,
	})
	var bill database.Bill
	requireCreated(t, billRes, &bill)
	if bill.TotalAmount != 500000 || bill.Status != "DRAFT" {
		t.Fatalf("unexpected bill: %+v", bill)
	}

	// Mark SENT.
	sendRes := POSTJSON(t, server, "/api/bills/"+jsonID(bill.ID)+"/send", map[string]interface{}{})
	var sentBill database.Bill
	requireOK(t, sendRes, &sentBill)
	if sentBill.Status != "SENT" {
		t.Fatalf("expected status SENT, got %s", sentBill.Status)
	}

	// Update bill with paise JSON fields + EB & water unit calculation.
	putBody, _ := json.Marshal(map[string]interface{}{
		"rent":            550000,
		"eb_prev_reading": 100.0,
		"eb_curr_reading": 150.0,
		"eb_rate":         800,
		"water_mode":      "fixed",
		"water_amount":    20000,
		"discount_amount": 50000,
		"notes":           "adjusted",
	})
	putReq, _ := http.NewRequest(http.MethodPut, server.URL+"/api/bills/"+jsonID(bill.ID), bytes.NewReader(putBody))
	putReq.Header.Set("Content-Type", "application/json")
	putRes, err := server.Client().Do(putReq)
	if err != nil {
		t.Fatalf("put bill: %v", err)
	}
	var editedBill database.Bill
	requireOK(t, putRes, &editedBill)
	// 550000 + (50 * 800 = 40000) + 20000 - 50000 = 560000
	if editedBill.EBUnits != 50 || editedBill.EBAmount != 40000 || editedBill.WaterAmount != 20000 || editedBill.TotalAmount != 560000 || editedBill.Status != "SENT" {
		t.Fatalf("unexpected edited bill: %+v", editedBill)
	}

	// Record full payment.
	payRes := POSTJSON(t, server, "/api/bills/"+jsonID(bill.ID)+"/payments", map[string]interface{}{
		"amount":         560000,
		"payment_date":   futureDateStr(0),
		"payment_method": "UPI",
		"reference_no":   "upi123",
	})
	var payment database.Payment
	requireCreated(t, payRes, &payment)

	billGet := GET(t, server, "/api/bills/"+jsonID(bill.ID))
	var updated database.Bill
	requireOK(t, billGet, &updated)
	if updated.Status != "PAID" {
		t.Fatalf("expected status PAID, got %s", updated.Status)
	}
}

func TestBatchCreateIdempotent(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	propRes := POSTJSON(t, server, "/api/properties", map[string]interface{}{
		"name":         "Prop",
		"address":      "Addr",
		"default_rent": 600000,
	})
	var prop database.Property
	requireCreated(t, propRes, &prop)

	t1Res := POSTJSON(t, server, "/api/tenants", map[string]interface{}{"name": "Tenant 1", "property_id": prop.ID, "rent": 600000})
	var t1 database.Tenant
	requireCreated(t, t1Res, &t1)

	t2Res := POSTJSON(t, server, "/api/tenants", map[string]interface{}{"name": "Tenant 2", "property_id": prop.ID, "rent": 600000})
	var t2 database.Tenant
	requireCreated(t, t2Res, &t2)

	batchRes := POSTJSON(t, server, "/api/bills/batch", map[string]interface{}{
		"month": "2026-12",
		"entries": []map[string]interface{}{
			{"tenant_id": t1.ID, "rent": 600000},
			{"tenant_id": t2.ID, "rent": 600000},
		},
	})
	var batchResult map[string]interface{}
	requireOK(t, batchRes, &batchResult)
	if len(batchResult["created"].([]interface{})) != 2 {
		t.Fatalf("expected 2 created")
	}

	batchRes2 := POSTJSON(t, server, "/api/bills/batch", map[string]interface{}{
		"month": "2026-12",
		"entries": []map[string]interface{}{
			{"tenant_id": t1.ID, "rent": 600000},
			{"tenant_id": t2.ID, "rent": 600000},
		},
	})
	var batchResult2 map[string]interface{}
	requireOK(t, batchRes2, &batchResult2)
	if len(batchResult2["created"].([]interface{})) != 0 || len(batchResult2["skipped"].([]interface{})) != 2 {
		t.Fatalf("expected 0 created and 2 skipped on second run")
	}
}

func TestPINEnforcement(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	// Set PIN.
	setRes := POSTJSON(t, server, "/api/auth/set-pin", map[string]interface{}{"pin": "1234"})
	if setRes.StatusCode != http.StatusOK {
		t.Fatalf("set-pin expected 200, got %d", setRes.StatusCode)
	}

	// Unauthenticated request to protected route MUST return 401.
	unauthProps := GET(t, server, "/api/properties")
	if unauthProps.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when PIN enabled without session, got %d", unauthProps.StatusCode)
	}

	// Unauthenticated disable-pin MUST return 401.
	unauthDisable := POSTJSON(t, server, "/api/auth/disable-pin", map[string]interface{}{})
	if unauthDisable.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated disable-pin, got %d", unauthDisable.StatusCode)
	}

	// Wrong PIN returns 401.
	wrongRes := POSTJSON(t, server, "/api/auth/verify", map[string]interface{}{"pin": "0000"})
	if wrongRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong PIN, got %d", wrongRes.StatusCode)
	}

	// Verify correct PIN and capture token.
	verifyRes := POSTJSON(t, server, "/api/auth/verify", map[string]interface{}{"pin": "1234"})
	var verifyBody map[string]string
	requireOK(t, verifyRes, &verifyBody)
	tok := verifyBody["token"]
	if tok == "" {
		t.Fatal("expected session token from /api/auth/verify")
	}

	// Authenticated request with Bearer token succeeds.
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/properties", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	authedProps, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("authed get: %v", err)
	}
	if authedProps.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with Bearer token, got %d", authedProps.StatusCode)
	}

	// Authenticated disable-pin succeeds.
	disReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/auth/disable-pin", bytes.NewReader([]byte(`{}`)))
	disReq.Header.Set("Content-Type", "application/json")
	disReq.Header.Set("Authorization", "Bearer "+tok)
	disRes, err := server.Client().Do(disReq)
	if err != nil {
		t.Fatalf("disable-pin: %v", err)
	}
	if disRes.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(disRes.Body)
		t.Fatalf("expected 200 for authed disable-pin, got %d: %s", disRes.StatusCode, string(body))
	}
}

func TestSecurityMiddlewareTokenAndOrigin(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sec.db")
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("init db: %v", err)
	}
	defer db.Close()

	srv := api.NewServer(db)
	srv.SetLocalAppToken("topsecret")
	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)
	handler := api.SecurityMiddleware(mux, "127.0.0.1", false)
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// 1. /api/health does not require app token.
	res, _ := ts.Client().Get(ts.URL + "/api/health")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected /api/health 200, got %d", res.StatusCode)
	}

	// 2. /api/properties without token -> 403.
	res, _ = ts.Client().Get(ts.URL + "/api/properties")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without app token, got %d", res.StatusCode)
	}

	// 3. /api/properties with X-RentBill-Token -> 200.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/properties", nil)
	req.Header.Set("X-RentBill-Token", "topsecret")
	res, _ = ts.Client().Do(req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with app token, got %d", res.StatusCode)
	}

	// 4. Same-origin POST with port in Origin matches Host -> 201!
	postReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/properties", bytes.NewReader([]byte(`{"name":"Oak","default_rent":1000}`)))
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("X-RentBill-Token", "topsecret")
	postReq.Header.Set("Origin", ts.URL)
	res, _ = ts.Client().Do(postReq)
	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 201 for matching Origin %s, got %d: %s", ts.URL, res.StatusCode, string(body))
	}

	// 5. Cross-origin POST -> 403!
	evilReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/properties", bytes.NewReader([]byte(`{"name":"Evil"}`)))
	evilReq.Header.Set("Content-Type", "application/json")
	evilReq.Header.Set("X-RentBill-Token", "topsecret")
	evilReq.Header.Set("Origin", "http://evil.com")
	res, _ = ts.Client().Do(evilReq)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", res.StatusCode)
	}

	// 6. DNS rebinding Host header -> 400!
	rebindReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	rebindReq.Host = "evil.com:8080"
	res, _ = ts.Client().Do(rebindReq)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for DNS rebinding host, got %d", res.StatusCode)
	}
}

func TestSettingsDBPathSwitch(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	initialPath := filepath.Join(t.TempDir(), "initial.db")
	db, err := database.InitDB(initialPath)
	if err != nil {
		t.Fatalf("InitDB initial: %v", err)
	}

	srv := api.NewServer(db)
	srv.SetDBInfo(initialPath, false)
	defer func() {
		if active := srv.GetDB(); active != nil {
			_ = active.Close()
		}
	}()

	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Create a property in the initial database.
	res := POSTJSON(t, ts, "/api/properties", map[string]interface{}{"name": "Sync Block", "default_rent": 9000})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", res.StatusCode)
	}

	// Switch to a new DB path with copy_current = true.
	customPath := filepath.Join(t.TempDir(), "nested", "custom.db")
	res = POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{
		"path":         customPath,
		"copy_current": true,
	})
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 200 switching db path, got %d: %s", res.StatusCode, string(b))
	}

	if got := database.ReadSavedDBPath(); got != customPath {
		t.Fatalf("expected saved db path %q, got %q", customPath, got)
	}

	// Verify /api/info reflects the new path, custom flag, and copied properties.
	infoRes := GET(t, ts, "/api/info")
	var info map[string]interface{}
	requireOK(t, infoRes, &info)
	if info["db_path"] != customPath || info["is_custom_db_path"] != true || info["default_db_exists"] != false {
		t.Fatalf("unexpected info on custom path: %+v", info)
	}
	propsRes := GET(t, ts, "/api/properties")
	var props []map[string]interface{}
	requireOK(t, propsRes, &props)
	if len(props) != 1 || props[0]["name"] != "Sync Block" {
		t.Fatalf("expected copied property in new DB, got %+v", props)
	}

	// Trailing-slash directory path auto-appends rentbill.db.
	dirTarget := filepath.Join(t.TempDir(), "folder") + string(os.PathSeparator)
	res = POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{
		"path":         dirTarget,
		"copy_current": true,
	})
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 200 for directory hint path, got %d: %s", res.StatusCode, string(b))
	}
	wantDirDB := filepath.Join(strings.TrimSuffix(dirTarget, string(os.PathSeparator)), "rentbill.db")
	if curPath, _ := srv.GetDBInfo(); curPath != wantDirDB {
		t.Fatalf("expected active path %q for folder hint, got %q", wantDirDB, curPath)
	}

	// Reject copy_current = true when destination already exists.
	existingFile := filepath.Join(t.TempDir(), "exists.db")
	if err := os.WriteFile(existingFile, []byte("placeholder"), 0o644); err != nil {
		t.Fatalf("write placeholder: %v", err)
	}
	res = POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{
		"path":         existingFile,
		"copy_current": true,
	})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when copying over existing file, got %d", res.StatusCode)
	}

	// Reset back to default DB path while copying current data back.
	res = POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{
		"reset":        true,
		"copy_current": true,
	})
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 200 resetting db path, got %d: %s", res.StatusCode, string(b))
	}
	if got := database.ReadSavedDBPath(); got != "" {
		t.Fatalf("expected saved db path cleared after reset, got %q", got)
	}
	if curPath, _ := srv.GetDBInfo(); curPath != database.DefaultDBPath() {
		t.Fatalf("expected active path %q after reset, got %q", database.DefaultDBPath(), curPath)
	}
	infoAfterRes := GET(t, ts, "/api/info")
	var infoAfter map[string]interface{}
	requireOK(t, infoAfterRes, &infoAfter)
	if infoAfter["is_custom_db_path"] != false || infoAfter["default_db_exists"] != true {
		t.Fatalf("unexpected info after reset: %+v", infoAfter)
	}
	propsAfterRes := GET(t, ts, "/api/properties")
	var propsAfter []map[string]interface{}
	requireOK(t, propsAfterRes, &propsAfter)
	if len(propsAfter) != 1 || propsAfter[0]["name"] != "Sync Block" {
		t.Fatalf("expected property copied back to default DB, got %+v", propsAfter)
	}
}

func TestExtraChargeOptionalAPI(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	propRes := POSTJSON(t, server, "/api/properties", map[string]interface{}{"name": "Cedar Residency", "default_rent": 600000})
	var prop database.Property
	requireCreated(t, propRes, &prop)

	tenRes := POSTJSON(t, server, "/api/tenants", map[string]interface{}{"name": "Vikram", "property_id": prop.ID, "rent": 600000})
	var ten database.Tenant
	requireCreated(t, tenRes, &ten)

	// Create bill without extra charge (optional defaults to 0).
	billRes := POSTJSON(t, server, "/api/bills", map[string]interface{}{
		"tenant_id":     ten.ID,
		"property_id":   prop.ID,
		"billing_month": "2026-11",
		"due_date":      "2026-11-05",
		"rent":          600000,
	})
	var bill database.Bill
	requireCreated(t, billRes, &bill)
	if bill.ExtraCharge != 0 || bill.TotalAmount != 600000 {
		t.Fatalf("expected extra=0 total=600000, got %+v", bill)
	}

	// Record payment with optional extra charge and reason atomically.
	payRes := POSTJSON(t, server, "/api/bills/"+jsonID(bill.ID)+"/payments", map[string]interface{}{
		"amount":            630000,
		"payment_date":      "2026-11-12",
		"payment_method":    "UPI",
		"extra_charge":      30000,
		"extra_charge_note": "Late fee (7d)",
	})
	if payRes.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(payRes.Body)
		t.Fatalf("expected 201 recording payment with extra charge, got %d: %s", payRes.StatusCode, string(b))
	}

	getBillRes := GET(t, server, "/api/bills/"+jsonID(bill.ID))
	var updated database.Bill
	requireOK(t, getBillRes, &updated)
	if updated.ExtraCharge != 30000 || updated.ExtraChargeNote != "Late fee (7d)" || updated.TotalAmount != 630000 || updated.PaidAmount != 630000 || updated.Status != "PAID" {
		t.Fatalf("unexpected updated bill after payment with extra charge: %+v", updated)
	}
}

func TestTenantVacatePreviewAndCreateAPI(t *testing.T) {
	server, _ := setupTestServer(t)
	defer server.Close()

	propRes := POSTJSON(t, server, "/api/properties", map[string]interface{}{
		"name":         "Palm Residency",
		"default_rent": 900000,
	})
	var prop database.Property
	requireCreated(t, propRes, &prop)

	tenRes := POSTJSON(t, server, "/api/tenants", map[string]interface{}{
		"name":             "Karthik",
		"property_id":      prop.ID,
		"rent":             900000,
		"security_deposit": 1500000,
		"move_in_date":     "2026-01-01",
		"eb_rate":          700,
		"eb_last_reading":  200,
	})
	var ten database.Tenant
	requireCreated(t, tenRes, &ten)

	// Preview vacate on 2026-11-10 (10/30 of 900000 = 300000).
	prevRes := GET(t, server, "/api/tenants/"+jsonID(ten.ID)+"/vacate/preview?vacate_date=2026-11-10")
	var preview database.VacateBillPreview
	requireOK(t, prevRes, &preview)
	if preview.ProratedRent != 300000 || preview.DepositAdjusted != 300000 || preview.DepositRefund != 1200000 {
		t.Fatalf("unexpected vacate preview: %+v", preview)
	}

	// Create vacate bill via POST (omitting apply_deposit & deactivate_tenant should default to true).
	vacRes := POSTJSON(t, server, "/api/tenants/"+jsonID(ten.ID)+"/vacate", map[string]interface{}{
		"vacate_date":     "2026-11-10",
		"rent":            300000,
		"eb_prev_reading": 200,
		"eb_curr_reading": 250,
		"eb_rate":         700,
	})
	var vacResp struct {
		Bill   database.Bill   `json:"bill"`
		Tenant database.Tenant `json:"tenant"`
	}
	requireCreated(t, vacRes, &vacResp)
	// Gross = 300000 + (50 * 700 = 35000) = 335000; Deposit 1500000 -> Refund 1165000; Net 0 (PAID).
	if vacResp.Bill.BillType != "VACATE" || vacResp.Bill.DepositAdjusted != 335000 || vacResp.Bill.DepositRefund != 1165000 || vacResp.Bill.Status != "PAID" {
		t.Fatalf("unexpected vacate bill response: %+v", vacResp.Bill)
	}
	if vacResp.Tenant.IsActive || vacResp.Tenant.MoveOutDate != "2026-11-10" {
		t.Fatalf("expected deactivated tenant with move_out_date, got %+v", vacResp.Tenant)
	}

	// Duplicate vacate in same month -> 409 Conflict.
	dupRes := POSTJSON(t, server, "/api/tenants/"+jsonID(ten.ID)+"/vacate", map[string]interface{}{
		"vacate_date": "2026-11-12",
		"rent":        300000,
	})
	if dupRes.StatusCode != http.StatusConflict {
		b, _ := io.ReadAll(dupRes.Body)
		t.Fatalf("expected 409 conflict, got %d: %s", dupRes.StatusCode, string(b))
	}
}

func jsonID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func TestSecurityHardeningControls(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hardening.db")
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	srv := api.NewServer(db)
	srv.SetDBInfo(dbPath, false)
	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)
	ts := httptest.NewServer(api.SecurityMiddleware(mux, "127.0.0.1", false))
	defer ts.Close()

	// 1. Protected app_pin* keys cannot be written via POST /api/settings.
	for _, key := range []string{"app_pin", "app_pin_hash", "app_pin_enabled", "APP_PIN_EXTRA"} {
		res := POSTJSON(t, ts, "/api/settings", map[string]string{"key": key, "value": "evil"})
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for protected setting key %q, got %d", key, res.StatusCode)
		}
	}

	// 2. Printer SSRF validation rejects loopback, metadata, unspecified hosts & bad ports.
	for _, badHost := range []string{"127.0.0.1", "localhost", "::1", "169.254.169.254", "0.0.0.0"} {
		res := POSTJSON(t, ts, "/api/settings", map[string]string{"key": "printer_host", "value": badHost})
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for forbidden printer_host %q, got %d", badHost, res.StatusCode)
		}
	}
	for _, badPort := range []string{"0", "70000", "abc"} {
		res := POSTJSON(t, ts, "/api/settings", map[string]string{"key": "printer_port", "value": badPort})
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid printer_port %q, got %d", badPort, res.StatusCode)
		}
	}

	// 3. DB path requires a valid DB extension locally.
	nonDB := filepath.Join(t.TempDir(), "notes.txt")
	res := POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{"path": nonDB})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-db extension, got %d", res.StatusCode)
	}

	// 4. DB path switching is blocked in LAN sharing mode.
	srv.SetAllowRemote(true)
	lanRes := POSTJSON(t, ts, "/api/settings/db-path", map[string]interface{}{"path": filepath.Join(t.TempDir(), "new.db")})
	if lanRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for db-path switch in LAN mode, got %d", lanRes.StatusCode)
	}
	srv.SetAllowRemote(false)

	// 5. Pagination limit is capped at 1000.
	limRes := GET(t, ts, "/api/properties?limit=999999")
	if limRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for paginated properties, got %d", limRes.StatusCode)
	}
	if got := limRes.Header.Get("X-Pagination-Limit"); got != "1000" {
		t.Fatalf("expected X-Pagination-Limit 1000, got %q", got)
	}

	// 6. Changing PIN revokes previously issued sessions.
	set1 := POSTJSON(t, ts, "/api/auth/set-pin", map[string]string{"pin": "1111"})
	var body1 map[string]string
	requireOK(t, set1, &body1)
	tok1 := body1["token"]

	set2 := POSTJSON(t, ts, "/api/auth/set-pin", map[string]string{"pin": "2222", "current_pin": "1111"})
	var body2 map[string]string
	requireOK(t, set2, &body2)
	tok2 := body2["token"]

	reqOld, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/properties", nil)
	reqOld.Header.Set("Authorization", "Bearer "+tok1)
	if r, _ := ts.Client().Do(reqOld); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old session token revoked after PIN change (401), got %d", r.StatusCode)
	}

	reqNew, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/properties", nil)
	reqNew.Header.Set("Authorization", "Bearer "+tok2)
	if r, _ := ts.Client().Do(reqNew); r.StatusCode != http.StatusOK {
		t.Fatalf("expected new session token valid after PIN change (200), got %d", r.StatusCode)
	}

	// 7. Per-IP PIN rate limiting isolates lockouts between different RemoteAddrs.
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/verify", strings.NewReader(`{"pin":"0000"}`))
		req.Host = "127.0.0.1:8080"
		req.RemoteAddr = "192.168.1.50:12345"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	lockedReq := httptest.NewRequest(http.MethodPost, "/api/auth/verify", strings.NewReader(`{"pin":"2222"}`))
	lockedReq.Host = "127.0.0.1:8080"
	lockedReq.RemoteAddr = "192.168.1.50:12346"
	lockedReq.Header.Set("Content-Type", "application/json")
	lockedRec := httptest.NewRecorder()
	mux.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 for locked IP, got %d", lockedRec.Code)
	}

	otherReq := httptest.NewRequest(http.MethodPost, "/api/auth/verify", strings.NewReader(`{"pin":"2222"}`))
	otherReq.Host = "127.0.0.1:8080"
	otherReq.RemoteAddr = "192.168.1.51:22222"
	otherReq.Header.Set("Content-Type", "application/json")
	otherRec := httptest.NewRecorder()
	mux.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for separate client IP, got %d", otherRec.Code)
	}
}

func TestReportSummaryDateRangeAPI(t *testing.T) {
	ts, _ := setupTestServer(t)

	var prop database.Property
	requireCreated(t, POSTJSON(t, ts, "/api/properties", map[string]any{
		"name":         "Audit Heights",
		"address":      "42 Audit Lane",
		"default_rent": 1000000,
	}), &prop)

	var tenant database.Tenant
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name":             "Audit Tenant",
		"phone":            "9876543210",
		"property_id":      prop.ID,
		"rent":             1000000,
		"security_deposit": 2500000,
		"move_in_date":     "2025-01-01",
		"is_active":        true,
	}), &tenant)

	var marBill database.Bill
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenant.ID,
		"billing_month": "2025-03",
		"issue_date":    "2025-03-01",
		"due_date":      "2025-03-10",
		"rent":          1000000,
		"water_mode":    "fixed",
	}), &marBill)

	var marPay database.Payment
	requireCreated(t, POSTJSON(t, ts, "/api/payments", map[string]any{
		"bill_id":        marBill.ID,
		"amount":         1000000,
		"payment_date":   "2025-03-20",
		"payment_method": "Cash",
		"reference_no":   "CASH-MAR",
	}), &marPay)

	var aprBill database.Bill
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenant.ID,
		"billing_month": "2025-04",
		"issue_date":    "2025-04-01",
		"due_date":      "2025-04-10",
		"rent":          1200000,
		"water_mode":    "fixed",
	}), &aprBill)

	var aprPay database.Payment
	requireCreated(t, POSTJSON(t, ts, "/api/payments", map[string]any{
		"bill_id":        aprBill.ID,
		"amount":         1200000,
		"payment_date":   "2025-04-10",
		"payment_method": "UPI",
		"reference_no":   "UTR-APR-10",
	}), &aprPay)

	var marExp database.Expense
	requireCreated(t, POSTJSON(t, ts, "/api/expenses", map[string]any{
		"property_id":    prop.ID,
		"title":          "Plumbing March",
		"category":       "Repairs",
		"amount":         300000,
		"expense_date":   "2025-03-25",
		"paid_to":        "Raju Plumber",
		"payment_method": "Cash",
	}), &marExp)

	var aprExp database.Expense
	requireCreated(t, POSTJSON(t, ts, "/api/expenses", map[string]any{
		"property_id":    prop.ID,
		"title":          "Common EB April",
		"category":       "Utility",
		"amount":         400000,
		"expense_date":   "2025-04-15",
		"paid_to":        "TNEB",
		"payment_method": "UPI",
	}), &aprExp)

	var allSummary database.ReportSummary
	requireOK(t, GET(t, ts, "/api/reports/summary"), &allSummary)
	if allSummary.TotalCollected != 2200000 {
		t.Fatalf("expected all-time collected 2200000, got %d", allSummary.TotalCollected)
	}
	if allSummary.TotalExpenses != 700000 {
		t.Fatalf("expected all-time expenses 700000, got %d", allSummary.TotalExpenses)
	}

	var fySummary database.ReportSummary
	requireOK(t, GET(t, ts, "/api/reports/summary?from=2025-04-01&to=2026-03-31"), &fySummary)
	if fySummary.TotalCollected != 1200000 {
		t.Fatalf("expected FY collected 1200000, got %d", fySummary.TotalCollected)
	}
	if fySummary.TotalExpenses != 400000 {
		t.Fatalf("expected FY expenses 400000, got %d", fySummary.TotalExpenses)
	}
	if fySummary.NetIncome != 800000 {
		t.Fatalf("expected FY net_income 800000, got %d", fySummary.NetIncome)
	}
	if len(fySummary.MonthlyBreakdown) != 1 || fySummary.MonthlyBreakdown[0].Month != "2025-04" {
		t.Fatalf("expected 1 monthly breakdown entry for 2025-04, got %+v", fySummary.MonthlyBreakdown)
	}
	if len(fySummary.CollectionByMethod) != 1 || fySummary.CollectionByMethod[0].Method != "UPI" {
		t.Fatalf("expected only UPI in collection_by_method, got %+v", fySummary.CollectionByMethod)
	}
	if len(fySummary.ExpenseByCategory) != 1 || fySummary.ExpenseByCategory[0].Category != "Utility" {
		t.Fatalf("expected only Utility in expense_by_category, got %+v", fySummary.ExpenseByCategory)
	}

	badDateRes := GET(t, ts, "/api/reports/summary?from=bad-date&to=2026-03-31")
	defer badDateRes.Body.Close()
	if badDateRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid from date, got %d", badDateRes.StatusCode)
	}

	invertedRes := GET(t, ts, "/api/reports/summary?from=2026-04-01&to=2025-03-31")
	defer invertedRes.Body.Close()
	if invertedRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for inverted date range, got %d", invertedRes.StatusCode)
	}
}

func TestBillManualIssueDateAPI(t *testing.T) {
	ts, _ := setupTestServer(t)

	var prop database.Property
	requireCreated(t, POSTJSON(t, ts, "/api/properties", map[string]any{
		"name":         "IssueDate Villa",
		"default_rent": 900000,
	}), &prop)

	var tenant database.Tenant
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name":         "Manual Date Tenant",
		"phone":        "9876543211",
		"property_id":  prop.ID,
		"rent":         900000,
		"move_in_date": "2025-01-01",
		"is_active":    true,
	}), &tenant)

	var singleBill database.Bill
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenant.ID,
		"billing_month": "2025-06",
		"issue_date":    "2025-06-01",
		"due_date":      "2025-06-05",
		"rent":          900000,
		"water_mode":    "fixed",
	}), &singleBill)
	if singleBill.IssueDate != "2025-06-01" {
		t.Fatalf("expected single bill issue_date 2025-06-01, got %q", singleBill.IssueDate)
	}

	doPut := func(path string, body any) *http.Response {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal put body: %v", err)
		}
		req, _ := http.NewRequest(http.MethodPut, ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("put %s: %v", path, err)
		}
		return res
	}

	var updated database.Bill
	requireOK(t, doPut("/api/bills/"+jsonID(singleBill.ID), map[string]any{
		"issue_date": "2025-06-02",
		"due_date":   "2025-06-07",
	}), &updated)
	if updated.IssueDate != "2025-06-02" || updated.DueDate != "2025-06-07" {
		t.Fatalf("expected updated issue_date 2025-06-02 and due_date 2025-06-07, got %q / %q", updated.IssueDate, updated.DueDate)
	}

	var preserved database.Bill
	requireOK(t, doPut("/api/bills/"+jsonID(singleBill.ID), map[string]any{
		"notes": "preserve dates",
	}), &preserved)
	if preserved.IssueDate != "2025-06-02" {
		t.Fatalf("expected issue_date preserved as 2025-06-02 when omitted, got %q", preserved.IssueDate)
	}

	var batchResp struct {
		Created []*database.Bill `json:"created"`
		Skipped []int64          `json:"skipped"`
	}
	requireOK(t, POSTJSON(t, ts, "/api/bills/batch", map[string]any{
		"month":      "2025-07",
		"issue_date": "2025-07-01",
		"entries": []map[string]any{
			{"tenant_id": tenant.ID, "rent": 900000, "water_mode": "fixed"},
		},
	}), &batchResp)
	if len(batchResp.Created) != 1 || batchResp.Created[0].IssueDate != "2025-07-01" {
		t.Fatalf("expected batch bill issue_date 2025-07-01, got %+v", batchResp.Created)
	}

	badSingle := POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenant.ID,
		"billing_month": "2025-08",
		"issue_date":    "01-08-2025",
		"rent":          900000,
	})
	defer badSingle.Body.Close()
	if badSingle.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid issue_date on single create, got %d", badSingle.StatusCode)
	}

	badBatch := POSTJSON(t, ts, "/api/bills/batch", map[string]any{
		"month":      "2025-08",
		"issue_date": "not-a-date",
		"entries":    []map[string]any{{"tenant_id": tenant.ID}},
	})
	defer badBatch.Body.Close()
	if badBatch.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid issue_date on batch create, got %d", badBatch.StatusCode)
	}
}

func TestReportAgingPaginationAPI(t *testing.T) {
	ts, _ := setupTestServer(t)

	var prop database.Property
	requireCreated(t, POSTJSON(t, ts, "/api/properties", map[string]any{
		"name":         "Aging Towers",
		"default_rent": 500000,
	}), &prop)

	var tenA, tenB database.Tenant
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name":         "Alpha Tenant",
		"phone":        "9876500001",
		"property_id":  prop.ID,
		"rent":         500000,
		"move_in_date": "2025-01-01",
		"is_active":    true,
	}), &tenA)
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name":         "Beta Tenant",
		"phone":        "9876500002",
		"property_id":  prop.ID,
		"rent":         600000,
		"move_in_date": "2025-01-01",
		"is_active":    true,
	}), &tenB)

	var bA1, bA2, bB1 database.Bill
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenA.ID,
		"billing_month": "2025-01",
		"issue_date":    futureDateStr(-80),
		"due_date":      futureDateStr(-70),
		"rent":          500000,
		"water_mode":    "fixed",
	}), &bA1)
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenA.ID,
		"billing_month": "2025-02",
		"issue_date":    futureDateStr(-20),
		"due_date":      futureDateStr(-10),
		"rent":          500000,
		"water_mode":    "fixed",
	}), &bA2)
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id":     tenB.ID,
		"billing_month": "2025-03",
		"issue_date":    futureDateStr(0),
		"due_date":      futureDateStr(5),
		"rent":          600000,
		"water_mode":    "fixed",
	}), &bB1)

	res := GET(t, ts, "/api/reports/aging?limit=1&offset=0")
	if res.Header.Get("X-Total-Count") != "2" {
		res.Body.Close()
		t.Fatalf("expected X-Total-Count=2, got %q", res.Header.Get("X-Total-Count"))
	}
	var page1 []database.AgingEntry
	requireOK(t, res, &page1)
	if len(page1) != 1 || page1[0].TenantName != "Alpha Tenant" || page1[0].TotalOutstanding != 1000000 {
		t.Fatalf("expected full Alpha Tenant aggregate (1000000), got %+v", page1)
	}
	if page1[0].Overdue90 != 500000 || page1[0].Overdue30 != 500000 {
		t.Fatalf("expected 500000 in 61+d and 500000 in 1-30d, got %+v", page1[0])
	}

	res2 := GET(t, ts, "/api/reports/aging?limit=1&offset=1")
	var page2 []database.AgingEntry
	requireOK(t, res2, &page2)
	if len(page2) != 1 || page2[0].TenantName != "Beta Tenant" || page2[0].Current != 600000 {
		t.Fatalf("expected Beta Tenant on page 2 with Current 600000, got %+v", page2)
	}
}

func TestFilteredListPaginationAPI(t *testing.T) {
	ts, _ := setupTestServer(t)

	var p1, p2 database.Property
	requireCreated(t, POSTJSON(t, ts, "/api/properties", map[string]any{"name": "Green Park", "default_rent": 500000}), &p1)
	requireCreated(t, POSTJSON(t, ts, "/api/properties", map[string]any{"name": "Blue View", "default_rent": 600000}), &p2)

	var t1, t2, t3 database.Tenant
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name": "Alice", "phone": "9000000001", "property_id": p1.ID, "rent": 500000, "move_in_date": "2025-01-01", "is_active": true,
	}), &t1)
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name": "Bob", "phone": "9000000002", "property_id": p2.ID, "rent": 600000, "move_in_date": "2025-01-01", "is_active": true,
	}), &t2)
	requireCreated(t, POSTJSON(t, ts, "/api/tenants", map[string]any{
		"name": "Charlie", "phone": "9000000003", "property_id": p1.ID, "rent": 500000, "move_in_date": "2025-01-01", "is_active": true,
	}), &t3)

	// Offset-only pagination should not fail SQLite syntax.
	offsetOnlyRes := GET(t, ts, "/api/tenants?offset=1")
	var offTenants []database.Tenant
	requireOK(t, offsetOnlyRes, &offTenants)
	if len(offTenants) != 2 {
		t.Fatalf("expected 2 tenants for offset=1, got %d", len(offTenants))
	}

	// Filtered + paginated tenants.
	tenRes := GET(t, ts, "/api/tenants?property_ids="+jsonID(p1.ID)+"&q=a&limit=1&offset=1")
	if tenRes.Header.Get("X-Total-Count") != "2" {
		tenRes.Body.Close()
		t.Fatalf("expected X-Total-Count=2 for filtered tenants, got %q", tenRes.Header.Get("X-Total-Count"))
	}
	var tenPage []database.Tenant
	requireOK(t, tenRes, &tenPage)
	if len(tenPage) != 1 || tenPage[0].Name != "Charlie" {
		t.Fatalf("expected Charlie on page 2, got %+v", tenPage)
	}

	// Filtered + paginated bills.
	var b1, b2, b3 database.Bill
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id": t1.ID, "billing_month": "2025-04", "issue_date": "2025-04-01", "due_date": "2025-04-05", "rent": 500000, "water_mode": "fixed",
	}), &b1)
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id": t2.ID, "billing_month": "2025-04", "issue_date": "2025-04-01", "due_date": futureDateStr(10), "rent": 600000, "water_mode": "fixed",
	}), &b2)
	requireCreated(t, POSTJSON(t, ts, "/api/bills", map[string]any{
		"tenant_id": t3.ID, "billing_month": "2025-04", "issue_date": "2025-04-01", "due_date": "2025-04-05", "rent": 500000, "water_mode": "fixed",
	}), &b3)

	billRes := GET(t, ts, "/api/bills?statuses=OVERDUE,DRAFT&limit=1&offset=2")
	if billRes.Header.Get("X-Total-Count") != "3" {
		billRes.Body.Close()
		t.Fatalf("expected X-Total-Count=3 for OVERDUE,DRAFT bills, got %q", billRes.Header.Get("X-Total-Count"))
	}
	var billPage []database.Bill
	requireOK(t, billRes, &billPage)
	if len(billPage) != 1 {
		t.Fatalf("expected 1 bill on page 3, got %d", len(billPage))
	}

	// Filtered + paginated expenses.
	var e1, e2, e3 database.Expense
	requireCreated(t, POSTJSON(t, ts, "/api/expenses", map[string]any{
		"property_id": p1.ID, "title": "Tap", "category": "Maintenance", "amount": 10000, "expense_date": "2025-04-02",
	}), &e1)
	requireCreated(t, POSTJSON(t, ts, "/api/expenses", map[string]any{
		"property_id": p2.ID, "title": "Water", "category": "Utilities", "amount": 20000, "expense_date": "2025-04-03",
	}), &e2)
	requireCreated(t, POSTJSON(t, ts, "/api/expenses", map[string]any{
		"property_id": p1.ID, "title": "Tax", "category": "Taxes", "amount": 30000, "expense_date": "2025-04-04",
	}), &e3)

	expRes := GET(t, ts, "/api/expenses?property_ids="+jsonID(p1.ID)+"&categories=Maintenance,Taxes&limit=1&offset=1")
	if expRes.Header.Get("X-Total-Count") != "2" {
		expRes.Body.Close()
		t.Fatalf("expected X-Total-Count=2 for filtered expenses, got %q", expRes.Header.Get("X-Total-Count"))
	}
	var expPage []database.Expense
	requireOK(t, expRes, &expPage)
	if len(expPage) != 1 || expPage[0].Title != "Tap" {
		t.Fatalf("expected Tap on expense page 2 (ordered DESC), got %+v", expPage)
	}
}
