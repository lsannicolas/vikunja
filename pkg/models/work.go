// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package models

// Fork (lsannicolas/vikunja): Slate work items (contract: docs/work.md). An item is a task in the owner's
// "Work" project; a claim is a lease whose work_item is that task, so it runs in the lease transaction (write
// first, lapse, retry) and the task's own card is the lease's card.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"code.vikunja.io/api/pkg/notifications"
	"code.vikunja.io/api/pkg/richtext"
	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/web"

	"xorm.io/xorm"
)

const (
	WorkProjectTitle      = "Work"
	WorkProjectIdentifier = "SL"
	// WorkCreateReadyPermission is the work permission without a route of its own: it lets POST /work land in Ready.
	WorkCreateReadyPermission = "create_ready"

	workRepoLabelPrefix = "repo:"
	workDoneListLimit   = 100
	// workLapseCleared is the lease event the owner's clear-lapse adds to a lapsed claim.
	workLapseCleared = "cleared"

	// ErrCodeWorkItemClaimed is the fork's code for a work refusal answered by a Vikunja route (a card move).
	ErrCodeWorkItemClaimed = 90001
)

// The Work board's columns, in order: the first is the default bucket, the last the done bucket.
const (
	workInbox  = "Inbox"
	workReady  = "Ready"
	workDoing  = "Doing"
	workReview = "Review"
	workDone   = "Done"
)

var workColumns = []string{workInbox, workReady, workDoing, workReview, workDone}

