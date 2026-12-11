package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"val-shop-bot/internal/config"
	"val-shop-bot/internal/mval"
)

func TestServerShopAndAuthEndpoints(t *testing.T) {
	mvalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":0,"data":{"list":[{"goods_id":"1","goods_name":"紫金狂徒","rmb_price":"1290"}]}}`))
	}))
	defer mvalSrv.Close()

	credPath := filepath.Join(t.TempDir(), "credentials.json")
	if err := config.SaveCredentials(credPath, config.Credentials{
		UserID: "u1",
		TID:    "t1",
	}); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.CredentialsFile = credPath

	client := mval.NewClient()
	client.MVALBase = mvalSrv.URL

	srv := New(cfg, client)
	h := srv.Handler()

	// Health
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Auth status
	req = httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Shop live fetch
	req = httptest.NewRequest(http.MethodGet, "/api/shop", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Cached bool               `json:"cached"`
		Store  mval.StoreResponse `json:"store"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if body.Cached || len(body.Store.Items) != 1 || body.Store.Items[0].GoodsName != "紫金狂徒" {
		t.Fatalf("unexpected shop response: %+v", body)
	}

	// Second call should hit cache
	req = httptest.NewRequest(http.MethodGet, "/api/shop", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal cached response: %v", err)
	}
	if !body.Cached {
		t.Fatalf("expected cached=true on second call")
	}
}
