package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"rentbill/internal/api"
	"rentbill/internal/database"
)

// setupTestServer creates a temp-file SQLite DB, registers all routes,
// and returns an httptest.Server plus the *database.DB for assertions.
func setupTestServer(t *testing.T) (*httptest.Server, *database.DB) {
	t.Helper()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init test DB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := api.NewServer(db)
	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)

	// SecurityMiddleware with localhost allowed.
	handler := api.SecurityMiddleware(mux, "127.0.0.1", false)

	return httptest.NewServer(handler), db
}

// requireOK asserts status 200 and decodes JSON body into v.
func requireOK(t *testing.T, res *http.Response, v interface{}) {
	t.Helper()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 200, got %d: %s", res.StatusCode, string(body))
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
}

// requireCreated asserts status 201 and decodes JSON body into v.
func requireCreated(t *testing.T, res *http.Response, v interface{}) {
	t.Helper()
	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("expected 201, got %d: %s", res.StatusCode, string(body))
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
}

// POSTJSON sends a POST with JSON body and returns the response.
func POSTJSON(t *testing.T, server *httptest.Server, path string, body interface{}) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	res, err := server.Client().Post(server.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	return res
}

// GET sends a GET request and returns the response.
func GET(t *testing.T, server *httptest.Server, path string) *http.Response {
	t.Helper()
	res, err := server.Client().Get(server.URL + path)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return res
}

// DELETE sends a DELETE request and returns the response.
func DELETE(t *testing.T, server *httptest.Server, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, server.URL+path, nil)
	if err != nil {
		t.Fatalf("delete request: %v", err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	return res
}
