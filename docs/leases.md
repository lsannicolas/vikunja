# Agent leases (fork of go-vikunja/vikunja)

This fork (`lsannicolas/vikunja`) adds agent leases and the home look (`lsannicolas/ui-kit`) to Vikunja.
It runs as Slate, the owner's board, at slate.lsan.dev (NOTICE).

## Contract

Owner-approved 2026-12-12; binding for the CLI client and the home-microservices service.

Served at `/api/v1` (agents) and, identically, `/api/v2` (the web UI, whose client only speaks v2).
Auth: `Authorization: Bearer <vikunja API token>` whose permissions include only the `leases` group.
All times RFC 3339 UTC. Repo names are bare GitHub names (`home-microservices`); `*` is refused, the client expands "all".

```
POST   /leases                {holder, title, repos[], paths[]?, branch?, pr_url?, sweep?, ttl_minutes?=240, thread_id?, thread_url?}
  201  {id, holder, title, repos[], paths[], branch?, pr_url?, sweep, thread_id?, expires_at, created_at, ...}
  409  {conflicts: [{repo, lease_id, holder, title, paths?, branch?, thread_id?, thread_url?, expires_at}]}   all-or-nothing, nothing taken
  400  {message}  empty repos, duplicate repos, bad repo name, multi-repo/sweep paths, ttl > 480, bad pr_url/thread_url or sweep
PATCH  /leases/{id}           {paths[]?, branch?, pr_url?, thread_id?, thread_url?, title?}   200 lease   409 widened conflict   404/410
POST   /leases/{id}/renew     {ttl_minutes?=240}   200 lease   404 unknown   410 already released/lapsed
POST   /leases/{id}/progress  {note, prs_done?, prs_total?}   200 lease (appends to the timeline)   404/410 as renew
DELETE /leases/{id}           {state?: "released"|"review", branch?, pr_url?, merged_sha?, note?}  204  ("review": repos stay held until a later DELETE; matching waiters transition to ready_to_wake)
GET    /leases?state=active|waiting|done   200 [lease...] (active includes review; done is the last 100)
GET    /leases/waiters?state=waiting|ready_to_wake|notified|open|all&repo=<r>&thread_id=<t>   200 [waiter...] (open is waiting and ready_to_wake)
POST   /leases/waiters        {holder, title, repos[], paths[]?, thread_id?, thread_url?, blocked_by_lease_id?, blocked_by_session_id?, wake_on?="merge"|"review", note?}   201 {id, ...}
POST   /leases/waiters/{id}/notified   200 waiter (idempotently marks notified and clears the Waiting card)
DELETE /leases/waiters/{id}   204   404 unknown
```

A lease: `{id, holder, title, repos, sweep, thread_url, state (active|review|released|lapsed), expires_at,
ended_at?, prs_done, prs_total, note, task_id, created_at, updated_at, events: [{kind, note, prs_done, prs_total,
created_at}]}`. A waiter: `{id, holder, title, repos, thread_url, task_id, created_at, state}`, its state `waiting`, or
`ready_to_wake` when nothing blocks it any more.

Details the contract left open, as built:

- `sweep` is the sweep's name (`fleet-block`, shown as `sweep/fleet-block`), `""` when the lease is not a sweep. A
  JSON `true` is accepted and stored as `"sweep"`.
- DELETE takes `state` from the JSON body or the query string (`?state=review`). Releasing an ended lease is a 204
  that does nothing.
- Leases belong to the token owner's user (a bot token's owner). Another user's lease answers 404; conflicts are
  global, so a 409 can name a lease of another user.
- A lease in review still expires at `expires_at`: keep renewing it while the deploy runs.

Token permissions (group `leases`): `read_all`, `create`, `renew`, `progress`, `delete`, `waiters_create`,
`waiters_delete`. Create the agents' token with all seven and nothing else.

## How it works

- One transaction per call (`pkg/models/leases.go`). It starts with a write so SQLite takes its write lock first
  (`busy_timeout` then queues writers), lapses every lease past `expires_at`, then does the call. A busy database or a
  racing acquire that took a repo first is retried, so the loser of a race gets a 409.
- A lease lapses at its end, however late a call notices: its `ended_at` and its `lapsed` event carry its
  `expires_at`.
- Explicit reservations can be whole-repo (`paths: ["*"]`, default) or feature/path-scoped on a single non-sweep
  repository (`paths: ["nexusv2/web/js/chats"]`). Disjoint path scopes in one repository coexist; overlapping scopes
  return `409` with the holder's `paths`, `branch`, and `thread_id`. `PATCH /leases/{id}` lets a holder narrow its
  scope live, waking any waiter whose paths are no longer blocked.
