# Group Management API

Group synchronization is account-scoped. A WhatsApp account must be connected before its groups can be synchronized.

## Endpoints

- `POST /accounts/{accountID}/groups/sync` — synchronize the current group list from OpenWA.
- `GET /groups` — list groups in the signed-in user's organization. Supports `search`, `account_id`, `status` (`active`, `left`, `archived`, `all`), `limit` and `offset`.
- `GET /groups/{groupID}` — get a locally stored group.
- `POST /groups/{groupID}/sync-members` — fetch group details and synchronize current participants from OpenWA.
- `GET /groups/{groupID}/members` — list locally synchronized current members.

All routes require a session cookie and the matching `groups.read` or `groups.manage` permission. Group and member reads are organization-scoped.

## Test sequence

1. Connect a WhatsApp account and confirm its status is `connected`.
2. Synchronize its groups:
   `curl -i -b cookies.txt -X POST http://localhost:8080/accounts/1/groups/sync`
3. List active groups:
   `curl -i -b cookies.txt 'http://localhost:8080/groups?status=active&limit=50&offset=0'`
4. Copy a local numeric group ID from the response and synchronize its members:
   `curl -i -b cookies.txt -X POST http://localhost:8080/groups/1/sync-members`
5. List members:
   `curl -i -b cookies.txt http://localhost:8080/groups/1/members`

Replace account and group IDs with the IDs returned by your API. Group synchronization stores WhatsApp JIDs as external identifiers. Existing organization contacts are linked when a participant has a phone JID matching a contact's E.164 phone number. LID participants are not treated as phone numbers.

The group-list sync marks groups no longer returned by OpenWA as `left`. Member sync marks participants absent from the latest group detail as departed; it does not delete their records.
