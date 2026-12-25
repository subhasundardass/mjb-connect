# Outbound text messaging

Outbound text messages are sent through the connected OpenWA session. The API supports direct chats and groups that have been synchronized into MJB Connect.

## Send a text message

```http
POST /messages
Content-Type: application/json
Idempotency-Key: unique-client-request-id
```

```json
{
  "account_id": 1,
  "chat_id": "919876543210@c.us",
  "text": "Hello from MJB Connect"
}
```

For a group, use its synchronized JID, for example `120363000000000000@g.us`. Direct chat IDs use the international phone number without a plus sign followed by `@c.us`.

The caller needs the `messaging.send` permission. The account must belong to the caller's organization and be connected. Group sends are accepted only for active groups synchronized to that WhatsApp account.

The `Idempotency-Key` header is required and must contain 1-255 visible ASCII characters. Reuse the same key only when retrying the same logical message. MJB Connect persists the request before sending and forwards the key to OpenWA. If the network result is uncertain, the API leaves the message pending; retry with the same key rather than generating a new one.

A successful response returns HTTP 201 with the local message record and OpenWA message ID. A repeated successful request returns the existing record with HTTP 200. Reusing a key with a different chat or body returns HTTP 409.

## Read messages and status

- `GET /messages?chat_id=919876543210@c.us&limit=50` lists messages in a chat.
- `GET /messages/{messageID}` reads one local message by its database ID.

Message status values are:
- `pending`: MJB Connect has recorded the request but has not confirmed the gateway result.
- `sent`: OpenWA accepted the send.
- `delivered`: WhatsApp reported delivery.
- `read`: WhatsApp reported that the message was read (or audio played).
- `failed`: OpenWA definitively rejected the send or reported a failed delivery.
- `received`: inbound message.

OpenWA `message.sent`, `message.ack`, `message.failed`, and (where supported) `message.receipt` webhooks update the outbound message record. Webhook signatures are verified against the raw request body, and repeated events are safe to process.

## Refresh existing webhook subscriptions

After deploying this feature, call `POST /accounts/{accountID}/connect` once for each already-connected account. The connect handler updates its existing OpenWA webhook subscription to include outbound message events. This does not require scanning a new QR code when the WhatsApp session is already ready.

## Limitations

This endpoint currently sends text only (up to 4096 characters). Media, templates, bulk campaigns, scheduling, and interactive message types are separate capabilities and are not part of this endpoint.