// WorkItem is a task of the Work project as the work API shows it.
type WorkItem struct {
	ID          int64      `json:"id"`
	Ref         string     `json:"ref"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Repos       []string   `json:"repos"`
	Bucket      string     `json:"bucket"`
	Priority    int64      `json:"priority"`
	Due         *time.Time `json:"due,omitempty"`
	Labels      []string   `json:"labels"`
	URL         string     `json:"url"`
	Claim       *WorkClaim `json:"claim,omitempty"`
	Lapsed      *WorkLapse `json:"lapsed,omitempty"`
	Prs         []string   `json:"prs"`
	NotesCount  int64      `json:"notes_count"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// WorkClaim is the held lease of a claimed item.
type WorkClaim struct {
	Holder    string    `json:"holder"`
	Paths     []string  `json:"paths,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	PRURL     string    `json:"pr_url,omitempty"`
	ThreadID  string    `json:"thread_id,omitempty"`
	ThreadURL string    `json:"thread_url"`
	LeaseID   int64     `json:"lease_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// WorkLapse is the item's last claim when it lapsed (its holder stopped renewing), until the item is claimed again
// or the owner clears it: the item is back in Ready, but its holder may have left pull requests open.
type WorkLapse struct {
	Holder    string    `json:"holder"`
	ThreadURL string    `json:"thread_url"`
	LeaseID   int64     `json:"lease_id"`
	LapsedAt  time.Time `json:"lapsed_at"`
	PrsDone   int64     `json:"prs_done"`
	PrsTotal  int64     `json:"prs_total"`
}

// WorkNewItem is the body of POST /work.
type WorkNewItem struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Repos       []string `json:"repos"`
	Priority    int64    `json:"priority"`
	Ready       bool     `json:"ready"`
}

// WorkClaimRequest is the body of POST /work/{ref}/claim.
type WorkClaimRequest struct {
	Holder     string   `json:"holder"`
	ThreadID   string   `json:"thread_id"`
	ThreadURL  string   `json:"thread_url"`
	TTLMinutes int      `json:"ttl_minutes"`
	Repos      []string `json:"repos"`
	Paths      []string `json:"paths"`
	Branch     string   `json:"branch"`
}

// WorkFinishOptions carries optional branch/PR/merge metadata for POST /work/{ref}/finish.
type WorkFinishOptions struct {
	State     string `json:"state"`
	Note      string `json:"note"`
	Branch    string `json:"branch"`
	PRURL     string `json:"pr_url"`
	MergedSHA string `json:"merged_sha"`
}

// WorkClaimed is the answer of POST /work/{ref}/claim.
type WorkClaimed struct {
	Item  *WorkItem `json:"item"`
	Lease *Lease    `json:"lease"`
}

// ErrWorkConflict refuses a claim, or a call that needs one (409). Reasons: claimed, not_ready, repos_held,
// doing_full, not_claimed.
type ErrWorkConflict struct {
	Reason    string          `json:"reason"`
	Holder    string          `json:"holder,omitempty"`
	ExpiresAt *time.Time      `json:"expires_at,omitempty"`
	Conflicts []LeaseConflict `json:"conflicts,omitempty"`
}

func (e *ErrWorkConflict) Error() string { return "work item: " + e.Reason }

// HTTPError answers a refusal that reaches Vikunja's own handlers (the owner's card move) as a 409 that carries the
// refusal in its details. The work routes answer it themselves.
func (e *ErrWorkConflict) HTTPError() web.HTTPError {
	message := "The work item is " + e.Reason + "."
	if e.Reason == "claimed" {
		message = "The work item is claimed by " + holderWords(e.Holder) + ": release the claim before moving it out of Doing or Review."
	}
	return web.HTTPError{HTTPCode: http.StatusConflict, Code: ErrCodeWorkItemClaimed, Message: message, Details: e}
}

// holderWords is how a message names a holder, without its middle dots: "T3 · Fleet block sweep" (the machine, then
// the thread) is "T3 (Fleet block sweep)", as the web UI says it.
func holderWords(holder string) string {
	parts := strings.Split(holder, "·")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return parts[0] + " (" + strings.Join(parts[1:], ", ") + ")"
}

// ErrWorkItemNotFound: no such item in the owner's Work project (404).
var ErrWorkItemNotFound = errors.New("work item not found")

// workKey is the item's row in lease_repos while it is claimed, so the unique index that keeps one holder per
// repo keeps one claim per item too. Repo names cannot contain ":".
func workKey(taskID int64) string { return "work:" + strconv.FormatInt(taskID, 10) }

func workRef(index int64) string { return WorkProjectIdentifier + "-" + strconv.FormatInt(index, 10) }

// getWorkBoard finds or makes the owner's Work project (found by its identifier, so a rename keeps it).
func getWorkBoard(s *xorm.Session, owner *user.User) (*leaseBoard, error) {
	p := &Project{}
	has, err := s.Where("owner_id = ? AND identifier = ?", owner.ID, WorkProjectIdentifier).OrderBy("id").Get(p)
	if err != nil {
		return nil, err
	}
	if !has {
		p = &Project{
			Title:       WorkProjectTitle,
			Identifier:  WorkProjectIdentifier,
			Description: "Work for agents: Inbox (drafts), Ready (agents may take it), Doing, Review, Done. Claims are kept by the work API.",
		}
		if err := CreateProject(s, p, owner, false, true); err != nil {
			return nil, err
		}
	}
	return ensureBoard(s, owner, p, workColumns)
}

// findWorkItem resolves "SL-12" (any case) or a task id to a task of the Work project.
func findWorkItem(s *xorm.Session, b *leaseBoard, ref string) (*Task, error) {
	ref = strings.TrimSpace(ref)
	t := &Task{}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		has, err := s.ID(id).Get(t)
		if err != nil {
			return nil, err
		}
		if !has || t.ProjectID != b.projectID {
			return nil, ErrWorkItemNotFound
		}
		return t, nil
	}
	prefix, number, found := strings.Cut(ref, "-")
	index, err := strconv.ParseInt(number, 10, 64)
	if !found || err != nil || !strings.EqualFold(prefix, WorkProjectIdentifier) {
		return nil, ErrWorkItemNotFound
	}
	task, err := GetTaskByProjectAndIndex(s, b.projectID, index)
	if IsErrTaskDoesNotExist(err) {
		return nil, ErrWorkItemNotFound
	}
	return &task, err
}

