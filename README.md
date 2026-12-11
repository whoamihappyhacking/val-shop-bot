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

## 本地大模型开发实践

本项目完全可以使用**本地部署大模型**独立完成。作者在**懒猫微服雷神索尔 T5000（LazyCat MicroServer Thor T5000）**上部署 **千问 35B-A3B（Qwen 35B-A3B，未量化版本）**，跑出了高达 **277 token/s 的 Decode 速度** 与 **超 6000 token/s 的 Prefill 速度**，仅用 **30 分钟**便完成了全部关键 API 分析与项目工程实现。
