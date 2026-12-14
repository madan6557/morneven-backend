# Morneven Bot Runtime API v1

The runtime makes outbound HTTPS requests to the Morneven backend. The protocol uses `{ "success": true, "data": ... }` responses. Use [the TypeScript connector](bot-runtime.ts) or make the requests from any language. The [reference runtime](bot-runtime-example.ts) exercises pairing, configuration, claiming, and completion without an AI service.

Active members at PL3 or above can manage their bots in Bot Manager. Each owner can register up to one bot at PL3, two at PL4 or PL5, and three at PL6. PL7 owners have no limit. Inactive bots count toward the quota. All active members can use Chat Morneven to talk to a bot whose owner allows member chat.

| Method and path under `/v1/bot-runtime` | Contract |
| --- | --- |
| `POST /pair` | Exchange `{ "code": "…" }` for `{ "botId": "…", "token": "…" }`. Code expires in ten minutes and is single use. Successful pairing replaces the previous connection credential. |
| `GET /config` | Return the authenticated bot's personality, files, schedules, activation state, numeric Telegram owner ID, and versioned Morneven policy. Apply the policy ahead of personality notes when preparing each agent turn. |
| `POST /jobs/claim` | Update the runtime heartbeat and claim the next eligible job, or return `null`. Poll approximately every three seconds while idle and back off on network errors or HTTP 429. |
| `POST /heartbeat` | Report liveness while processing a job without claiming another one. Send about once every 15 seconds during a long task. |
| `POST /jobs/{id}/result` | Send `{ "lease": "…", "status": "completed", "text": "…" }` or `{ "lease": "…", "status": "failed" }`. Retry the same job result with the same lease after a lost response. |
| `{GET,POST,PUT,DELETE} /jobs/{id}/content/{resource}` | Apply an existing Morneven content operation to an in-progress owner DM task. Send `X-Bot-Lease` and an `Idempotency-Key` for writes. |

Send `Authorization: Bearer <token>` for authenticated endpoints and store the token on the runtime host. Runtime URLs and credentials stay with the owner. Issue a new pairing code from Bot Manager when rotating a connection. Deactivation stops new jobs. Revocation prevents the old connector from polling or posting a result.

A claimed task includes its `id`, `lease`, `mode`, `audience`, `conversationId`, `triggerMessageId`, `text`, and recent DM `history`. `mode: content` is available only when the owner chooses content mode in a private bot conversation. The lease authorizes only that job. Content operations reuse the normal Morneven route and body under `projects`, `workspaces`, `lore`, `news`, `gallery`, and `map`. Access is checked with current owner permissions. Public/member interactions receive no content grant. A successful repeated write returns `{ "alreadyApplied": true }`. An operation pending after a lost connection should be reconciled using the existing content or activity record before a fresh write.

Bot Manager backups restore the personality as a new owner-scoped, inactive bot. Full platform restore keeps bot identity and chat attribution and deactivates runtime connections. Legacy shared runtime personalities stay under `/bot-manager/legacy` for the rollout. Verify attribution before recreating them in an owner's Bot Manager. Newly created Lore items are bound to the creator's user ID. The migration attributes older Lore items only when creation evidence agrees.

After the personal pilot and legacy runtime shutdown, set `MORNEVEN_LEGACY_BOT_RUNTIME_ENABLED=false` on the backend to close the legacy manager and its shared chat credential endpoint.

## Original authorship

Creation or editing of catalog content through a bot is recorded as an AI placeholder. A catalog revision opens discussion and reactions after the original poster supplies evidence and a PL6 or PL7 moderator with a different account approves it. A moderator can record a missing OP attribution on older project or Lore content before the OP submits evidence. Changing the content invalidates approval for the changed revision. Older content starts pending verification unless the exact revision was already approved through this workflow. Historic interactions are retained.

For the personal Ubuntu deployment use [the ZeroClaw operations guide](../../../morneven-zeroclaw/scripts/morneven-agent/README.md).