// workItemTx runs fn on the item in the lease transaction.
func workItemTx(ctx context.Context, a *user.User, ref string, fn func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error) error {
	return leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		b, err := getWorkBoard(s, owner)
		if err != nil {
			return err
		}
		t, err := findWorkItem(s, b, ref)
		if err != nil {
			return err
		}
		return fn(s, owner, b, t)
	})
}

// heldClaim is the item's held claim, nil when it has none.
func heldClaim(s *xorm.Session, taskID int64) (*Lease, error) {
	key := &LeaseRepo{}
	has, err := s.Where("repo = ?", workKey(taskID)).Get(key)
	if err != nil || !has {
		return nil, err
	}
	l := &Lease{}
	if _, err := s.ID(key.LeaseID).Get(l); err != nil {
		return nil, err
	}
	return l, nil
}

func claimOf(s *xorm.Session, taskID int64) (*Lease, error) {
	l, err := heldClaim(s, taskID)
	if err == nil && l == nil {
		return nil, &ErrWorkConflict{Reason: "not_claimed"}
	}
	return l, err
}

// checkClaimedCardMove refuses a card move by hand (Vikunja's task bucket route, or its task update when done or the
// project changes) that would take a claimed item out of Doing and Review: the owner releases the claim first, so a
// claimed item never sits where it looks free, and a move that races an agent's claim is refused instead of undoing
// it (409 claimed). bucketID 0 is a move that leaves both columns whatever the bucket. The claim's own moves do not
// pass here. A claim past its end counts as lapsed.
func checkClaimedCardMove(s *xorm.Session, taskID, bucketID int64) error {
	l, err := heldClaim(s, taskID)
	if err != nil || l == nil || !l.ExpiresAt.After(time.Now()) {
		return err
	}
	if bucketID != 0 {
		target := &Bucket{}
		if _, err := s.ID(bucketID).Get(target); err != nil {
			return err
		}
		if target.Title == workDoing || target.Title == workReview {
			return nil
		}
	}
	ends := l.ExpiresAt.UTC()
	return &ErrWorkConflict{Reason: "claimed", Holder: l.Holder, ExpiresAt: &ends}
}

// syncClaimedItem moves a claimed item's card with its claim: to Doing when claimed, to Review when the claim goes
// to review, back to Ready when it ends (released or lapsed). It moves a card only out of the columns the claim puts
// it in, so a card the owner moved by hand stays where they put it, and never against the owner's board (place).
func syncClaimedItem(s *xorm.Session, l *Lease) error {
	from, to := []string{workReady}, workDoing
	switch l.State {
	case LeaseStateReview:
		from, to = []string{workReady, workDoing}, workReview
	case LeaseStateReleased, LeaseStateLapsed:
		from, to = []string{workDoing, workReview}, workReady
	}
	t := &Task{}
	if has, err := s.ID(l.WorkItem).Get(t); err != nil || !has {
		return err
	}
	// A deleted item, a trashed Work project or an item moved out of it has nothing to move.
	p := &Project{}
	has, err := s.ID(t.ProjectID).Get(p)
	if err != nil || !has || p.OwnerID != l.OwnerID || p.Identifier != WorkProjectIdentifier {
		return err
	}
	owner, err := user.GetUserByID(s, l.OwnerID)
	if err != nil {
		return err
	}
	b, err := ensureBoard(s, owner, p, workColumns)
	if err != nil {
		return err
	}
	column, err := b.columnOf(s, t.ID)
	if err != nil || !slices.Contains(from, column) {
		return err
	}
	return b.place(s, owner, t.ID, to)
}

// addWorkNote writes "<holder>: <note>" as a task comment (markdown, written as the owner) and onto the claim's
// timeline.
func addWorkNote(s *xorm.Session, owner *user.User, taskID int64, l *Lease, note string) error {
	body, err := richtext.MarkdownToHTML(notifications.EscapeMarkdown(l.Holder) + ": " + note)
	if err != nil {
		return leaseInvalid("note: %s", err)
	}
	if err := (&TaskComment{TaskID: taskID, Comment: body}).Create(s, owner); err != nil {
		return err
	}
	l.Note = note
	if _, err := s.ID(l.ID).Cols("note").Update(l); err != nil {
		return err
	}
	return addLeaseEvent(s, l.ID, "progress", note, l.PrsDone, l.PrsTotal)
}

