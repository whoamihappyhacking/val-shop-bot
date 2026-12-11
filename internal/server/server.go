package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"encoding/json"
	"val-shop-bot/internal/config"
	"val-shop-bot/internal/mval"
	"val-shop-bot/internal/notify"
)

type loginSessionState struct {
	UUID      string    `json:"uuid"`
	Status    string    `json:"status"` // pending, scanned, success, failed
	Error     string    `json:"error,omitempty"`
	QRCodeB64 string    `json:"qrcode_base64,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Server serves the daily store HTTP API and runs scheduled refreshes.
type Server struct {
	cfg      config.Config
	client   *mval.Client
	mu       sync.RWMutex
	creds    config.Credentials
	cached   *mval.StoreResponse
	lastErr  string
	sessions map[string]*loginSessionState
}

// New creates a new Server instance.
func New(cfg config.Config, client *mval.Client) *Server {
	creds, _ := config.LoadCredentials(cfg.CredentialsFile)
	return &Server{
		cfg:      cfg,
		client:   client,
		creds:    creds,
		sessions: make(map[string]*loginSessionState),
	}
}

// Handler returns the HTTP handler for the API server.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/shop", s.handleGetShop)
	mux.HandleFunc("POST /api/shop/refresh", s.handleRefreshShop)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/login/start", s.handleLoginStart)
	mux.HandleFunc("GET /api/auth/login/status", s.handleLoginStatus)
	return mux
}

// StartScheduler runs daily CST refresh tasks and optional interval polling until ctx is cancelled.
func (s *Server) StartScheduler(ctx context.Context) {
	go s.runDailyCSTLoop(ctx)
	if s.cfg.PollIntervalMinutes > 0 {
		go s.runIntervalLoop(ctx, time.Duration(s.cfg.PollIntervalMinutes)*time.Minute)
	}
}

func (s *Server) runIntervalLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scheduledRefresh(ctx)
		}
	}
}

func (s *Server) runDailyCSTLoop(ctx context.Context) {
	if len(s.cfg.RefreshTimesCST) == 0 {
		return
	}
	cst := time.FixedZone("CST", 8*3600)
	lastFired := ""
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			t := now.In(cst)
			hhmm := t.Format("15:04")
			dayKey := t.Format("2006-01-02") + " " + hhmm
			if dayKey == lastFired {
				continue
			}
			for _, target := range s.cfg.RefreshTimesCST {
				if hhmm == target {
					lastFired = dayKey
					s.scheduledRefresh(ctx)
					break
				}
			}
		}
	}
}

func (s *Server) scheduledRefresh(ctx context.Context) {
	resp, err := s.fetchAndCache(ctx)
	if err != nil {
		log.Printf("[scheduler] refresh failed: %v", err)
		if errors.Is(err, mval.ErrAuthInvalid) {
			_ = notify.SendWebhook(ctx, s.cfg.WebhookURL, "掌瓦登录已过期", "请重新扫码登录 val-shop-bot。", nil)
		}
		return
	}
	log.Printf("[scheduler] refreshed %d items", len(resp.Items))
	if s.cfg.WebhookURL != "" {
		body := notify.FormatShopText(resp)
		if err := notify.SendWebhook(ctx, s.cfg.WebhookURL, "无畏契约每日商店", body, resp.Items); err != nil {
			log.Printf("[scheduler] webhook failed: %v", err)
		}
	}
}

func (s *Server) fetchAndCache(ctx context.Context) (*mval.StoreResponse, error) {
	s.mu.RLock()
	creds := s.creds
	s.mu.RUnlock()

	if !creds.Valid() {
		if loaded, err := config.LoadCredentials(s.cfg.CredentialsFile); err == nil && loaded.Valid() {
			creds = loaded
			s.mu.Lock()
			s.creds = loaded
			s.mu.Unlock()
		}
	}

	resp, err := s.client.GetUserStore(ctx, creds)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.lastErr = err.Error()
		return nil, err
	}
	s.cached = resp
	s.lastErr = ""
	return resp, nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleGetShop(w http.ResponseWriter, r *http.Request) {
	forceLive := r.URL.Query().Get("live") == "1" || r.URL.Query().Get("live") == "true"

	s.mu.RLock()
	cached := s.cached
	s.mu.RUnlock()

	if cached != nil && !forceLive {
		writeJSON(w, http.StatusOK, map[string]any{
			"cached": true,
			"store":  cached,
		})
		return
	}

	resp, err := s.fetchAndCache(r.Context())
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, mval.ErrAuthInvalid) {
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, map[string]any{
			"error":        err.Error(),
			"auth_invalid": errors.Is(err, mval.ErrAuthInvalid),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cached": false,
		"store":  resp,
	})
}

func (s *Server) handleRefreshShop(w http.ResponseWriter, r *http.Request) {
	resp, err := s.fetchAndCache(r.Context())
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, mval.ErrAuthInvalid) {
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, map[string]any{
			"error":        err.Error(),
			"auth_invalid": errors.Is(err, mval.ErrAuthInvalid),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cached": false,
		"store":  resp,
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	creds := s.creds
	lastErr := s.lastErr
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"logged_in":  creds.Valid(),
		"user_id":    creds.UserID,
		"login_type": creds.LoginType,
		"updated_at": creds.UpdatedAt,
		"last_error": lastErr,
	})
}

func (s *Server) handleLoginStart(w http.ResponseWriter, r *http.Request) {
	ticket, err := s.client.GetSDKTicket(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	qr, err := s.client.CreateWeChatQR(r.Context(), ticket)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}

	sess := &loginSessionState{
		UUID:      qr.UUID,
		Status:    "pending",
		QRCodeB64: qr.QRCodeB64,
		CreatedAt: time.Now(),
	}
	s.mu.Lock()
	s.sessions[qr.UUID] = sess
	s.mu.Unlock()

	go s.pollLoginSession(qr.UUID)

	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":    qr.UUID,
		"qrcode_base64": qr.QRCodeB64,
	})
}

func (s *Server) pollLoginSession(uuid string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var lastCode *int
	for i := 0; i < 40; i++ {
		select {
		case <-ctx.Done():
			s.setSessionError(uuid, "qr login timeout")
			return
		case <-time.After(2 * time.Second):
		}

		res, err := s.client.PollWeChatQR(ctx, uuid, lastCode)
		if err != nil {
			s.setSessionError(uuid, err.Error())
			return
		}
		code := res.ErrCode
		lastCode = &code

		switch {
		case (res.ErrCode == 0 || res.ErrCode == 405) && res.WXCode != "":
			creds, err := s.client.LoginByWeChat(ctx, res.WXCode)
			if err != nil {
				s.setSessionError(uuid, err.Error())
				return
			}
			if err := config.SaveCredentials(s.cfg.CredentialsFile, creds); err != nil {
				s.setSessionError(uuid, fmt.Sprintf("save credentials: %v", err))
				return
			}
			s.mu.Lock()
			s.creds = creds
			s.lastErr = ""
			if st, ok := s.sessions[uuid]; ok {
				st.Status = "success"
				st.QRCodeB64 = ""
			}
			s.mu.Unlock()
			return
		case res.ErrCode == 404:
			s.mu.Lock()
			if st, ok := s.sessions[uuid]; ok {
				st.Status = "scanned"
			}
			s.mu.Unlock()
		case res.ErrCode == 408:
			continue
		default:
			s.setSessionError(uuid, fmt.Sprintf("unexpected wx_errcode=%d", res.ErrCode))
			return
		}
	}
	s.setSessionError(uuid, "qr login expired")
}

func (s *Server) setSessionError(uuid, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.sessions[uuid]; ok {
		st.Status = "failed"
		st.Error = errMsg
	}
}

func (s *Server) handleLoginStatus(w http.ResponseWriter, r *http.Request) {
	uuid := r.URL.Query().Get("session_id")
	if uuid == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing session_id"})
		return
	}
	s.mu.RLock()
	st, ok := s.sessions[uuid]
	s.mu.RUnlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "session not found"})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
