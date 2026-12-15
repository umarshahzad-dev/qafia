package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewRouterInitializes(t *testing.T) {
	router := newRouter()
	if router == nil {
		t.Fatal("expected non-nil router")
	}

	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200 for /openapi.json, got %d", rec.Code)
	}
}
