# OpenWA Gateway Integration

MJB Connect uses the upstream OpenWA gateway as a separate service. The Go API does not run WhatsApp Web or manage browser sessions itself; it calls the gateway over its REST API.

## Deploy OpenWA

Deploy the upstream project using its official instructions:

- Repository: https://github.com/rmyndharis/OpenWA
- Installation guide: https://docs.open-wa.org/self-hosting/installation
- API documentation: https://docs.open-wa.org/api

Keep the gateway private to the application network. Do not expose its API key to the browser.

Create an unscoped OpenWA API key with permission to create/start/read sessions and register webhooks. Store it only in the API environment.

## Configure MJB Connect

Set these variables in `apps/api/.env`:

```env
OPENWA_BASE_URL=http://openwa:2785
OPENWA_API_KEY=your-openwa-api-key
OPENWA_WEBHOOK_URL=https://your-public-api-host/webhooks/openwa
OPENWA_WEBHOOK_SECRET=use-a-random-secret-at-least-32-characters-long
```

- `OPENWA_BASE_URL` is the gateway origin, without the `/api` suffix.
- `OPENWA_WEBHOOK_URL` must be reachable by OpenWA over HTTPS. The gateway blocks many private and loopback destinations by default.
- Use the same webhook secret in the API and the webhook registration. Never commit real values.

The four variables must be set together. Leaving all four empty disables the integration while the rest of the API remains usable.

## API endpoints

All account endpoints require the existing MJB Connect session and permissions.

| Method | Endpoint | Permission | Purpose |
| --- | --- | --- | --- |
| POST | `/accounts/{id}/connect` | `accounts.manage` | Create/reuse OpenWA session, register webhook, start session |
| GET | `/accounts/{id}/qr` | `accounts.manage` | Get the current QR response from OpenWA |
| GET | `/accounts/{id}/connection` | `accounts.read` | Read live session status from OpenWA |
| POST | `/accounts/{id}/disconnect` | `accounts.manage` | Stop the OpenWA session |

The API stores the OpenWA session and webhook IDs internally. They are not included in normal account responses.

OpenWA sends signed session lifecycle webhooks to `POST /webhooks/openwa`. The API verifies the HMAC-SHA256 signature against the raw request body before updating the account status.

## Local testing note

For local development, OpenWA must be able to reach the configured webhook URL. A localhost URL on the developer machine is not reachable from a separate OpenWA container. Use a reachable HTTPS development endpoint or a network route explicitly allowed by the gateway's SSRF configuration.
