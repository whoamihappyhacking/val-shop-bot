package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"val-shop-bot/internal/mval"
)

// FormatShopText formats the daily store items into a human-readable summary.
func FormatShopText(resp *mval.StoreResponse) string {
	if resp == nil || len(resp.Items) == 0 {
		return "今日每日商店暂无商品数据。"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "无畏契约每日商店 (%s)\n", resp.FetchedAt.In(cstZone()).Format("2006-01-02 15:04:05"))
	for i, item := range resp.Items {
		price := item.RMBPrice
		if price == "" {
			price = item.OriginPrice
		}
		if price == "" {
			price = "未知价格"
		}
		fmt.Fprintf(&sb, "%d. %s - %s\n", i+1, item.GoodsName, price)
	}
	return strings.TrimRight(sb.String(), "\n")
}

// SendWebhook posts a JSON notification payload to the configured webhook URL.
func SendWebhook(ctx context.Context, webhookURL, title, body string, items []mval.StoreItem) error {
	if strings.TrimSpace(webhookURL) == "" {
		return nil
	}
	payload := map[string]any{
		"title":   title,
		"message": body,
		"text":    title + "\n" + body,
		"items":   items,
		"time":    time.Now().Format(time.RFC3339),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func cstZone() *time.Location {
	return time.FixedZone("CST", 8*3600)
}
