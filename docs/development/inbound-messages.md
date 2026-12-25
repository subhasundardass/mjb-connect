# Inbound Message Capture

OpenWA sends `message.received` events to `POST /webhooks/openwa`. The receiver verifies `X-OpenWA-Signature` against the exact raw request bytes before parsing the JSON.

## What is stored

- WhatsApp account and organization
- External message ID and webhook idempotency key
- Chat JID, optional local group and matched contact
- Sender JID/name, message direction and type
- Text/caption, original WhatsApp timestamp
- Media metadata and the original message payload

Media bytes are not copied into the database in this first step. The JSON metadata is retained so media handling can be added separately.

## Activate inbound events on an existing account

The next successful call to the account connect endpoint updates its existing OpenWA webhook subscription to include `message.received`:

```bash
curl -i -b cookies.txt -X POST http://localhost:8080/accounts/1/connect
```

Use the actual account ID. This also reasserts the existing session lifecycle event subscriptions.

## Read stored messages

A chat ID is required; use the exact WhatsApp JID returned by OpenWA or group synchronization:

```bash
curl -i -b cookies.txt 'http://localhost:8080/messages?chat_id=120363000000000000@g.us&limit=50'
```

Older pages can be requested with the last message's local numeric `id`:

```bash
curl -i -b cookies.txt 'http://localhost:8080/messages?chat_id=120363000000000000@g.us&limit=50&before=123'
```

The endpoint is organization-scoped and requires `messaging.read`.

## Important behavior

- Repeated webhook deliveries are ignored using the signed body's `idempotencyKey`.
- Only `message.received` is stored; outbound messages are not part of this first milestone.
- Direct chats and groups are both stored. A group is linked to a local group when it has already been synchronized.
- Sender contacts are linked only when an existing contact has the matching E.164 phone number.
- The webhook acknowledges unknown event types with `200` and keeps processing session lifecycle events in the same handler.
