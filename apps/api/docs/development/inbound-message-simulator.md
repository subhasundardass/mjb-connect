# Inbound message simulator

Use this development-only CLI when no live WhatsApp/OpenWA session is available. It sends a realistic `message.received` webhook to the API and signs the exact JSON body with `OPENWA_WEBHOOK_SECRET`.

Run commands from `apps/api`, where the API's `.env` file is located.

## 1. Find the account's session ID

With the API running and an authenticated admin cookie:

```bash
curl -s -b cookies.txt http://localhost:8080/accounts/1
```

Copy the account's `openwa_session_id` value. Do not share the session key or webhook secret.

The account must already have a non-empty `openwa_session_id`. The simulator does not create WhatsApp accounts or sessions.

## 2. Send a simulated direct message

Replace `SESSION_ID_FROM_ACCOUNT` with the value from the account response:

```bash
go run ./cmd/simulate-webhook \
  -session-id 'SESSION_ID_FROM_ACCOUNT' \
  -chat-id '919876543210@c.us' \
  -sender-jid '919876543210@c.us' \
  -sender-name 'Simulator Contact' \
  -body 'First simulated inbound message'
```

Expected result: `HTTP 200`.

## 3. Verify message storage

Use the same chat JID:

```bash
curl -s -b cookies.txt \
  'http://localhost:8080/messages?chat_id=919876543210@c.us&limit=10'
```

The simulated message should appear with direction `inbound`.

## 4. Test duplicate delivery

Send the same event twice with the same idempotency key:

```bash
go run ./cmd/simulate-webhook -session-id 'SESSION_ID_FROM_ACCOUNT' \
  -chat-id '919876543210@c.us' -idempotency-key 'duplicate-test-001' \
  -message-id 'duplicate-test-message' -body 'Duplicate delivery test'
```

Run that exact command again. Both requests should return HTTP 200, but the message should be stored only once.

## 5. Test a group message

Use an existing group's exact `external_id` as the chat ID:

```bash
go run ./cmd/simulate-webhook -session-id 'SESSION_ID_FROM_ACCOUNT' \
  -chat-id '120363000000000000@g.us' \
  -sender-jid '919876543210@c.us' \
  -sender-name 'Group Test Sender' \
  -body 'Hello group - simulated inbound message'
```

Replace the sample group JID with one returned by `GET /groups`.

This tool is intended only for local development/testing. It does not connect to WhatsApp and must not be exposed as a public production endpoint.
