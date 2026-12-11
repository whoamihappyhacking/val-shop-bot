package mval

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"val-shop-bot/internal/config"
)

const (
	DefaultMVALBase       = "https://app.mval.qq.com"
	DefaultWeChatOpenBase = "https://open.weixin.qq.com"
	DefaultWeChatLongBase = "https://long.open.weixin.qq.com"

	WeChatAppID = "wxcbb49f1f39656c2a"
	MCode       = "69028af6dca2c107f4f58290100011b1a303"
	StoreUA     = "mval/2.3.0.10050 Channel/5 Manufacturer/Xiaomi  Mozilla/5.0 (Linux; Android 14; 23078RKD5C Build/UP1A.230905.011; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/140.0.7339.207 Mobile Safari/537.36"
	LoginUA     = "mval/2.6.0.10062 Channel/3 Manufacturer/Redmi  Mozilla/5.0 (Linux; Android 12; 22041216C Build/V417IR; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/110.0.5481.154 Mobile Safari/537.36"
)

// ErrAuthInvalid indicates expired or rejected mval session credentials.
var ErrAuthInvalid = errors.New("mval auth invalid or expired")

var (
	reWXErrCode = regexp.MustCompile(`wx_errcode=(\d+)`)
	reWXCode    = regexp.MustCompile(`wx_code='([^']*)'`)
)

// Client interacts with Tencent's mval API and WeChat QR login endpoints.
type Client struct {
	HTTP           *http.Client
	MVALBase       string
	WeChatOpenBase string
	WeChatLongBase string
}

// NewClient constructs a Client with default endpoints and timeout.
func NewClient() *Client {
	return &Client{
		HTTP:           &http.Client{Timeout: 20 * time.Second},
		MVALBase:       DefaultMVALBase,
		WeChatOpenBase: DefaultWeChatOpenBase,
		WeChatLongBase: DefaultWeChatLongBase,
	}
}

// QRSession holds the generated WeChat QR code and polling UUID.
type QRSession struct {
	UUID        string
	QRCodeBytes []byte
	QRCodeB64   string
}

// PollResult represents a single WeChat QR poll response.
type PollResult struct {
	ErrCode int    `json:"wx_errcode"`
	WXCode  string `json:"wx_code"`
}

// StoreItem represents one item in the daily store response.
type StoreItem struct {
	GoodsID       any    `json:"goods_id"`
	GoodsName     string `json:"goods_name"`
	RMBPrice      string `json:"rmb_price"`
	OriginPrice   string `json:"origin_price,omitempty"`
	GoodsPic      string `json:"goods_pic"`
	BGImage       string `json:"bg_image"`
	ItemType      string `json:"item_type,omitempty"`
	QualityName   string `json:"quality_name,omitempty"`
	RemainSeconds int64  `json:"remain_seconds,omitempty"`
}

// StoreResponse represents the parsed daily store payload.
type StoreResponse struct {
	Items     []StoreItem     `json:"items"`
	FetchedAt time.Time       `json:"fetched_at"`
	RawData   json.RawMessage `json:"raw_data,omitempty"`
}

