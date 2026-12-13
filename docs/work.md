# Work items (fork of go-vikunja/vikunja)

Work items are the owner's queue of jobs for agents: a Vikunja task in the owner's "Work" project, which agents
list, claim, note on, link pull requests to and finish through the API. A claim is an agent lease (docs/leases.md)
whose card is the item itself, so it has the leases' guarantees: one transaction, all or nothing, lapse when not
renewed.

## Contract

Owner-approved 2026-12-13 (the Slate work contract); it extends the lease contract. Same auth (`Authorization:
Bearer <API token>`), same times (RFC 3339 UTC), same repo names. Served at `/api/v1` and, identically, `/api/v2`.

```
GET  /work?state=inbox|ready|doing|review|done      200 [item]   (default ready)
GET  /work/{ref}                                    200 item     ref = "SL-12" (any case) or the task id; 404 unknown
POST /work  {title, description?, repos?[], priority?, ready?=false}                   201 item
POST /work/{ref}/claim    {holder, thread_url?, ttl_minutes?=240, repos?[]}           201 {item, lease}
     409 {reason: "claimed"|"not_ready"|"repos_held", holder?, expires_at?, conflicts?: [{repo, lease_id, holder,
          title, expires_at}]}   nothing was taken
POST /work/{ref}/note     {note}                                200 item
POST /work/{ref}/pr       {url}                                 200 item
POST /work/{ref}/finish   {state: "review"|"done", note?}       200 item
POST /work/{ref}/unclaim  {note?}                               200 item
     note, pr, finish and unclaim answer 409 {reason: "not_claimed"} when the item has no claim
400 {message} for bad input, as the lease routes
```

An item: `{id, ref, title, description, repos[], bucket, priority, due?, labels[], url, claim?: {holder, thread_url,
lease_id, expires_at, created_at}, prs[], notes_count, created_at, updated_at}`. A claim's lease is a lease as in
docs/leases.md with `work_item` set to the item's id. Renew it with `POST /leases/{lease_id}/renew`.

Token permissions (group `work`): `read_all`, `create`, `create_ready`, `claim`, `note`, `pr`, `finish`,
`unclaim`. The agents' token has all of `leases` and all of `work` except `create_ready`.

## Decisions the contract left open, as built

The Work project

- It is the owner's project with the identifier `SL`, whatever its title, archived or not. The first work call of
  any kind makes it: title "Work", kanban first, columns Inbox, Ready, Doing, Review and Done. Missing columns are
  added again; columns the owner adds are kept. Inbox is the kanban's default bucket and Done its done bucket, so
  moving a card to Done marks the task done.
- Vikunja keeps project identifiers unique across all users, the trash included. If another user's project already
  uses `SL`, or the owner's Work project is in the trash, every work call fails with Vikunja's "identifier is not
  unique" error until the identifier is free or the project is restored.
- An item's repos are its labels named `repo:<name>`. `POST /work` finds or makes those labels for the owner.
  `labels[]` lists every label title (the `repo:` ones too) and `repos[]` the bare names.
