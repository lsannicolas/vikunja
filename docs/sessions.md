# Agent sessions and task-bound handoffs (fork of go-vikunja/vikunja)

Advisory path-scoped sessions let parallel agents work concurrently in the same repository without
repo-wide lockouts, while immediately surfacing overlapping scopes and tracking positive 1-hop handoffs.

## Contract

Served at `/api/v1` (agents) and `/api/v2` (web UI). Authorized under the existing `leases` API token
permission group (`read_all`, `create`, `renew`, `progress`, `delete`), so existing agent tokens work
without regeneration.

```
POST   /sessions                             {holder, title, repo, branch?, pr_url?, paths[], thread_id?, thread_url?, ttl_minutes?=120}
  201  AgentSession + overlaps[] (overlapping sessions and leases/claims in the repository, filtered by path overlap)
GET    /sessions?state=active|done|all&repo=<r>&paths=<p1,p2>
  200  [AgentSession...]
GET    /sessions/{id}                        200 AgentSession (with handoffs[])
PATCH  /sessions/{id}                        {title?, branch?, pr_url?, paths?, thread_id?, thread_url?, ttl_minutes?=120}
  200  AgentSession (refreshes last_heartbeat_at and expires_at; narrows scope and wakes unblocked waiters; returns updated overlaps[])
DELETE /sessions/{id}?force=true             {branch?, pr_url?, merged_sha?, note?} -> 204 (409 with open_handoffs[] if open handoffs remain and force!=true; transitions matching waiters to ready_to_wake)

GET    /sessions/{id}/handoffs?status=open|done|released
  200  [SessionHandoff...]
POST   /sessions/{id}/handoffs               {from_holder, title, ask, paths[], source_ref?, hop_count?=1}
  201  SessionHandoff (400 if hop_count > 1; 410 if session ended/lapsed)
PATCH  /sessions/{id}/handoffs/{handoffId}   {status: "done"|"released", resolution_note?}
  200  SessionHandoff
```

## Rules

- Default idle TTL is **120 minutes** (2 hours); expired sessions lapse automatically on any session/handoff call.
- Path matching uses normalized repo-relative directory prefixes (`services/ops` overlaps `services/ops/public/app.js`,
  not `services/ops-extra` or `services/books`; `*` or empty means repo-wide).
- Handoffs are bounded to **max 1 hop** (`hop_count <= 1`).
- Closing a session (and `stack_pr` publish/merge) refuses while any attached handoff deliverable remains `open`.

## Web UI

Open **Agent sessions** in the side menu. The active list refreshes every 30 seconds while visible.
**Overlapping paths** marks both active sessions when their scopes intersect in the same repository.
The list compares sessions only. **Show ended** includes the latest 100 ended or lapsed sessions by ID.

Choose **End session** and confirm in place. **Keep** or Escape cancels. If the server reports open
handoffs, review the requests on the card before choosing **End anyway** to force the close.