- Waiters default to `wake_on: "merge"` (waking when their blocker releases, ends, or lapses—or on `scope_narrowed`).
  Setting `wake_on: "review"` wakes as soon as the blocker enters Review. With several blockers it wakes once each one
  is in Review or gone, whichever comes last. Waiters transition atomically from `waiting`
  to `ready_to_wake` (carrying `wake_reason`, `wake_branch`, `wake_pr_url`, `wake_sha`), and T3 clients mark them
  `notified` via `POST /leases/waiters/{id}/notified` after waking the peer thread.
- A waiter parked after its blocker already ended (or, with `wake_on: "review"`, already entered Review) is
  `ready_to_wake` from the start: no later release would wake it. The same goes for a waiter that names no blocker and
  whose scope nobody holds.
- A waiter's own thread never blocks it: its sessions, leases and work claims (same `thread_id`) are left out when the
  server, or the board, looks for what a waiter waits behind.
- The transaction serializes the availability check and the write. SQLite serializes writers directly.
  MySQL and PostgreSQL use a temporary unique key in `lease_repos` until the transaction commits.
- The board: the owner's project "Agent leases" (made on first use, kanban first) with buckets Waiting, Leased,
  Review and Done; Done is the view's done bucket. Each lease and waiter has a card, written in the same transaction.
  Deleting a card by hand is harmless: the next call makes a new one. Dragging a card does not change its lease, and
  a task limit the owner puts on a column never blocks a lease: a card the column will not take stays where it is.
- The board offers no way to add a card by hand, in any view, and its cards stay out of Overview and Upcoming, where
  ticking one off would mark it done.
- The web UI draws lease cards with `components/leases/LeaseCardFace.vue`; a click, a tap on a touch screen or Enter
  on its title opens `LeaseSheet.vue`, where the owner can extend or release (the force-release override). Release asks first, in place,
  with Keep focused. A held lease's line says when it renews or ends, and turns to the warn colour with "renewal late"
  in its last renewal window; a lapsed lease is the warn colour too, a released one plain. Extend and Release keep the
  focus while busy. A lease limited to paths shows them in its sheet, with its branch and latest pull request. A waiter
  that is `ready_to_wake` keeps its card and says "free, agent not told yet". The board, its cards included, reads itself
  again every 30 s, and at once when its tab is shown again. The sheet's layers, inert page, Esc and focus return are
  docs/work.md's (Web UI, `FloatSheet.vue`).
- A lease with `work_item` set is a claim on a Work item (docs/work.md): its card is the item on the Work board, so
  it has none here; renew, progress and DELETE work on it as on any lease.

## Fork changes to carry on an upstream rebase

Backend: `pkg/migration/20261212120000.go`, `pkg/models/leases.go` (+ test), `pkg/routes/api/v1/leases.go`,
`pkg/webtests/leases_test.go`, `pkg/db/fixtures/lease*.yml`, and small hunks in `pkg/models/models.go`,
`pkg/models/setup_tests.go`, `pkg/models/api_routes.go` and `pkg/routes/routes.go`.

Frontend: `src/styles/ui-base.css` (ui-kit's `base.css` with Slate's colours alone, written by its
`sync.sh <this checkout> <tag>`; `kit.lock` holds the tag and the checksum, and the checks compare them; `global.scss` imports it
after Vikunja's own tokens, so the kit's `--border`, `--danger` and `--info` win, and before `house.scss`),
`src/styles/house.scss` (every restyle; it names no colour: `index.html` puts `data-app="slate"` on `<html>`, so every
colour is Slate's identity in `base.css`, and `useColorScheme.ts` sets `data-ui-scheme` beside Vikunja's
`html.dark`/`html.light` and points the theme colour at the page's `--bg`; only Vikunja's `--primary-h/s/l`, the
accent's hsl parts, are written out), `src/client/queries/leases.ts`, `src/components/leases/`, and small hunks in
`App.vue`, `global.scss`, `common-imports.scss` (system fonts, corners) and `KanbanCard.vue`.

The Slate name and marks (NOTICE): `src/branding.ts` (the name, the source and licence links), the wordmark and mark in
`src/assets/logo-full.svg`, `logo-full-pride.svg` and `logo.svg`, `public/favicon.ico` and every file in
`public/images/icons/` (Slate's at the old names and sizes, plus `favicon.svg`, `favicon-tracking.svg`, `slate.svg` and
`slate-maskable.svg`), the PWA manifest in `vite.config.ts`, `index.html` (title, theme colours, icon links), the
colophon in `PoweredByLink.vue`, the legal notices in `About.vue`, and hunks in `useTitle.ts`, `setTitle.ts`,
`Logo.vue`, `useTimeTrackingFavicon.ts` (the ICO and SVG links each swap), `Navigation.vue`, `ContentLinkShare.vue`,
`en.json` (Slate in the strings seen in normal use; migration, desktop, connector and error strings still say Vikunja)
and the tests that assert those strings.

No external requests by default: no web fonts; Unsplash backgrounds are off upstream's default
(`backgrounds.providers.unsplash.enabled: false`) and this version has no update check; the license check only calls
out when `license.key` is set.
