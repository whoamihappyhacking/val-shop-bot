package mval

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"val-shop-bot/internal/config"
)

func TestGetUserStore_ObjectAndArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/go/mlol_store/agame/user_store" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if !strings.Contains(r.Header.Get("Cookie"), "userId=u123") || !strings.Contains(r.Header.Get("Cookie"), "tid=t456") {
			t.Fatalf("missing credentials in cookie: %s", r.Header.Get("Cookie"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"result": 0,
			"msg": "success",
			"data": [{
				"list": [
					{"goods_id": "g1", "goods_name": "掠夺印象 狂徒", "rmb_price": "1290点券", "goods_pic": "https://img/1.png", "bg_image": "https://img/bg.png"},
					{"goods_id": "g2", "goods_name": "盖亚的复仇 狂徒", "rmb_price": "1290点券", "goods_pic": "https://img/2.png", "bg_image": "https://img/bg.png"}
				]
			}]
		}`))
	}))
	defer srv.Close()

	c := NewClient()
	c.MVALBase = srv.URL

	resp, err := c.GetUserStore(context.Background(), config.Credentials{
		UserID: "u123",
		TID:    "t456",
	})
	if err != nil {
		t.Fatalf("GetUserStore failed: %v", err)
	}
	if len(resp.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(resp.Items))
	}
	if resp.Items[0].GoodsName != "掠夺印象 狂徒" {
		t.Fatalf("unexpected item[0] name: %s", resp.Items[0].GoodsName)
	}
}

func TestGetUserStore_AuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result": 1001, "errMsg": "auth web ticket fail"}`))
	}))
	defer srv.Close()

	c := NewClient()
	c.MVALBase = srv.URL

	_, err := c.GetUserStore(context.Background(), config.Credentials{UserID: "u1", TID: "t1"})
	if !errors.Is(err, ErrAuthInvalid) {
		t.Fatalf("expected ErrAuthInvalid, got %v", err)
	}
}

func TestWeChatQRFlow(t *testing.T) {
	pngStub := base64.StdEncoding.EncodeToString([]byte("fake-png-bytes"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/go/auth/get_sdk_ticket":
			_, _ = w.Write([]byte(`{"result":0,"data":{"ticket":"sdk_t_123"}}`))
		case "/connect/sdk/qrconnect":
			_, _ = w.Write([]byte(`{"errcode":0,"uuid":"uuid_abc","qrcode":{"qrcodebase64":"data:image/png;base64,` + pngStub + `"}}`))
		case "/connect/l/qrconnect":
			_, _ = w.Write([]byte(`window.wx_errcode=405;window.wx_code='wxcode_xyz';`))
		case "/go/auth/login_by_wechat":
			_, _ = w.Write([]byte(`{"result":0,"data":{"login_info":{"result":0,"user_id":"uid_999","wt":"wt_888","openid":"op_1","access_token":"at_2"}}}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClient()
	c.MVALBase = srv.URL
	c.WeChatOpenBase = srv.URL
	c.WeChatLongBase = srv.URL

	ctx := context.Background()
	ticket, err := c.GetSDKTicket(ctx)
	if err != nil || ticket != "sdk_t_123" {
		t.Fatalf("GetSDKTicket failed: %v, %q", err, ticket)
	}

	qr, err := c.CreateWeChatQR(ctx, ticket)
	if err != nil || qr.UUID != "uuid_abc" || string(qr.QRCodeBytes) != "fake-png-bytes" {
		t.Fatalf("CreateWeChatQR failed: %v, %+v", err, qr)
	}

	poll, err := c.PollWeChatQR(ctx, qr.UUID, nil)
	if err != nil || poll.ErrCode != 405 || poll.WXCode != "wxcode_xyz" {
		t.Fatalf("PollWeChatQR failed: %v, %+v", err, poll)
	}

	creds, err := c.LoginByWeChat(ctx, poll.WXCode)
	if err != nil || creds.UserID != "uid_999" || creds.TID != "wt_888" {
		t.Fatalf("LoginByWeChat failed: %v, %+v", err, creds)
	}
}
