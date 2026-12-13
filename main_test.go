package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rentbill/internal/api"
	"rentbill/internal/database"
)

func TestEmbeddedStaticServing(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "embed.db")
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("init db: %v", err)
	}
	defer db.Close()

	srv := api.NewServer(db)
	srv.SetStaticFS(getPublicFS())
	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)
	handler := api.SecurityMiddleware(mux, "127.0.0.1", false)

	paths := []struct {
		url      string
		wantCode int
		wantBody string
	}{
		{"/", http.StatusOK, "RentBill"},
		{"/manifest.json", http.StatusOK, "icon-192x192.svg"},
		{"/js/app.js", http.StatusOK, "App"},
		{"/icons/icon-192x192.svg", http.StatusOK, "<svg"},
		{"/kiosk", http.StatusOK, "kiosk-home"},
		{"/js/nonexistent.js", http.StatusNotFound, ""},
	}

	for _, tc := range paths {
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		req.Host = "127.0.0.1:8080"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.wantCode {
			t.Errorf("GET %s: got %d, want %d", tc.url, rec.Code, tc.wantCode)
		}
		if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Errorf("GET %s: body missing %q", tc.url, tc.wantBody)
		}
	}
}