// GetSDKTicket requests a WeChat SDK ticket from mval.
func (c *Client) GetSDKTicket(ctx context.Context) (string, error) {
	payload := map[string]any{
		"clienttype": 9,
		"config_params": map[string]any{
			"client_dev_name": "22041216C",
			"lang_type":       0,
		},
		"mappid":           10200,
		"mcode":            MCode,
		"sdk_appid":        WeChatAppID,
		"source_game_zone": "agame",
		"game_zone":        "agame",
	}

	var resp struct {
		Result int    `json:"result"`
		Msg    string `json:"msg"`
		ErrMsg string `json:"errMsg"`
		Data   struct {
			Ticket string `json:"ticket"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, c.MVALBase+"/go/auth/get_sdk_ticket", map[string]string{
		"User-Agent":   LoginUA,
		"Content-Type": "application/json",
	}, payload, &resp); err != nil {
		return "", err
	}
	if resp.Result != 0 || resp.Data.Ticket == "" {
		return "", fmt.Errorf("get_sdk_ticket failed (result=%d, msg=%s %s)", resp.Result, resp.Msg, resp.ErrMsg)
	}
	return resp.Data.Ticket, nil
}

// CreateWeChatQR fetches a WeChat login QR code using the mval SDK ticket.
func (c *Client) CreateWeChatQR(ctx context.Context, sdkTicket string) (*QRSession, error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := randomNonce(6)
	rawSig := fmt.Sprintf("appid=%s&noncestr=%s&sdk_ticket=%s&timestamp=%s", WeChatAppID, nonce, sdkTicket, ts)
	sum := sha1.Sum([]byte(rawSig))
	sig := hex.EncodeToString(sum[:])

	q := url.Values{}
	q.Set("f", "json")
	q.Set("appid", WeChatAppID)
	q.Set("noncestr", nonce)
	q.Set("timestamp", ts)
	q.Set("scope", "snsapi_userinfo")
	q.Set("signature", sig)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.WeChatOpenBase+"/connect/sdk/qrconnect?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", LoginUA)
	req.Header.Set("Accept", "*/*")

	httpResp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, err
	}

	var qrResp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		UUID    string `json:"uuid"`
		QRCode  struct {
			Base64 string `json:"qrcodebase64"`
		} `json:"qrcode"`
	}
	if err := json.Unmarshal(body, &qrResp); err != nil {
		return nil, fmt.Errorf("parse qrconnect response: %w", err)
	}
	if qrResp.ErrCode != 0 || qrResp.UUID == "" || qrResp.QRCode.Base64 == "" {
		return nil, fmt.Errorf("qrconnect error (errcode=%d, errmsg=%s)", qrResp.ErrCode, qrResp.ErrMsg)
	}

	b64 := qrResp.QRCode.Base64
	if idx := strings.Index(b64, ","); idx >= 0 {
		b64 = b64[idx+1:]
	}
	imgBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("decode qrcode base64: %w", err)
	}

	return &QRSession{
		UUID:        qrResp.UUID,
		QRCodeBytes: imgBytes,
		QRCodeB64:   b64,
	}, nil
}

// PollWeChatQR checks the current scan/confirm state of a WeChat QR session.
func (c *Client) PollWeChatQR(ctx context.Context, uuid string, lastCode *int) (PollResult, error) {
	pollURL := fmt.Sprintf("%s/connect/l/qrconnect?f=json&uuid=%s", c.WeChatLongBase, url.QueryEscape(uuid))
	if lastCode != nil {
		pollURL += fmt.Sprintf("&last=%d", *lastCode)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
	if err != nil {
		return PollResult{}, err
	}
	req.Header.Set("User-Agent", LoginUA)
	req.Header.Set("Accept", "*/*")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return PollResult{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return PollResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return PollResult{}, fmt.Errorf("poll qrconnect HTTP %d", resp.StatusCode)
	}

	text := string(body)
	var out PollResult
	if err := json.Unmarshal(body, &out); err == nil && (out.ErrCode != 0 || out.WXCode != "" || strings.Contains(text, "wx_errcode")) {
		return out, nil
	}

	if strings.Contains(text, "window.wx_errcode") {
		out.ErrCode = 408
		if m := reWXErrCode.FindStringSubmatch(text); len(m) == 2 {
			if v, err := strconv.Atoi(m[1]); err == nil {
				out.ErrCode = v
			}
		}
		if m := reWXCode.FindStringSubmatch(text); len(m) == 2 {
			out.WXCode = m[1]
		}
		return out, nil
	}

	return PollResult{}, fmt.Errorf("unexpected qrconnect poll response: %s", truncate(text, 200))
}

// LoginByWeChat exchanges a confirmed wx_code for mval user credentials.
func (c *Client) LoginByWeChat(ctx context.Context, wxCode string) (config.Credentials, error) {
	payload := map[string]any{
		"clienttype": 9,
		"config_params": map[string]any{
			"client_dev_name": "22041216C",
			"lang_type":       0,
		},
		"login_info": map[string]any{
			"appid":            WeChatAppID,
			"check_third_type": 1,
			"code":             wxCode,
			"wx_info_type":     1,
		},
		"mappid":           10200,
		"mcode":            MCode,
		"source_game_zone": "agame",
		"game_zone":        "agame",
	}

	headers := map[string]string{
		"User-Agent":   LoginUA,
		"Content-Type": "application/json",
		"Cookie":       "clientType=9; openid=null; access_token=null;",
	}

	var resp struct {
		Result int    `json:"result"`
		Msg    string `json:"msg"`
		ErrMsg string `json:"errMsg"`
		Data   struct {
			LoginInfo struct {
				Result      int    `json:"result"`
				UserID      string `json:"user_id"`
				WT          string `json:"wt"`
				OpenID      string `json:"openid"`
				AccessToken string `json:"access_token"`
			} `json:"login_info"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, c.MVALBase+"/go/auth/login_by_wechat", headers, payload, &resp); err != nil {
		return config.Credentials{}, err
	}

	info := resp.Data.LoginInfo
	if resp.Result != 0 || info.Result != 0 || info.UserID == "" || info.WT == "" {
		return config.Credentials{}, fmt.Errorf("login_by_wechat failed (result=%d, login_result=%d, msg=%s %s)",
			resp.Result, info.Result, resp.Msg, resp.ErrMsg)
	}

	return config.Credentials{
		UserID:      info.UserID,
		TID:         info.WT,
		OpenID:      info.OpenID,
		AccessToken: info.AccessToken,
		LoginType:   "wechat",
		UpdatedAt:   time.Now(),
	}, nil
}

// GetUserStore queries the user's daily Valorant store.
func (c *Client) GetUserStore(ctx context.Context, creds config.Credentials) (*StoreResponse, error) {
	if !creds.Valid() {
		return nil, fmt.Errorf("%w: missing user_id or tid", ErrAuthInvalid)
	}

	headers := buildStoreHeaders(creds)
	payload := map[string]any{
		"_t": time.Now().Unix(),
	}

	var rawResp struct {
		Result int             `json:"result"`
		Msg    string          `json:"msg"`
		ErrMsg string          `json:"errMsg"`
		Data   json.RawMessage `json:"data"`
	}
	if err := c.postJSON(ctx, c.MVALBase+"/go/mlol_store/agame/user_store", headers, payload, &rawResp); err != nil {
		return nil, err
	}

	if rawResp.Result != 0 {
		msg := rawResp.ErrMsg
		if msg == "" {
			msg = rawResp.Msg
		}
		if isAuthInvalid(rawResp.Result, msg) {
			return nil, fmt.Errorf("%w: %s (code=%d)", ErrAuthInvalid, msg, rawResp.Result)
		}
		return nil, fmt.Errorf("user_store error (code=%d): %s", rawResp.Result, msg)
	}

	items, err := extractStoreItems(rawResp.Data)
	if err != nil {
		return nil, err
	}

	return &StoreResponse{
		Items:     items,
		FetchedAt: time.Now(),
		RawData:   rawResp.Data,
	}, nil
}

func extractStoreItems(data json.RawMessage) ([]StoreItem, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []StoreItem{}, nil
	}

	if trimmed[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, fmt.Errorf("parse store data array: %w", err)
		}
		if len(arr) == 0 {
			return []StoreItem{}, nil
		}
		trimmed = bytes.TrimSpace(arr[0])
	}

	var obj struct {
		List []StoreItem `json:"list"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, fmt.Errorf("parse store data object: %w", err)
	}
	if obj.List == nil {
		return []StoreItem{}, nil
	}
	return obj.List, nil
}

func buildStoreHeaders(creds config.Credentials) map[string]string {
	openid := creds.OpenID
	if openid == "" {
		openid = "null"
	}
	accessToken := creds.AccessToken
	if accessToken == "" {
		accessToken = "null"
	}
	cookie := fmt.Sprintf(
		"clientType=9; uin=o0; appid=102061775; acctype=qc; openid=%s; access_token=%s; userId=%s; accountType=5; tid=%s",
		openid, accessToken, creds.UserID, creds.TID,
	)

	return map[string]string{
		"Accept":                       "*/*",
		"Upload-Draft-Interop-Version": "5",
		"Accept-Language":              "zh-CN,zh;q=0.9",
		"Content-Type":                 "application/json",
		"User-Agent":                   StoreUA,
		"Connection":                   "keep-alive",
		"Upload-Complete":              "?1",
		"GH-HEADER":                    "1-2-105-160-0",
		"Cache-Control":                "no-cache",
		"Pragma":                       "no-cache",
		"Cookie":                       cookie,
	}
}

func isAuthInvalid(code int, msg string) bool {
	if code == 1001 || code == 1003 || code == 999999 {
		return true
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "ticket expire") ||
		strings.Contains(lower, "auth web ticket fail") ||
		strings.Contains(lower, "ticket")
}

func (c *Client) postJSON(ctx context.Context, targetURL string, headers map[string]string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, targetURL, truncate(string(body), 300))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode JSON from %s: %w (body=%s)", targetURL, err, truncate(string(body), 300))
	}
	return nil
}

func randomNonce(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	return string(b)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
