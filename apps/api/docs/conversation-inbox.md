# Conversation Inbox API

All routes require an authenticated session.

## List conversations

`GET /conversations`

Query parameters:
- `status`: `open` (default), `archived`, or `all`
- `account_id`: optional WhatsApp account ID
- `search`: chat ID or contact/group name
- `unread=true`: only conversations with unread messages
- `assigned_to=me`: conversations assigned to the current user
- `assigned_to=unassigned`: conversations without an assignee
- `assigned_to=<user_id>`: conversations assigned to a user
- `limit`: 1–100 (default 25)
- `offset`: zero or greater (default 0)

Returns conversation metadata, latest message preview, assignment, unread count and pagination.

## Get a conversation

`GET /conversations/{conversationID}`

## Assign a conversation

`PATCH /conversations/{conversationID}/assignment`

Send both fields. Use JSON null to clear an assignment.

```json
{
  "assigned_user_id": 12,
  "department_id": 3
}
```

Assignees and departments must be active and belong to the authenticated user's organization.

## Mark as read

`POST /conversations/{conversationID}/read`

Resets the unread count to zero.

## Archive or reopen

`PATCH /conversations/{conversationID}/archive`

```json
{ "archived": true }
```

Send `false` to reopen the conversation. Archiving never deletes messages.

## Behavior

- Existing chats are backfilled from the messages table when the migration runs.
- Historical messages start with unread count zero because prior read state is unknown.
- New inbound messages create or update a conversation and increment unread count exactly once per accepted webhook event.
- Outbound messages update the latest-message preview but do not increment unread count.
- Conversation and assignment queries are organization-scoped.
- `conversations.read` allows listing, viewing and marking read. `conversations.manage` allows assignment and archive/reopen.
