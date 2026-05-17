package pricer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMFAPIClient_LatestNAV(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/mf/120503/latest") {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"meta":{"scheme_name":"Axis Bluechip"},"data":[{"date":"15-05-2026","nav":"50.1234"}],"status":"SUCCESS"}`))
	}))
	defer srv.Close()

	c := NewMFAPIClient(srv.URL)
	pricePaise, when, err := c.LatestNAV(context.Background(), "120503")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if pricePaise != 5012 {
		t.Errorf("price = %d, want 5012 (50.12 rounded down to paise)", pricePaise)
	}
	if when.Year() != 2026 || when.Month() != 5 || when.Day() != 15 {
		t.Errorf("date = %v, want 15-May-2026", when)
	}
}

func TestMFAPIClient_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"FAIL","data":[]}`))
	}))
	defer srv.Close()

	c := NewMFAPIClient(srv.URL)
	_, _, err := c.LatestNAV(context.Background(), "999999")
	if err == nil {
		t.Error("expected error for empty data")
	}
}

func TestMFAPIClient_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := NewMFAPIClient(srv.URL)
	_, _, err := c.LatestNAV(context.Background(), "120503")
	if err == nil {
		t.Error("expected HTTP error")
	}
}