// workRepoLabel finds or makes the owner's "repo:<name>" label.
func workRepoLabel(s *xorm.Session, owner *user.User, repo string) (*Label, error) {
	l := &Label{}
	has, err := s.Where("title = ? AND created_by_id = ?", workRepoLabelPrefix+repo, owner.ID).OrderBy("id").Get(l)
	if err != nil || has {
		return l, err
	}
	l = &Label{Title: workRepoLabelPrefix + repo}
	return l, l.Create(s, owner)
}

// CreateWorkItem adds an item to Inbox, or to Ready when asked and mayReady (the caller holds work.create_ready).
func CreateWorkItem(ctx context.Context, a *user.User, r *WorkNewItem, mayReady bool) (item *WorkItem, err error) {
	r.Title = strings.TrimSpace(r.Title)
	if r.Title == "" {
		return nil, leaseInvalid("title is required")
	}
	if err := validateRepos(r.Repos); err != nil {
		return nil, err
	}
	if r.Priority < 0 || r.Priority > 5 {
		return nil, leaseInvalid("priority must be between 0 and 5")
	}
	description, err := richtext.MarkdownToHTML(r.Description)
	if err != nil {
		return nil, leaseInvalid("description: %s", err)
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		b, err := getWorkBoard(s, owner)
		if err != nil {
			return err
		}
		column := workInbox
		if r.Ready && mayReady {
			column = workReady
		}
		t := &Task{
			Title:       r.Title,
			Description: description,
			Priority:    r.Priority,
			ProjectID:   b.projectID,
			BucketID:    b.buckets[column],
		}
		if err := createTask(s, t, owner, false, true); err != nil {
			return err
		}
		for _, repo := range r.Repos {
			label, err := workRepoLabel(s, owner, repo)
			if err != nil {
				return err
			}
			if _, err := s.Insert(&LabelTask{TaskID: t.ID, LabelID: label.ID}); err != nil {
				return err
			}
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// ListWorkItems lists the items in one column (state: inbox, ready (the default), doing, review, done), highest
// priority first; done lists the last 100.
func ListWorkItems(ctx context.Context, a *user.User, state string) (items []*WorkItem, err error) {
	if state == "" {
		state = "ready"
	}
	column := ""
	for _, c := range workColumns {
		if strings.EqualFold(c, state) {
			column = c
		}
	}
	if column == "" {
		return nil, leaseInvalid("state must be inbox, ready, doing, review or done")
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		b, err := getWorkBoard(s, owner)
		if err != nil {
			return err
		}
		ids := []int64{}
		if err := s.Table("task_buckets").Where("project_view_id = ? AND bucket_id = ?", b.viewID, b.buckets[column]).Cols("task_id").Find(&ids); err != nil {
			return err
		}
		tasks := []*Task{}
		if len(ids) > 0 {
			if err := s.Where("project_id = ?", b.projectID).In("id", ids).Find(&tasks); err != nil {
				return err
			}
		}
		if column == workDone {
			sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID > tasks[j].ID })
			tasks = tasks[:min(len(tasks), workDoneListLimit)]
		} else {
			sort.Slice(tasks, func(i, j int) bool {
				if tasks[i].Priority != tasks[j].Priority {
					return tasks[i].Priority > tasks[j].Priority
				}
				return tasks[i].ID < tasks[j].ID
			})
		}
		items, err = loadWorkItems(s, b, tasks)
		return err
	})
	return items, err
}

