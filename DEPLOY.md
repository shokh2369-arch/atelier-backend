# ATELIER backend — deploy notes

Go 1.25, chi router, Turso (libSQL) in production / SQLite locally.

## Render (render.yaml included)
    build:  go build -tags netgo -ldflags '-s -w' -o bin/server ./cmd/server
    start:  ./bin/server
    health: /health

## Environment
| Variable | Notes |
|---|---|
| ADMIN_PASSWORD | Admin panel password |
| JWT_SECRET | Signing key for user/admin tokens |
| CORS_ORIGIN | Comma-separated frontend origins (localhost + Vercel defaults are always added) |
| TURSO_DATABASE_URL / TURSO_AUTH_TOKEN | Production DB (falls back to local SQLite at DATABASE_PATH) |
| TELEGRAM_BOT_TOKEN / TELEGRAM_BOT_USERNAME | Bot login, alerts, customer notifications |
| TELEGRAM_ADMIN_ID | Admin Telegram id(s), comma-separated (send /whoami to the bot to find one) |
| TELEGRAM_WEBHOOK_SECRET | Optional; webhook secret token (derived from the bot token if empty) |
| PUBLIC_URL | Public API URL for the Telegram webhook (Render sets RENDER_EXTERNAL_URL) |
| FRONTEND_URL | Used for links inside Telegram messages (…/orders, …/account) |
| CLOUDINARY_* | Image uploads (falls back to local ./uploads) |

## What this build adds
- Admin: GET /api/admin/orders (status/q/limit/offset), GET /api/admin/orders/{id},
  PATCH /api/admin/orders/{id}/status, GET /api/admin/stats
- Admin bot: /pending, /orders, /order <id>, /stats, /help, /whoami; new-order cards with
  status buttons that stay usable through the whole flow; multiple admins; command menu
- Webhook verified with Telegram's secret token (forged updates rejected)
- Customer Telegram messages on new order and on every status change; /buyurtmalarim
- POST /api/orders re-prices lines from the catalog and validates address/quantity/stock
- orders.updated_at column (added automatically on first start — safe on existing DBs)
- Tolerant GET /api/products/{id} for shared links; products list default cap 1000
- Fix: user order list no longer deadlocks on single-connection SQLite
