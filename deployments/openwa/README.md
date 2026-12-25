# OpenWA Gateway Deployment

This deploys the upstream OpenWA gateway as a separate, persistent service. MJB Connect's Go API remains the webhook receiver and business application; it does not run WhatsApp Web itself.

## Requirements

- Docker Engine and Docker Compose plugin.
- A publicly reachable HTTPS URL for the MJB Connect API webhook.
- A WhatsApp number dedicated to integration testing is recommended.

## Start the gateway

From the repository root:

```bash
mkdir -p deployments/openwa/data
docker compose -f deployments/openwa/docker-compose.yml up -d
docker compose -f deployments/openwa/docker-compose.yml logs -f
```

The gateway listens on `127.0.0.1:2785` on the host. Its database, API key and WhatsApp session data persist in `deployments/openwa/data`. The port is deliberately not exposed to the public network.

OpenWA generates its initial API key in:

```text
deployments/openwa/data/.api-key
```

Read it locally and keep it secret:

```bash
sudo cat deployments/openwa/data/.api-key
```

Use an operator-level key with permission to create/start/read sessions and manage webhooks. Do not put this key in frontend code or commit it.

Health check:

```bash
curl -i http://127.0.0.1:2785/api/health
```

## Configure the Go API

The API process currently runs directly on the host, so its gateway URL is:

```env
OPENWA_BASE_URL=http://127.0.0.1:2785
OPENWA_API_KEY=<the-key-from-data/.api-key>
OPENWA_WEBHOOK_URL=https://<your-public-api-domain>/webhooks/openwa
OPENWA_WEBHOOK_SECRET=<a-random-secret-of-at-least-32-characters>
```

Generate a secret without printing it into shell history:

```bash
openssl rand -hex 32
```

The webhook URL must resolve publicly to this server, use valid HTTPS, and be routed by the existing Nginx configuration to the Go API on port 8080. OpenWA rejects loopback and private webhook destinations by default. Do not use `localhost`, a private IP, or an HTTP URL for the webhook.

If the Go API is later moved into Docker, put both containers on a deliberately shared Docker network and use the OpenWA container DNS name for `OPENWA_BASE_URL`. Do not expose port 2785 publicly.

Restart the Go API after setting the variables. The three connection variables (`OPENWA_BASE_URL`, `OPENWA_API_KEY`, `OPENWA_WEBHOOK_URL`) must be configured together. The webhook secret can be set alone for simulator tests, but is mandatory when the real integration is enabled.

## Link WhatsApp

1. Log in to MJB Connect.
2. Create or select a WhatsApp account.
3. Call `POST /accounts/{id}/connect`.
4. Poll `GET /accounts/{id}/connection` until OpenWA reports `qr_ready`.
5. Fetch `GET /accounts/{id}/qr` and display the returned `qrCode` data URL.
6. On the phone, open WhatsApp → Settings → Linked devices → Link a device, then scan the QR.
7. Wait for status `ready` / `connected`.

The API account's connect endpoint creates and starts an OpenWA session and registers the signed webhook. The session and webhook identifiers remain server-side.

## Verify real inbound delivery

1. Send a message from another WhatsApp account to the linked number.
2. Confirm the public webhook receives the signed `message.received` event.
3. Query `GET /messages?chat_id=<sender-jid>&limit=10` in MJB Connect.
4. Confirm the message is stored once, with the expected account and chat identifiers.

A successful simulator test validates the Go webhook handler but does not validate the real WhatsApp → OpenWA → HTTPS webhook path.

## Operational notes

- The Compose file pins OpenWA to `v0.41.5`; upgrade deliberately after reviewing upstream release notes.
- Back up `deployments/openwa/data`. It contains the API key, gateway database and WhatsApp session credentials.
- Do not run two OpenWA containers against the same data directory.
- OpenWA uses an unofficial WhatsApp Web integration. Use a dedicated test number and review WhatsApp's terms and the upstream ban-risk guidance before linking a production number.
