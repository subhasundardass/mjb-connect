# OpenWA Gateway Integration

MJB Connect uses the upstream OpenWA gateway as a separate service. The Go API does not run WhatsApp Web or manage browser sessions itself; it calls the gateway REST API.

## Deploy the gateway

Follow [the MJB Connect deployment guide](../../deployments/openwa/README.md). It runs the upstream OpenWA Docker image with persistent local data and binds the gateway to host loopback only.

Upstream project and documentation:

- https://github.com/rmyndharis/OpenWA
- https://docs.open-wa.org/getting-started/installation
- https://docs.open-wa.org/getting-started/first-session
- https://docs.open-wa.org/guides/webhooks

## Configure MJB Connect

Set these variables in `apps/api/.env`:

```env
OPENWA_BASE_URL=http://127.0.0.1:2785
OPENWA_API_KEY=<operator-api-key>
OPENWA_WEBHOOK_URL=https://<your-public-api-domain>/webhooks/openwa
OPENWA_WEBHOOK_SECRET=<random-secret-at-least-32-characters>
```

- `OPENWA_BASE_URL` is the gateway origin, without the `/api` suffix. Use `127.0.0.1:2785` when the Go API runs directly on the host.
- `OPENWA_API_KEY` is an OpenWA operator-level key. Keep it only in the API environment.
- `OPENWA_WEBHOOK_URL` must be publicly reachable over HTTPS and routed by Nginx to the Go API. OpenWA blocks private and loopback webhook destinations by default.
- `OPENWA_WEBHOOK_SECRET` is shared with OpenWA when the API registers its webhook. Use at least 32 random characters.

The three connection variables (base URL, API key, webhook URL) must be configured together. The webhook secret can be configured independently for local simulator tests, but is required when the real OpenWA connection is enabled. Never commit real values.

## API endpoints

All account endpoints require the existing MJB Connect session and permissions.

| Method | Endpoint | Permission | Purpose |
| --- | --- | --- | --- |
| POST | `/accounts/{id}/connect` | `accounts.manage` | Create/reuse OpenWA session, register webhook, start session |
| GET | `/accounts/{id}/qr` | `accounts.manage` | Get the current QR response from OpenWA |
| GET | `/accounts/{id}/connection` | `accounts.read` | Read live session status from OpenWA |
| POST | `/accounts/{id}/disconnect` | `accounts.manage` | Stop the OpenWA session |

The API stores OpenWA session and webhook IDs internally. They are not included in normal account responses.

OpenWA sends signed lifecycle and inbound-message webhooks to `POST /webhooks/openwa`. The API verifies the HMAC-SHA256 signature against the raw request body before processing events.

## Local testing

A simulator test exercises the Go webhook handler only. A real integration test additionally requires a running OpenWA gateway, a linked WhatsApp session, and a public HTTPS webhook URL that OpenWA can reach.
