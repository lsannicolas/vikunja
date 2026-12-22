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
POST /work/{ref}/promote  {}                                    200 item
     409 {reason: "claimed"|"not_inbox", holder?, expires_at?}  moves an unclaimed Inbox item to Ready (idempotent if Ready)
POST /work/{ref}/note     {note}                                200 item
POST /work/{ref}/pr       {url}                                 200 item
POST /work/{ref}/finish   {state: "review"|"done", note?}       200 item
POST /work/{ref}/unclaim  {note?}                               200 item
     note, pr, finish and unclaim answer 409 {reason: "not_claimed"} when the item has no claim
POST /work/{ref}/clear-lapse  {}                                200 item
     409 {reason: "not_lapsed"} when the item's last claim did not lapse or was cleared already
400 {message} for bad input, as the lease routes
```

An item: `{id, ref, title, description, repos[], bucket, priority, due?, labels[], url, claim?: {holder, thread_url,
lease_id, expires_at, created_at}, lapsed?: {holder, thread_url, lease_id, lapsed_at, prs_done, prs_total}, prs[],
notes_count, created_at, updated_at}`. A claim's lease is a lease as in
docs/leases.md with `work_item` set to the item's id. Renew it with `POST /leases/{lease_id}/renew`.

Token permissions (group `work`): `read_all`, `create`, `create_ready`, `promote`, `claim`, `note`, `pr`, `finish`,
`unclaim`, `clear_lapse`. Base agent tokens hold all of `leases` and `work` except `create_ready`, `promote` and
`clear_lapse`; opt-in host CLI sync (`vikunja agent-token sync --user <owner> --title <title> [--create-ready] [--promote]`)
updates an existing token's permissions in place without rotating its secret (or issues one with `--create`).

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
- `url` is the task's page in the web UI. `due`, `claim` and `lapsed` are left out when there are none.
- `lapsed` is the item's last claim when that claim lapsed (it was not renewed in time), until the item is claimed
  again or the owner clears it with `clear-lapse`, which adds a `cleared` event to that lease. Its `lapsed_at` is
  when the claim ran out (its `expires_at`), however late a call noticed. A claim that ended any
  other way (unclaim, release, `finish`) leaves no lapse. `prs_done` and `prs_total` are the lapsed claim's, so the
  open PRs are `prs_total - prs_done`.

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
  Ready is `not_ready`, and an explicit repository reservation or sweep returns `repos_held` with the conflicts.
- A claim moves the card to Doing as a drag in the web UI would, so the owner's board can refuse new work. When Doing
  is at the task limit the owner set on it, the claim is a fourth 409 reason, `doing_full`, after the three above,
  and nothing is taken. In an archived Work project a claim gets Vikunja's own archived error (412).
- The lease is titled `SL-12: <title>`. Its repos are the item's repos, then the extra `repos` of the body that the
  item does not have. A repo listed twice in the body, or an item label that is not a valid repo name, is a 400.
- Different items can share a repository during Doing and Review. Their claims appear in the session overlap
  list so agents can coordinate. Releasing an item leaves other claims untouched. A request for exclusive
  maintenance waits for existing claims to finish.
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
  lease in review. Renew the item claim while the deploy runs. `done` moves the card to Done, which marks
  the task done, and releases the lease.
- Otherwise the card follows its claim only out of the columns a claim puts it in: an active claim moves it from
  Ready to Doing, a claim in review from Ready or Doing to Review, and an ended claim (unclaim, release or lapse)
  from Doing or Review back to Ready. Every call on the claim, a renew too, applies this.
- While the claim is held, its card moves only between Doing and Review. Vikunja's own move of the card anywhere
  else (a drag, the task's bucket picker, `PUT .../buckets/{bucket}/tasks`), and a task update that marks it done or
  undone or moves it to another project (Mark task done!, a checkbox, `POST /tasks/{id}`, a v2 PATCH), answers 409
  with code 90001 and `details: {reason: "claimed", holder, expires_at}`, and nothing changes: release the claim
  first. Its message names the holder in words: "The work item is claimed by T3 (Fleet block sweep): release the
  claim before moving it out of Doing or Review." A claim past its end does not hold the card (it lapses on the next
  lease or work call).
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

- A card in a project with the identifier `SL` uses `components/work/WorkCardFace.vue`: the ref in mono, the
  priority in words ("High priority", in the line's own colour), title and repo tags, then while claimed the PRs in words and a neutral meter ("2 of 3 PRs merged", "watching the
  deploy" in review) and one claim line: the machine's mark (the holder split at its `·`: "T3 · Fleet block sweep" is
  T3, "Mac · Claude Code" is M), the thread's name, and when it next needs its holder as its own `<time>`: "renews
  15:41" (the last renew or the claim plus an hour), "ends 18:41" once that renew is overdue, and in the last renewal
  window (the last hour, or the last quarter of a shorter term) "renewal late, ends 18:41" in the warn colour with an
  icon. An item whose last claim lapsed shows "Claim lapsed 14:02, T3, 2 PRs open" in the warn colour until it is
  claimed again or cleared, except in Done. Claims come from the lease list (`GET /leases`, active and the newest 100
  ended) the cards share; a lapse older than those shows on the item's page only. Colour is only for a late or lapsed
  claim and a failure: priorities, meters, chips and released leases are neutral. No holder on screen keeps its `·`:
  in a sentence it reads "T3 (Fleet block sweep)".
- The task of an item shows `components/work/WorkClaimPanel.vue` under its heading, with nothing above it: one fact
  per row (Holder, its thread name linking to the thread; Renews or Ends; Claimed; Stage in review), the item's PRs as
  links with the claim's merged count, or for a lapse its time, holder and PRs with Clear lapse (`POST
  /work/{id}/clear-lapse`). Its foot: "Ready for agents" for an Inbox item (the view's one lit action), Extend 1 h (to
  the current end plus an hour, at most 8 h from now), Move to… (the five columns, current one marked), and Release
  at the far end. Release asks in place ("Release SL-12 to Ready?", Keep focused, Esc keeps) and then ends exactly the
  claim on screen (`DELETE /leases/{lease_id}`), so a claim another agent took since is left alone. Moving a claimed
  item out of Doing and Review asks "Release SL-12 and move it to Done?" and then releases and moves; Mark task done!,
  its shortcut and the bucket picker ask the same question in the panel rather than meet the server's refusal.
  Extend, Release and the moves say they are busy ("Extending…") and keep the focus (`aria-disabled`, not
  `disabled`); the rest of the foot waits, in `--muted`, never faded. A failure stays in the panel as `role="alert"`
  and says what is now true ("The claim lapsed at 14:02; SL-12 is back in Ready. Nothing was extended."). When the
  button that acted goes away (Release, a move, Ready for agents, Clear lapse), the panel takes the focus and its
  status line says what is now true ("Released. SL-12 is back in Ready."); the task's page is read again too. Keep
  gives the focus back to what asked.
- The board (`ProjectKanban.vue`, through `components/work/useWorkKanban.ts`): every column header shows its count;
  quick add only at the foot of Inbox and Ready; no Create a bucket; each empty column says what arrives there and
  from where; Done starts folded until the owner unfolds it; from 600 px the columns share the pane, so Ready, Doing
  and Review are on screen at 1280. It reads itself again every 30 s, like the lease list, so a claim's time stays
  true, and at once when its tab is shown again. Each read covers every page scrolled into view, so no card and no
  scroll position is lost. A claimed card dragged out of Doing or Review, or Ctrl- or Cmd-clicked to mark it done, asks Release's
  question on the card; Keep and a finished release give the focus back to the card, wherever it now is. A move the
  server refuses (an agent claimed the card while it was dragged) goes back, says why on the card, and the board is
  read again so the card shows the claim. Ready follows the agent queue across pages, highest priority first,
  then lowest task id. Dragging within Ready leaves the card in place and explains the order on the card.
  A card added or dropped below the loaded part of Ready is named in a toast.
  Under 600 px, where one column shows at a time, tap Move or long press a card to open the Move to sheet.
- The project's List view starts in the same order as Ready, priority first, then lowest task id. Sort changes it.
  A label named `repo:<name>` shows as `<name>` on task rows; the Labels page and a task's own label field keep the prefix.
- Every board, not only this one, shows skeleton columns with `aria-busy` while it loads and says in the pane when it
  did not load, with Retry (only a failed refresh of a loaded board still raises the error toast). A column's menu is a 44 px target on a touch screen. Cards in the done column carry no Done
  badge and its mark is neutral.
- The lease sheet and the Move sheet share `components/leases/FloatSheet.vue`: its veil (z-index 30) and the sheet
  (31) lie over the bars (the kit's tab bar is 20, Vikunja's top bar 30 and earlier in the page). While it is open
  every other child of the body is inert (the page, and Vikunja's bottom banners, which also hide) except the
  toasts, and Esc closes it wherever the focus is. On close the focus goes back to the card it belongs to, found again
  if it moved, or else to what opened it. On a desktop it stands at the right edge from under the top bar; under
  600 px it rises from the foot.
- Quick add on the Work board is Vikunja's own: a task added in a column lands there.
- Like the lease UI, its words are English literals, not translations. The board's load failure and Retry are
  translations (`project.kanban.loadFailed`, `project.kanban.retry`), since every board shows them.

## Fork changes to carry on an upstream rebase

Backend: `pkg/migration/20261213120000.go` (adds `leases.work_item`), `pkg/models/work.go` (+ test),
`pkg/routes/api/v1/work.go`, `pkg/webtests/work_test.go`, and hunks in `pkg/models/leases.go`,
`pkg/models/kanban_task_bucket.go` (the claimed-card move guard), `pkg/models/tasks.go` (the same guard on done and
project changes), `pkg/models/api_routes.go`, `pkg/routes/routes.go`,
`pkg/routes/api/v1/leases.go` and the two token invariant tests above.

Frontend: `src/client/queries/work.ts`, `src/components/work/`, the shared lease look in
`src/components/leases/` (`lease.scss`, `FloatSheet.vue`, `ReleaseAsk.vue`), and hunks in
`src/client/queries/leases.ts`, `leaseText.ts`, `KanbanCard.vue`, `TaskDetailView.vue`, `BucketSelect.vue`,
`ProjectKanban.vue`, `src/composables/useKanban.ts` (the refetch interval), `src/client/queries/taskMutations.ts` (a move's `quiet`),
`src/helpers/saveCollapsedBucketState.ts`, `src/styles/house.scss` and `src/i18n/lang/en.json` (two keys).
