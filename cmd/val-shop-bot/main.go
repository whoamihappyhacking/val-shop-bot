package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"val-shop-bot/internal/config"
	"val-shop-bot/internal/mval"
	"val-shop-bot/internal/notify"
	"val-shop-bot/internal/qrterm"
	"val-shop-bot/internal/server"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	subcmd := os.Args[1]
	switch subcmd {
	case "login":
		runLogin(os.Args[2:])
	case "shop":
		runShop(os.Args[2:])
	case "serve":
		runServe(os.Args[2:])
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", subcmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`val-shop-bot - 掌瓦《无畏契约》国服每日商店 Go CLI & API 服务

用法:
  val-shop-bot login [-config config.json] [-qr qrcode.png]   微信扫码登录并保存凭证
  val-shop-bot shop  [-config config.json] [-json]            查询今日每日商店
  val-shop-bot serve [-config config.json] [-listen :8080]    启动每日商店 HTTP API 与定时刷新服务`)
}

func runLogin(args []string) {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	cfgPath := fs.String("config", "config.json", "配置文件路径")
	qrOut := fs.String("qr", "qrcode.png", "二维码图片保存路径")
	_ = fs.Parse(args)

	cfg, err := config.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	client := mval.NewClient()
	fmt.Println("[1/4] 正在获取微信登录 sdk_ticket...")
	ticket, err := client.GetSDKTicket(ctx)
	if err != nil {
		log.Fatalf("获取 sdk_ticket 失败: %v", err)
	}

	fmt.Println("[2/4] 正在生成微信登录二维码...")
	qr, err := client.CreateWeChatQR(ctx, ticket)
	if err != nil {
		log.Fatalf("获取二维码失败: %v", err)
	}

	if *qrOut != "" {
		if err := os.WriteFile(*qrOut, qr.QRCodeBytes, 0600); err != nil {
			log.Printf("保存二维码图片失败: %v", err)
		} else {
			fmt.Printf("二维码已保存至: %s\n", *qrOut)
		}
	}

	if asciiQR, err := qrterm.RenderImage(qr.QRCodeBytes); err == nil && asciiQR != "" {
		fmt.Println("\n请使用微信扫描下方二维码登录：")
		fmt.Print(asciiQR)
	} else {
		fmt.Printf("请打开 %s 使用微信扫码登录。\n", *qrOut)
	}

	fmt.Println("[3/4] 等待微信扫码确认（约 60 秒内有效）...")
	var lastCode *int
	var wxCode string
	scannedNotified := false
	for i := 0; i < 40; i++ {
		select {
		case <-ctx.Done():
			log.Fatal("已取消登录")
		case <-time.After(2 * time.Second):
		}

		res, err := client.PollWeChatQR(ctx, qr.UUID, lastCode)
		if err != nil {
			log.Fatalf("轮询扫码状态失败: %v", err)
		}
		code := res.ErrCode
		lastCode = &code

		switch {
		case (res.ErrCode == 0 || res.ErrCode == 405) && res.WXCode != "":
			wxCode = res.WXCode
		case res.ErrCode == 404:
			if !scannedNotified {
				fmt.Println("已扫码，请在手机微信上点击“确认登录”...")
				scannedNotified = true
			}
			continue
		case res.ErrCode == 408:
			continue
		default:
			log.Fatalf("扫码失败或已取消 (wx_errcode=%d)", res.ErrCode)
		}
		if wxCode != "" {
			break
		}
	}
	if wxCode == "" {
		log.Fatal("扫码超时，请重新执行 login")
	}

	fmt.Println("[4/4] 正在换取掌瓦登录凭证...")
	creds, err := client.LoginByWeChat(ctx, wxCode)
	if err != nil {
		log.Fatalf("换取掌瓦凭证失败: %v", err)
	}
	if err := config.SaveCredentials(cfg.CredentialsFile, creds); err != nil {
		log.Fatalf("保存凭证失败: %v", err)
	}
	fmt.Printf("登录成功！user_id=%s，凭证已保存至 %s\n", creds.UserID, cfg.CredentialsFile)
}

func runShop(args []string) {
	fs := flag.NewFlagSet("shop", flag.ExitOnError)
	cfgPath := fs.String("config", "config.json", "配置文件路径")
	asJSON := fs.Bool("json", false, "以 JSON 格式输出")
	_ = fs.Parse(args)

	cfg, err := config.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	creds, err := config.LoadCredentials(cfg.CredentialsFile)
	if err != nil {
		log.Fatalf("读取凭证失败 (%s): %v，请先执行 `val-shop-bot login`", cfg.CredentialsFile, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client := mval.NewClient()
	resp, err := client.GetUserStore(ctx, creds)
	if err != nil {
		if errors.Is(err, mval.ErrAuthInvalid) {
			log.Fatalf("登录凭证已过期，请重新执行 `val-shop-bot login`: %v", err)
		}
		log.Fatalf("获取每日商店失败: %v", err)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(resp)
		return
	}

	fmt.Println(notify.FormatShopText(resp))
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfgPath := fs.String("config", "config.json", "配置文件路径")
	listen := fs.String("listen", "", "覆盖配置中的监听地址，例如 :8080")
	_ = fs.Parse(args)

	cfg, err := config.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if *listen != "" {
		cfg.ListenAddr = *listen
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	srv := server.New(cfg, mval.NewClient())
	srv.StartScheduler(ctx)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelShutdown()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	log.Printf("val-shop-bot HTTP API 服务已启动，监听 %s", cfg.ListenAddr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP 服务异常退出: %v", err)
	}
}