// GetWorkItem returns one item.
func GetWorkItem(ctx context.Context, a *user.User, ref string) (item *WorkItem, err error) {
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, _ *user.User, b *leaseBoard, t *Task) error {
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// PromoteWorkItem moves an unclaimed Inbox item to Ready so an agent can claim it.
// Calling it on an item that is already in Ready is idempotent.
func PromoteWorkItem(ctx context.Context, a *user.User, ref string) (item *WorkItem, err error) {
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error {
		held, err := heldClaim(s, t.ID)
		if err != nil {
			return err
		}
		if held != nil {
			ends := held.ExpiresAt.UTC()
			return &ErrWorkConflict{Reason: "claimed", Holder: held.Holder, ExpiresAt: &ends}
		}
		column, err := b.columnOf(s, t.ID)
		if err != nil {
			return err
		}
		if column == workReady {
			item, err = loadWorkItem(s, b, t.ID)
			return err
		}
		if column != workInbox {
			return &ErrWorkConflict{Reason: "not_inbox"}
		}
		if err := b.move(s, owner, t.ID, workReady); err != nil {
			return err
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// ClaimWorkItem assigns one Ready item, announces the affected repositories and moves the card to Doing.
func ClaimWorkItem(ctx context.Context, a *user.User, ref string, r *WorkClaimRequest) (item *WorkItem, lease *Lease, err error) {
	r.Holder = strings.TrimSpace(r.Holder)
	r.Branch = strings.TrimSpace(r.Branch)
	r.ThreadID = strings.TrimSpace(r.ThreadID)
	r.ThreadURL = strings.TrimSpace(r.ThreadURL)
	if r.Holder == "" || len(r.Holder) > 250 {
		return nil, nil, leaseInvalid("holder is required (at most 250 characters)")
	}
	if r.ThreadURL != "" && !isHTTPURL(r.ThreadURL) {
		return nil, nil, leaseInvalid("thread_url must be an http(s) URL")
	}
	if err := validateTTL(&r.TTLMinutes); err != nil {
		return nil, nil, err
	}
	if err := validateRepos(r.Repos); err != nil {
		return nil, nil, err
	}
	rawPaths, err := normalizeSessionPaths(r.Paths)
	if err != nil {
		return nil, nil, err
	}
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error {
		held, err := heldClaim(s, t.ID)
		if err != nil {
			return err
		}
		if held != nil {
			ends := held.ExpiresAt.UTC()
			return &ErrWorkConflict{Reason: "claimed", Holder: held.Holder, ExpiresAt: &ends}
		}
		column, err := b.columnOf(s, t.ID)
		if err != nil {
			return err
		}
		if column != workReady {
			return &ErrWorkConflict{Reason: "not_ready"}
		}
		itemRepos, err := workItemRepos(s, t.ID)
		if err != nil {
			return err
		}
		if err := validateRepos(itemRepos); err != nil {
			return leaseInvalid("the item's repo labels: %s", err)
		}
		repos := itemRepos
		for _, repo := range r.Repos {
			if !slices.Contains(repos, repo) {
				repos = append(repos, repo)
			}
		}
		paths, err := validateScopedPaths(repos, rawPaths, "")
		if err != nil {
			return err
		}
		if err := checkReposFree(s, repos, paths, true, 0); err != nil {
			var taken *ErrLeaseConflict
			if errors.As(err, &taken) {
				return &ErrWorkConflict{Reason: "repos_held", Conflicts: taken.Conflicts}
			}
			return err
		}
		// The claim moves its card as a drag would, so the owner's board may refuse new work: a full Doing column, or
		// an archived Work project (Vikunja's own error). The lease's own card sync never refuses (place).
		if err := b.move(s, owner, t.ID, workDoing); err != nil {
			if IsErrBucketLimitExceeded(err) {
				return &ErrWorkConflict{Reason: "doing_full"}
			}
			return err
		}
		lease = &Lease{
			OwnerID:   owner.ID,
			Holder:    r.Holder,
			Title:     workRef(t.Index) + ": " + t.Title,
			Repos:     repos,
			Paths:     paths,
			Branch:    r.Branch,
			ThreadID:  r.ThreadID,
			ThreadURL: r.ThreadURL,
			State:     LeaseStateActive,
			ExpiresAt: leaseEnd(r.TTLMinutes),
			TaskID:    t.ID,
			WorkItem:  t.ID,
		}
		if err := takeLease(s, lease, []string{workKey(t.ID)}); err != nil {
			return err
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, lease, err
}

// NoteWorkItem adds a note to a claimed item.
func NoteWorkItem(ctx context.Context, a *user.User, ref, note string) (item *WorkItem, err error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, leaseInvalid("note is required")
	}
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error {
		l, err := claimOf(s, t.ID)
		if err != nil {
			return err
		}
		if err := addWorkNote(s, owner, t.ID, l, note); err != nil {
			return err
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// AddWorkItemPR records a pull request of a claimed item; the claim's prs_total counts it. A URL it already has
// changes nothing.
func AddWorkItemPR(ctx context.Context, a *user.User, ref, prURL string) (item *WorkItem, err error) {
	prURL = strings.TrimSpace(prURL)
	if !isHTTPURL(prURL) {
		return nil, leaseInvalid("url must be an http(s) URL")
	}
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, _ *user.User, b *leaseBoard, t *Task) error {
		l, err := claimOf(s, t.ID)
		if err != nil {
			return err
		}
		prs, err := workItemPRs(s, []int64{t.ID})
		if err != nil {
			return err
		}
		if !slices.Contains(prs[t.ID], prURL) {
			l.PrsTotal++
			l.PRURL = prURL
			if _, err := s.ID(l.ID).Cols("prs_total", "pr_url").Update(l); err != nil {
				return err
			}
			if err := addLeaseEvent(s, l.ID, "pr", prURL, l.PrsDone, l.PrsTotal); err != nil {
				return err
			}
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// FinishWorkItem moves a claimed item to Review, keeping its lease held while the deploy runs, or to Done,
// releasing it.
func FinishWorkItem(ctx context.Context, a *user.User, ref, state, note string) (item *WorkItem, err error) {
	return FinishWorkItemWithOptions(ctx, a, ref, &WorkFinishOptions{State: state, Note: note})
}

// FinishWorkItemWithOptions moves a claimed item to Review or Done and passes branch/PR/merge metadata to waiters.
func FinishWorkItemWithOptions(ctx context.Context, a *user.User, ref string, opts *WorkFinishOptions) (item *WorkItem, err error) {
	if opts == nil {
		opts = &WorkFinishOptions{}
	}
	state := strings.TrimSpace(opts.State)
	if state != LeaseStateReview && state != "done" {
		return nil, leaseInvalid(`state must be "review" or "done"`)
	}
	if opts.PRURL != "" && !isHTTPURL(strings.TrimSpace(opts.PRURL)) {
		return nil, leaseInvalid("pr_url must be an http(s) URL")
	}
	note := strings.TrimSpace(opts.Note)
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error {
		l, err := claimOf(s, t.ID)
		if err != nil {
			return err
		}
		if note != "" {
			if err := addWorkNote(s, owner, t.ID, l, note); err != nil {
				return err
			}
		}
		if state == "done" {
			if err := b.move(s, owner, t.ID, workDone); err != nil {
				return err
			}
			if err := endLeaseWithMeta(s, l, LeaseStateReleased, time.Now().UTC(), opts.Branch, opts.PRURL, strings.TrimSpace(opts.MergedSHA)); err != nil {
				return err
			}
		} else {
			if err := b.move(s, owner, t.ID, workReview); err != nil {
				return err
			}
			if err := reviewLeaseWithMeta(s, l, opts.Branch, opts.PRURL); err != nil {
				return err
			}
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// UnclaimWorkItem releases a claimed item's lease and returns the item to Ready.
func UnclaimWorkItem(ctx context.Context, a *user.User, ref, note string) (item *WorkItem, err error) {
	note = strings.TrimSpace(note)
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, owner *user.User, b *leaseBoard, t *Task) error {
		l, err := claimOf(s, t.ID)
		if err != nil {
			return err
		}
		if note != "" {
			if err := addWorkNote(s, owner, t.ID, l, note); err != nil {
				return err
			}
		}
		if err := endLease(s, l, LeaseStateReleased, time.Now()); err != nil {
			return err
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// ClearWorkItemLapse is the owner's "seen" on a lapsed claim: the item stops showing it. The claim's lease keeps
// the lapse on its timeline, with a "cleared" line after it. An item without an uncleared lapse is 409 not_lapsed.
func ClearWorkItemLapse(ctx context.Context, a *user.User, ref string) (item *WorkItem, err error) {
	err = workItemTx(ctx, a, ref, func(s *xorm.Session, _ *user.User, b *leaseBoard, t *Task) error {
		lapses, err := workItemLapses(s, []int64{t.ID})
		if err != nil {
			return err
		}
		l := lapses[t.ID]
		if l == nil {
			return &ErrWorkConflict{Reason: "not_lapsed"}
		}
		if err := addLeaseEvent(s, l.ID, workLapseCleared, "", l.PrsDone, l.PrsTotal); err != nil {
			return err
		}
		item, err = loadWorkItem(s, b, t.ID)
		return err
	})
	return item, err
}

// ---- reading items ----

// workItemLapses is each item's last claim where that claim lapsed and the owner has not cleared it. A claim since
// (held or not) is the last claim, so claiming an item again ends its lapse.
func workItemLapses(s *xorm.Session, taskIDs []int64) (map[int64]*Lease, error) {
	claims := []*Lease{}
	if err := s.In("work_item", taskIDs).OrderBy("id").Find(&claims); err != nil {
		return nil, err
	}
	lapsed := map[int64]*Lease{}
	for _, c := range claims {
		lapsed[c.WorkItem] = c // in id order, so the last claim stays
	}
	ids := []int64{}
	for item, c := range lapsed {
		if c.State != LeaseStateLapsed {
			delete(lapsed, item)
			continue
		}
		ids = append(ids, c.ID)
	}
	if len(ids) == 0 {
		return lapsed, nil
	}
	cleared := []*LeaseEvent{}
	if err := s.Where("kind = ?", workLapseCleared).In("lease_id", ids).Find(&cleared); err != nil {
		return nil, err
	}
	for item, c := range lapsed {
		if slices.ContainsFunc(cleared, func(e *LeaseEvent) bool { return e.LeaseID == c.ID }) {
			delete(lapsed, item)
		}
	}
	return lapsed, nil
}

func loadWorkItem(s *xorm.Session, b *leaseBoard, taskID int64) (*WorkItem, error) {
	t := &Task{}
	has, err := s.ID(taskID).Get(t)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrWorkItemNotFound
	}
	items, err := loadWorkItems(s, b, []*Task{t})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

// workItemRepos is the item's repos: the names of its "repo:<name>" labels.
func workItemRepos(s *xorm.Session, taskID int64) ([]string, error) {
	labels, _, _, err := GetLabelsByTaskIDs(s, []int64{taskID}, nil, -1)
	if err != nil {
		return nil, err
	}
	repos := []string{}
	for _, l := range labels {
		if name, isRepo := strings.CutPrefix(l.Title, workRepoLabelPrefix); isRepo {
			repos = append(repos, name)
		}
	}
	return repos, nil
}

// workItemPRs is each item's pull requests, from the "pr" events of every claim it had, in order.
func workItemPRs(s *xorm.Session, taskIDs []int64) (map[int64][]string, error) {
	prs := map[int64][]string{}
	claims := []*Lease{}
	if err := s.Cols("id", "work_item").In("work_item", taskIDs).Find(&claims); err != nil {
		return nil, err
	}
	if len(claims) == 0 {
		return prs, nil
	}
	itemOf := map[int64]int64{}
	ids := make([]int64, 0, len(claims))
	for _, c := range claims {
		itemOf[c.ID] = c.WorkItem
		ids = append(ids, c.ID)
	}
	evs := []*LeaseEvent{}
	if err := s.Where("kind = ?", "pr").In("lease_id", ids).OrderBy("id").Find(&evs); err != nil {
		return nil, err
	}
	for _, e := range evs {
		item := itemOf[e.LeaseID]
		if !slices.Contains(prs[item], e.Note) {
			prs[item] = append(prs[item], e.Note)
		}
	}
	return prs, nil
}

func loadWorkItems(s *xorm.Session, b *leaseBoard, tasks []*Task) ([]*WorkItem, error) {
	items := make([]*WorkItem, 0, len(tasks))
	if len(tasks) == 0 {
		return items, nil
	}
	ids := make([]int64, 0, len(tasks))
	byID := make(map[int64]*Task, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
		byID[t.ID] = t
	}

	labels, _, _, err := GetLabelsByTaskIDs(s, ids, nil, -1)
	if err != nil {
		return nil, err
	}
	labelsOf := map[int64][]string{}
	for _, l := range labels {
		labelsOf[l.TaskID] = append(labelsOf[l.TaskID], l.Title)
	}

	placed := []*TaskBucket{}
	if err := s.Where("project_view_id = ?", b.viewID).In("task_id", ids).Find(&placed); err != nil {
		return nil, err
	}
	columnOf := map[int64]string{}
	for _, tb := range placed {
		columnOf[tb.TaskID] = strings.ToLower(b.titles[tb.BucketID])
	}

	held := []*Lease{}
	if err := s.In("state", LeaseStateActive, LeaseStateReview).In("work_item", ids).Find(&held); err != nil {
		return nil, err
	}
	claimOf := map[int64]*Lease{}
	for _, l := range held {
		claimOf[l.WorkItem] = l
	}

	prs, err := workItemPRs(s, ids)
	if err != nil {
		return nil, err
	}
	lapses, err := workItemLapses(s, ids)
	if err != nil {
		return nil, err
	}
	if err := addCommentCountToTasks(s, ids, byID); err != nil {
		return nil, err
	}

	for _, t := range tasks {
		description, err := richtext.HTMLToMarkdown(t.Description)
		if err != nil {
			return nil, err
		}
		item := &WorkItem{
			ID:          t.ID,
			Ref:         workRef(t.Index),
			Title:       t.Title,
			Description: description,
			Repos:       []string{},
			Bucket:      columnOf[t.ID],
			Priority:    t.Priority,
			Labels:      []string{},
			URL:         t.GetFrontendURL(),
			Prs:         []string{},
			CreatedAt:   t.Created.UTC(),
			UpdatedAt:   t.Updated.UTC(),
		}
		for _, title := range labelsOf[t.ID] {
			item.Labels = append(item.Labels, title)
			if name, isRepo := strings.CutPrefix(title, workRepoLabelPrefix); isRepo {
				item.Repos = append(item.Repos, name)
			}
		}
		if !t.DueDate.IsZero() {
			due := t.DueDate.UTC()
			item.Due = &due
		}
		if l := claimOf[t.ID]; l != nil {
			item.Claim = &WorkClaim{
				Holder:    l.Holder,
				Paths:     normalizedOrWildcard(l.Paths),
				Branch:    l.Branch,
				PRURL:     l.PRURL,
				ThreadID:  l.ThreadID,
				ThreadURL: l.ThreadURL,
				LeaseID:   l.ID,
				ExpiresAt: l.ExpiresAt.UTC(),
				CreatedAt: l.CreatedAt.UTC(),
			}
		} else if l := lapses[t.ID]; l != nil {
			// A claim lapses when its time runs out, however late a call notices it.
			item.Lapsed = &WorkLapse{
				Holder:    l.Holder,
				ThreadURL: l.ThreadURL,
				LeaseID:   l.ID,
				LapsedAt:  l.ExpiresAt.UTC(),
				PrsDone:   l.PrsDone,
				PrsTotal:  l.PrsTotal,
			}
		}
		if p := prs[t.ID]; p != nil {
			item.Prs = p
		}
		if t.CommentCount != nil {
			item.NotesCount = *t.CommentCount
		}
		items = append(items, item)
	}
	return items, nil
}
