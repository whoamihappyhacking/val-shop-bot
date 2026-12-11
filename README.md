# val-shop-bot

极简《无畏契约》国服（掌瓦）每日商店 Go CLI 与 HTTP API 服务。无需 Root 手机，不依赖浏览器自动化，纯 HTTP 微信扫码一次即可随时查询每日刷新的 4 件武器皮肤。

## 快速使用

### 1. 编译

```bash
go build -o val-shop-bot ./cmd/val-shop-bot
```

### 2. 微信扫码登录（仅需一次）

```bash
./val-shop-bot login
```

终端会直接渲染微信登录二维码（同时保存 `qrcode.png`），微信扫码确认后凭证会自动保存到本地 `credentials.json`。

### 3. 查询今日每日商店

```bash
./val-shop-bot shop
# 输出 JSON：
./val-shop-bot shop -json
```

### 4. 启动 HTTP API 与定时刷新（可选）

```bash
cp config.example.json config.json
./val-shop-bot serve -config config.json
```

常用接口：
- `GET /api/shop`：获取每日商店（`?live=1` 强制实时拉取）
- `POST /api/shop/refresh`：强制刷新缓存
- `GET /api/auth/status`：查看当前登录凭证状态
- `POST /api/auth/login/start` & `GET /api/auth/login/status?session_id=...`：通过 HTTP 发起并轮询微信扫码登录

---

## 本地大模型开发实践：懒猫微服 雷神索尔 T5000

本项目完全可以使用**本地部署大模型**独立完成，无需依赖云端 API。

<p align="center">
  <a href="https://lazycat.cloud/" target="_blank">
    <img src="https://dl.lazycat.cloud/official_site/assets/cn/imgs/home_page/ai_pod/screen1/mobile/mobile1.webp" width="420" alt="懒猫微服 雷神索尔 T5000（AI 算力舱）" />
  </a>
</p>

<p align="center">
  <b>懒猫微服 雷神索尔 T5000（LazyCat AI 算力舱）</b> · <a href="https://lazycat.cloud/">官方网站 lazycat.cloud</a>
</p>

| 项 | 实测表现 |
| --- | --- |
| **硬件平台** | 懒猫微服 雷神索尔 T5000（NVIDIA Jetson Thor T5000 / 128GB 统一显存 / 2070T FP4 算力） |
| **本地模型** | 千问 35B-A3B（Qwen 35B-A3B，**未量化版本**） |
| **Decode 速度** | 高达 **277 token/s** |
| **Prefill 速度** | 超过 **6000 token/s** |
| **开发耗时** | **30 分钟**内完成所有关键 API 逆向梳理与 Go 项目全量实现 |