- The description is markdown in the API and HTML in Vikunja (its editor's format). It round-trips through
  `pkg/richtext`, which keeps the meaning but not every byte.
- `bucket` is the item's column title in lower case. A column the owner made shows under its own title.
- `url` is the task's page in the web UI. `due` and `claim` are left out when there are none.

Refs and lists

- `SL-12` matches in any case, with spaces around it trimmed. A bare number is the task id, not the index. Either
  must be in the owner's Work project, or it is a 404.
- `state` takes the column names in any case and defaults to `ready`; anything else is a 400. A list is ordered by
  priority, high first, then oldest first. `done` lists the newest 100.
- `work.read_all` reads every column, Inbox included, so the agents' token sees drafts in full: Inbox keeps an item
  from being claimed, not from being read.

Creating

- `title` is required. `repos` follow the lease rules (bare names, none twice). `priority` is 0 to 5.
- `ready: true` from a token without `create_ready` still creates the item, in Inbox (201, `bucket: "inbox"`); it
  is not refused. The owner's browser session may create in Ready. `create_ready` also allows `POST /work` on its own.

Claiming

- Every work call, reads included, first lapses leases past their end, so a stale claim is gone before any check.
- The checks run in this order: an item with a held claim is `claimed` (with its holder and end), an item outside
  Ready is `not_ready`, and any repo held by another lease is `repos_held` (with the conflicts).
- A claim moves the card to Doing as a drag in the web UI would, so the owner's board can refuse new work. When Doing
  is at the task limit the owner set on it, the claim is a fourth 409 reason, `doing_full`, after the three above,
  and nothing is taken. In an archived Work project a claim gets Vikunja's own archived error (412).
- The lease is titled `SL-12: <title>`. Its repos are the item's repos, then the extra `repos` of the body that the
  item does not have. A repo listed twice in the body, or an item label that is not a valid repo name, is a 400.
- The item itself is held as the key `work:<task id>` in `lease_repos` (repo names cannot contain `:`), so the
  unique index that keeps one holder per repo also keeps one claim per item. Two claims racing for one item: the
  loser fails that index, retries, and gets `409 claimed`.
- An item with no repos is claimable; its lease holds no repos, only the item.

Claimed items

- `note`, `pr`, `finish` and `unclaim` act on the item's held claim. They do not check the holder: any caller with
  the permission may call them, as any caller with a lease id may renew it.
- A note becomes a task comment, `<holder>: <note>` in markdown, written as the owner (a bot token's owner). The
  claim's lease gets a `progress` event and the note. `notes_count` counts every comment on the task.
- `url` must be http(s). PRs are kept as `pr` events on the claim's lease. An item's `prs[]` are the PRs of all
  its claims, in order, each once, and they stay after the claim ends. A URL the item already has changes nothing;
  a new one adds 1 to the claim's `prs_total`.
- `finish` adds the note first, if there is one. `review` moves the card to Review, wherever it is, and puts the
  lease in review (its repos stay held: renew it while the deploy runs). `done` moves the card to Done, which marks
  the task done, and releases the lease.
- Otherwise the card follows its claim only out of the columns a claim puts it in: an active claim moves it from
  Ready to Doing, a claim in review from Ready or Doing to Review, and an ended claim (unclaim, release or lapse)
  from Doing or Review back to Ready. Every call on the claim, a renew too, applies this, so a card the owner
  dragged anywhere else stays there.
- The board never blocks a claim's own changes. When it refuses one of those moves (the column is at its task limit,
  or the Work project is archived), the card stays where it is and the renew, unclaim, release or lapse goes through.
  `finish` moves the card as a drag does, so a full Review or Done column, or an archived Work project, refuses it
  with Vikunja's 412; the claim stays as it was and can still be renewed or unclaimed.
- The lease routes work on a claim's lease too: `DELETE /leases/{lease_id}` ends it like unclaim, and with
  `state: "review"` puts it in review.

Permissions

- One table, `agentTokenPermissions` in `pkg/models/api_routes.go`, names the permission each lease and work route
  needs, for v1 and v2 alike. `work.read_all` covers both read routes, so the two upstream token invariant tests
  (`TestAPITokenMethodMatching`, `TestAPITokenPermissionVersionParity`) carry a narrow exception for it, like
  upstream's own for `tasks.read_all`.

## Web UI

- A card in a project with the identifier `SL` uses `components/work/WorkCardFace.vue`: the ref in mono, priority,
  title, repo tags, and while claimed a "Claimed" tag, PR progress, "watching deploy" in review, and the holder with
  the end and the last renew. Claims come from the lease list (`GET /leases`) the cards already share. A click
  opens the task, as on any board.
- The task of an item shows `components/work/WorkClaimPanel.vue` under its heading: holder, thread link, the lease
  (id and repos), its end and last renew, the item's PRs, and Extend 1 h (to the current end plus an hour, at most
  8 h from now, as the lease sheet) and Release (`POST /work/{id}/unclaim`). An item in Inbox gets a "Ready for
  agents" button that moves it to Ready; dragging the card or the task's bucket picker does the same.
- Quick add on the Work board is Vikunja's own: a task added in a column lands there.
- Like the lease UI, its words are English literals, not translations.

## Fork changes to carry on an upstream rebase

Backend: `pkg/migration/20261213120000.go` (adds `leases.work_item`), `pkg/models/work.go` (+ test),
`pkg/routes/api/v1/work.go`, `pkg/webtests/work_test.go`, and hunks in `pkg/models/leases.go`,
`pkg/models/api_routes.go`, `pkg/routes/routes.go`, `pkg/routes/api/v1/leases.go` and the two token invariant tests
above.

Frontend: `src/client/queries/work.ts`, `src/components/work/`, the shared lease look in
`src/components/leases/lease.scss`, and hunks in `src/client/queries/leases.ts`, `leaseText.ts`, `KanbanCard.vue`
and `TaskDetailView.vue`.
