# Morneven Bot Runtime API v1

The runtime makes outbound HTTPS requests to the Morneven backend. The protocol uses `{ "success": true, "data": ... }` responses. Use [the TypeScript connector](bot-runtime.ts) or make the requests from any language. The [reference runtime](bot-runtime-example.ts) exercises pairing, configuration, claiming, and completion without an AI service.

In Bot Manager, open **Pair Runtime**, select the existing OpenClaw, ZeroClaw, or Nanobot runtime, and generate a code. Enter it in a Morneven-compatible connector on that runtime's host. The successful exchange registers an inactive bot binding for the owner to configure and activate. Selecting a runtime identifies the binding in Morneven. It requires a connector that can pass claimed jobs to that runtime and return the replies.

Active members at PL3 or above can manage their bots in Bot Manager. Each owner can register up to one bot at PL3, two at PL4 or PL5, and three at PL6. PL7 owners have no limit. Inactive bots count toward the quota. All active members can use Chat Morneven to talk to a bot whose owner allows member chat.

| Method and path under `/v1/bot-runtime` | Contract |
| --- | --- |
| `POST /pair` | Exchange `{ "code": "…" }` for `{ "botId": "…", "token": "…" }`. Codes expire in ten minutes and are single use. Requesting a new runtime code replaces the owner's unredeemed code. Re-pairing an existing bot rotates its connection credential. |
| `GET /config` | Return the authenticated bot's personality, files, schedules, activation state, numeric Telegram owner ID, and versioned Morneven policy. Apply the policy ahead of personality notes when preparing each agent turn. |
| `POST /jobs/claim` | Update the runtime heartbeat and claim the next eligible job, or return `null`. Poll approximately every three seconds while idle and back off on network errors or HTTP 429. |
| `POST /heartbeat` | Report liveness while processing a job without claiming another one. Send about once every 15 seconds during a long task. |
| `POST /jobs/{id}/result` | Send `{ "lease": "…", "status": "completed", "text": "…" }` or `{ "lease": "…", "status": "failed" }`. Retry the same job result with the same lease after a lost response. |
| `{GET,POST,PUT,DELETE} /jobs/{id}/content/{resource}` | Apply an existing Morneven content operation to an in-progress owner DM task. Send `X-Bot-Lease` and an `Idempotency-Key` for writes. |

Send `Authorization: Bearer <token>` for authenticated endpoints and store the token on the runtime host. Runtime URLs and credentials stay with the owner. Issue a new pairing code from Bot Manager when rotating a connection. Deactivation stops new jobs. Revocation prevents the old connector from polling or posting a result.

A claimed task includes its `id`, `lease`, `mode`, `audience`, `conversationId`, `triggerMessageId`, `text`, and recent DM `history`. `mode: content` is available only when the owner chooses content mode in a private bot conversation. The lease authorizes only that job. Content operations reuse the normal Morneven route and body under `projects`, `workspaces`, `lore`, `news`, `gallery`, and `map`. Access is checked with current owner permissions. Public/member interactions receive no content grant. A successful repeated write returns `{ "alreadyApplied": true }`. An operation pending after a lost connection should be reconciled using the existing content or activity record before a fresh write.

Pair a runtime before loading a personality backup into its settings. Full platform restore keeps bot identity and chat attribution and deactivates runtime connections. PL7 authors and administrators can manage shared runtime personalities from `/bot-manager`. The shared manager remains available at `/bot-manager/legacy` for existing links. Newly created Lore items are bound to the creator's user ID. The migration attributes older Lore items only when creation evidence agrees.

Keep `MORNEVEN_LEGACY_BOT_RUNTIME_ENABLED=true` while the shared runtime manager or its chat integrations are in use.

## Direct content API

In **Bot Manager → Pair Runtime**, select a paired bot. Save **Izinkan pengelolaan konten lewat bot**, activate the binding, then create a named token under **Token API konten**. Choose read access or content management and a validity period. Copy the token when it is displayed. You can issue a new token and revoke the previous one from the same panel.

Send the token in `Authorization: Bearer <content-api-token>` to `/v1/bot-api/content`. For example, send `GET /v1/bot-api/content/news` to list news or `POST /v1/bot-api/content/news` with `{"text":"Draft text"}` to create a placeholder. A write requires an `Idempotency-Key`. Keep the same key when retrying the same operation. Projects, workspaces, lore, news, gallery, and map use the existing content route rules and the owner's current permissions. Content written through this API follows the same authorship review as bot-authored content. Token issuance, revocation, and authorized content actions appear in bot activity.

## Original authorship

Creation or editing of catalog content through a bot is recorded as an AI placeholder. A catalog revision opens discussion and reactions after the original poster supplies evidence and a PL6 or PL7 moderator with a different account approves it. A moderator can record a missing OP attribution on older project or Lore content before the OP submits evidence. Changing the content invalidates approval for the changed revision. Older content starts pending verification unless the exact revision was already approved through this workflow. Historic interactions are retained.

For the personal Ubuntu deployment use [the ZeroClaw operations guide](../../../morneven-zeroclaw/scripts/morneven-agent/README.md).
