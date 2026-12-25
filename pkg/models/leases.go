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

// Fork (lsannicolas/vikunja): agent leases. Agents hold a set of repositories for a
// while; at any instant a repo is held by at most one lease. Every call runs in one
// transaction that also lapses stale leases and keeps the "Agent leases" board in sync.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/events"
	"code.vikunja.io/api/pkg/user"

	"xorm.io/xorm"
	"xorm.io/xorm/schemas"
)

const (
	LeaseStateActive   = "active"
	LeaseStateReview   = "review"
	LeaseStateReleased = "released"
	LeaseStateLapsed   = "lapsed"
	LeaseStateWaiting  = "waiting"

	WaiterStateWaiting     = "waiting"
	WaiterStateReadyToWake = "ready_to_wake"
	WaiterStateNotified    = "notified"
	// waiterFilterOpen lists the waiters still on the board: waiting and ready_to_wake.
	waiterFilterOpen = "open"

	WakeOnMerge  = "merge"
	WakeOnReview = "review"

	LeaseDefaultTTLMinutes = 240
	LeaseMaxTTLMinutes     = 480
	LeaseBoardTitle        = "Agent leases"
)

// The board's columns, in order. The last one is the kanban view's done bucket.
const (
	leaseBucketWaiting = "Waiting"
	leaseBucketLeased  = "Leased"
	leaseBucketReview  = "Review"
	leaseBucketDone    = "Done"
)

var leaseBucketTitles = []string{leaseBucketWaiting, leaseBucketLeased, leaseBucketReview, leaseBucketDone}

var (
	leaseRepoName  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	leaseSweepName = regexp.MustCompile(`^[A-Za-z0-9._/-]{0,100}$`)
)

// LeaseSweep names the sweep a lease belongs to ("" when it is not one). The contract
// leaves its type open, so a JSON true is taken as an unnamed sweep ("sweep").
type LeaseSweep string

func (w *LeaseSweep) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch x := v.(type) {
	case nil:
		*w = ""
	case bool:
		*w = ""
		if x {
			*w = "sweep"
		}
	case string:
		*w = LeaseSweep(strings.TrimSpace(x))
	default:
		return fmt.Errorf("sweep must be a name or a boolean")
	}
	return nil
}

// Lease represents an exclusive repository or feature-scoped reservation, or a single work item claim.
type Lease struct {
	ID        int64      `xorm:"bigint autoincr not null unique pk" json:"id"`
	OwnerID   int64      `xorm:"bigint not null index" json:"-"`
	Holder    string     `xorm:"varchar(250) not null" json:"holder"`
	Title     string     `xorm:"text not null" json:"title"`
	Repos     []string   `xorm:"json not null" json:"repos"`
	Paths     []string   `xorm:"json null" json:"paths"`
	Branch    string     `xorm:"varchar(250) not null default ''" json:"branch,omitempty"`
	PRURL     string     `xorm:"text null 'pr_url'" json:"pr_url,omitempty"`
	Sweep     LeaseSweep `xorm:"varchar(100) not null default ''" json:"sweep"`
	ThreadID  string     `xorm:"varchar(250) not null default '' 'thread_id'" json:"thread_id,omitempty"`
	ThreadURL string     `xorm:"text null 'thread_url'" json:"thread_url"`
	State     string     `xorm:"varchar(20) not null index" json:"state"`
	ExpiresAt time.Time  `xorm:"datetime not null index" json:"expires_at"`
	EndedAt   *time.Time `xorm:"datetime null" json:"ended_at,omitempty"`
	PrsDone   int64      `xorm:"bigint not null default 0" json:"prs_done"`
	PrsTotal  int64      `xorm:"bigint not null default 0" json:"prs_total"`
	Note      string     `xorm:"text null" json:"note"`
	TaskID    int64      `xorm:"bigint not null default 0" json:"task_id"`
	// WorkItem is set on a claim (docs/work.md): the claimed task, whose own card is the lease's card.
	WorkItem  int64     `xorm:"bigint not null default 0 index" json:"work_item"`
	CreatedAt time.Time `xorm:"created not null" json:"created_at"`
	UpdatedAt time.Time `xorm:"updated not null" json:"updated_at"`

	Events []*LeaseEvent `xorm:"-" json:"events"`
}

func (*Lease) TableName() string { return "leases" }

// LeaseRepo exists only while its repo is held, so its unique index is the invariant.
type LeaseRepo struct {
	ID      int64  `xorm:"bigint autoincr not null unique pk" json:"-"`
	Repo    string `xorm:"varchar(250) not null unique" json:"repo"`
	LeaseID int64  `xorm:"bigint not null index" json:"lease_id"`
}

func (*LeaseRepo) TableName() string { return "lease_repos" }

// LeaseEvent is one line of a lease's timeline.
type LeaseEvent struct {
	ID       int64     `xorm:"bigint autoincr not null unique pk" json:"-"`
	LeaseID  int64     `xorm:"bigint not null index" json:"-"`
	Kind     string    `xorm:"varchar(20) not null" json:"kind"`
	Note     string    `xorm:"text null" json:"note"`
	PrsDone  int64     `xorm:"bigint not null default 0" json:"prs_done"`
	PrsTotal int64     `xorm:"bigint not null default 0" json:"prs_total"`
	Created  time.Time `xorm:"created not null" json:"created_at"`
}

func (*LeaseEvent) TableName() string { return "lease_events" }

// LeaseWaiter is a parked request for repos or feature paths someone else holds.
type LeaseWaiter struct {
	ID                 int64      `xorm:"bigint autoincr not null unique pk" json:"id"`
	OwnerID            int64      `xorm:"bigint not null index" json:"-"`
	Holder             string     `xorm:"varchar(250) not null" json:"holder"`
	Title              string     `xorm:"text not null" json:"title"`
	Repos              []string   `xorm:"json not null" json:"repos"`
	Paths              []string   `xorm:"json null" json:"paths"`
	ThreadID           string     `xorm:"varchar(250) not null default '' 'thread_id'" json:"thread_id,omitempty"`
	ThreadURL          string     `xorm:"text null 'thread_url'" json:"thread_url"`
	BlockedByLeaseID   int64      `xorm:"bigint not null default 0 'blocked_by_lease_id'" json:"blocked_by_lease_id,omitempty"`
	BlockedBySessionID int64      `xorm:"bigint not null default 0 'blocked_by_session_id'" json:"blocked_by_session_id,omitempty"`
	WakeOn             string     `xorm:"varchar(20) not null default 'merge' 'wake_on'" json:"wake_on"`
	Note               string     `xorm:"text null" json:"note,omitempty"`
	State              string     `xorm:"varchar(20) not null default 'waiting' index 'state'" json:"state"`
	WakeReason         string     `xorm:"varchar(40) not null default '' 'wake_reason'" json:"wake_reason,omitempty"`
	WakeBranch         string     `xorm:"varchar(250) not null default '' 'wake_branch'" json:"wake_branch,omitempty"`
	WakePRURL          string     `xorm:"text null 'wake_pr_url'" json:"wake_pr_url,omitempty"`
	WakeSHA            string     `xorm:"varchar(64) not null default '' 'wake_sha'" json:"wake_sha,omitempty"`
	ReadyAt            *time.Time `xorm:"datetime null 'ready_at'" json:"ready_at,omitempty"`
	NotifiedAt         *time.Time `xorm:"datetime null 'notified_at'" json:"notified_at,omitempty"`
	TaskID             int64      `xorm:"bigint not null default 0" json:"task_id"`
	CreatedAt          time.Time  `xorm:"created not null" json:"created_at"`
}

func (*LeaseWaiter) TableName() string { return "lease_waiters" }

// LeaseRequest is the body of POST /leases and POST /leases/waiters.
type LeaseRequest struct {
	Holder             string     `json:"holder"`
	Title              string     `json:"title"`
	Repos              []string   `json:"repos"`
	Paths              []string   `json:"paths"`
	Branch             string     `json:"branch"`
	PRURL              string     `json:"pr_url"`
	Sweep              LeaseSweep `json:"sweep"`
	TTLMinutes         int        `json:"ttl_minutes"`
	ThreadID           string     `json:"thread_id"`
	ThreadURL          string     `json:"thread_url"`
	BlockedByLeaseID   int64      `json:"blocked_by_lease_id"`
	BlockedBySessionID int64      `json:"blocked_by_session_id"`
	WakeOn             string     `json:"wake_on"`
	Note               string     `json:"note"`
}

// LeaseUpdate is the body of PATCH /leases/:id for narrowing scope or updating branch/PR/thread metadata.
type LeaseUpdate struct {
	Title     *string  `json:"title"`
	Paths     []string `json:"paths"`
	Branch    *string  `json:"branch"`
	PRURL     *string  `json:"pr_url"`
	ThreadID  *string  `json:"thread_id"`
	ThreadURL *string  `json:"thread_url"`
}

// LeaseReleaseOptions is the optional JSON body of DELETE /leases/:id.
type LeaseReleaseOptions struct {
	State     string `json:"state"`
	Branch    string `json:"branch"`
	PRURL     string `json:"pr_url"`
	MergedSHA string `json:"merged_sha"`
	Note      string `json:"note"`
}

// LeaseConflict names a repo or path scope someone else holds.
type LeaseConflict struct {
	Repo      string    `json:"repo"`
	LeaseID   int64     `json:"lease_id"`
	Holder    string    `json:"holder"`
	Title     string    `json:"title"`
	Paths     []string  `json:"paths,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	ThreadID  string    `json:"thread_id,omitempty"`
	ThreadURL string    `json:"thread_url,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ErrLeaseConflict is returned when any requested repo is held; nothing was taken.
type ErrLeaseConflict struct {
	Conflicts []LeaseConflict `json:"conflicts"`
}

func (e *ErrLeaseConflict) Error() string {
	return fmt.Sprintf("%d requested repos are held by other leases", len(e.Conflicts))
}

// ErrLeaseInvalid is bad input (400).
type ErrLeaseInvalid struct{ Message string }

func (e *ErrLeaseInvalid) Error() string { return e.Message }

var (
	// ErrLeaseNotFound: no such lease or waiter for this owner (404).
	ErrLeaseNotFound = errors.New("lease not found")
	// ErrLeaseGone: the lease was already released or lapsed (410).
	ErrLeaseGone = errors.New("lease already released or lapsed")
)

func leaseInvalid(format string, args ...any) error {
	return &ErrLeaseInvalid{Message: fmt.Sprintf(format, args...)}
}

func normalizedOrWildcard(paths []string) []string {
	if len(paths) == 0 {
		return []string{"*"}
	}
	return paths
}

func isRepoWide(paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	return slices.Contains(paths, "*")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func reposIntersect(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

func validateScopedPaths(repos []string, rawPaths []string, sweep LeaseSweep) ([]string, error) {
	paths, err := normalizeSessionPaths(rawPaths)
	if err != nil {
		return nil, err
	}
	if !isRepoWide(paths) && (len(repos) != 1 || sweep != "") {
		return nil, leaseInvalid("paths can only be scoped on a single non-sweep repository")
	}
	return paths, nil
}

func validateLeaseRequest(r *LeaseRequest, waiter bool) error {
	r.Holder = strings.TrimSpace(r.Holder)
	r.Title = strings.TrimSpace(r.Title)
	r.Branch = strings.TrimSpace(r.Branch)
	r.PRURL = strings.TrimSpace(r.PRURL)
	r.ThreadID = strings.TrimSpace(r.ThreadID)
	r.ThreadURL = strings.TrimSpace(r.ThreadURL)
	r.Note = strings.TrimSpace(r.Note)
	if r.Holder == "" || len(r.Holder) > 250 {
		return leaseInvalid("holder is required (at most 250 characters)")
	}
	if r.Title == "" {
		return leaseInvalid("title is required")
	}
	if len(r.Repos) == 0 {
		return leaseInvalid("repos must not be empty")
	}
	if err := validateRepos(r.Repos); err != nil {
		return err
	}
	paths, err := validateScopedPaths(r.Repos, r.Paths, r.Sweep)
	if err != nil {
		return err
	}
	r.Paths = paths
	if !leaseSweepName.MatchString(string(r.Sweep)) {
		return leaseInvalid("sweep must be a short name (letters, digits, . _ / -)")
	}
	if r.PRURL != "" && !isHTTPURL(r.PRURL) {
		return leaseInvalid("pr_url must be an http(s) URL")
	}
	if r.ThreadURL != "" && !isHTTPURL(r.ThreadURL) {
		return leaseInvalid("thread_url must be an http(s) URL")
	}
	if waiter {
		r.WakeOn = strings.TrimSpace(r.WakeOn)
		if r.WakeOn == "" {
			r.WakeOn = WakeOnMerge
		}
		if r.WakeOn != WakeOnMerge && r.WakeOn != WakeOnReview {
			return leaseInvalid(`wake_on must be "merge" or "review"`)
		}
		return nil
	}
	return validateTTL(&r.TTLMinutes)
}

// validateRepos refuses names that are not bare GitHub repository names, and names listed twice.
func validateRepos(repos []string) error {
	seen := map[string]bool{}
	for _, repo := range repos {
		if !leaseRepoName.MatchString(repo) {
			return leaseInvalid("repo %q is not a bare GitHub repository name", repo)
		}
		if seen[repo] {
			return leaseInvalid("repo %q is listed twice", repo)
		}
		seen[repo] = true
	}
	return nil
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func validateTTL(ttl *int) error {
	if *ttl == 0 {
		*ttl = LeaseDefaultTTLMinutes
	}
	if *ttl < 1 || *ttl > LeaseMaxTTLMinutes {
		return leaseInvalid("ttl_minutes must be between 1 and %d", LeaseMaxTTLMinutes)
	}
	return nil
}

// leaseOwner is the user whose board the caller writes to: a bot's owner, else the caller.
func leaseOwner(s *xorm.Session, a *user.User) (*user.User, error) {
	u, err := user.GetUserByID(s, a.ID)
	if err != nil || !u.IsBot() {
		return u, err
	}
	return user.GetUserByID(s, u.BotOwnerID)
}

func isLeaseRetryable(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, m := range []string{
		"database is locked", "database table is locked", "sqlite_busy", "sqlite_locked", // SQLite
		"unique constraint failed", "duplicate key value", "duplicate entry", // a racing acquire won
		"could not serialize", "deadlock", // PostgreSQL, MySQL
	} {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}

// leaseTx runs fn in its own transaction, retrying while SQLite is busy or a racing
// acquire took a repo first (the retry then sees the holder and returns a 409).
func leaseTx(ctx context.Context, a *user.User, fn func(s *xorm.Session, owner *user.User) error) error {
	var err error
	for attempt := 0; attempt < 40; attempt++ {
		s := db.NewSession()
		err = leaseTxOnce(s, a, fn)
		if err == nil {
			err = s.Commit()
		}
		if err != nil {
			_ = s.Rollback()
			events.CleanupPending(s)
		} else {
			events.DispatchPending(ctx, s)
		}
		s.Close()
		if err == nil || !isLeaseRetryable(err) {
			return err
		}
		time.Sleep(time.Duration(2+rand.IntN(10*(attempt+1))) * time.Millisecond) //nolint:gosec // backoff jitter, not a secret
	}
	return err
}

func leaseTxOnce(s *xorm.Session, a *user.User, fn func(s *xorm.Session, owner *user.User) error) error {
	// Serialize task and maintenance acquisitions before the first read. They use
	// different unique keys, so racing writers must see the preceding decision.
	if db.Type() == schemas.SQLITE {
		if _, err := s.Exec("UPDATE leases SET state = state WHERE id = 0"); err != nil {
			return err
		}
	} else {
		// A transient unique key (outside the repo and work namespaces) locks
		// concurrent writers until commit. Neither insert nor delete survives.
		const guard = "!lease-transaction"
		if _, err := s.Insert(&LeaseRepo{Repo: guard}); err != nil {
			return err
		}
		if _, err := s.Where("repo = ?", guard).Delete(&LeaseRepo{}); err != nil {
			return err
		}
	}
	owner, err := leaseOwner(s, a)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := lapseLeases(s, now); err != nil {
		return err
	}
	if err := lapseAgentSessions(s, now); err != nil {
		return err
	}
	return fn(s, owner)
}

// lapseLeases ends every held lease whose time has run out. It ends at its expires_at, when it lapsed, not when this
// call noticed: lapses are found only inside lease and work calls, which may come hours later.
func lapseLeases(s *xorm.Session, now time.Time) error {
	held := []*Lease{}
	if err := s.In("state", LeaseStateActive, LeaseStateReview).Find(&held); err != nil {
		return err
	}
	for _, l := range held {
		if l.ExpiresAt.After(now) {
			continue
		}
		if err := endLease(s, l, LeaseStateLapsed, l.ExpiresAt); err != nil {
			return err
		}
	}
	return nil
}

// endLease ends a held lease at the given time; its timeline's last line carries the same time.
func endLease(s *xorm.Session, l *Lease, state string, at time.Time) error {
	return endLeaseWithMeta(s, l, state, at, "", "", "")
}

func endLeaseWithMeta(s *xorm.Session, l *Lease, state string, at time.Time, branch, prURL, mergedSHA string) error {
	if _, err := s.Where("lease_id = ?", l.ID).Delete(&LeaseRepo{}); err != nil {
		return err
	}
	l.State = state
	l.EndedAt = &at
	cols := []string{"state", "ended_at"}
	if b := strings.TrimSpace(branch); b != "" {
		l.Branch = b
		cols = append(cols, "branch")
	}
	if p := strings.TrimSpace(prURL); p != "" {
		l.PRURL = p
		cols = append(cols, "pr_url")
	}
	if _, err := s.ID(l.ID).Cols(cols...).Update(l); err != nil {
		return err
	}
	ended := &LeaseEvent{LeaseID: l.ID, Kind: state, PrsDone: l.PrsDone, PrsTotal: l.PrsTotal, Created: at}
	if _, err := s.NoAutoTime().Insert(ended); err != nil {
		return err
	}
	if err := syncLeaseCard(s, l); err != nil {
		return err
	}
	return wakeWaitersForLease(s, l, state, branch, prURL, mergedSHA, at)
}

func addLeaseEvent(s *xorm.Session, leaseID int64, kind, note string, done, total int64) error {
	_, err := s.Insert(&LeaseEvent{LeaseID: leaseID, Kind: kind, Note: note, PrsDone: done, PrsTotal: total})
	return err
}

// AcquireLease takes every requested repo (or feature path scope on one repo) or none of them.
func AcquireLease(ctx context.Context, a *user.User, r *LeaseRequest) (lease *Lease, err error) {
	if err := validateLeaseRequest(r, false); err != nil {
		return nil, err
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		if err := checkReposFree(s, r.Repos, r.Paths, false, 0); err != nil {
			return err
		}
		lease = &Lease{
			OwnerID:   owner.ID,
			Holder:    r.Holder,
			Title:     r.Title,
			Repos:     r.Repos,
			Paths:     r.Paths,
			Branch:    r.Branch,
			PRURL:     r.PRURL,
			Sweep:     r.Sweep,
			ThreadID:  r.ThreadID,
			ThreadURL: r.ThreadURL,
			State:     LeaseStateActive,
			ExpiresAt: leaseEnd(r.TTLMinutes),
		}
		var keys []string
		if isRepoWide(r.Paths) || r.Sweep != "" {
			keys = r.Repos
		}
		return takeLease(s, lease, keys)
	})
	return lease, err
}

func leaseEnd(ttlMinutes int) time.Time {
	return time.Now().Add(time.Duration(ttlMinutes) * time.Minute).UTC().Truncate(time.Second)
}

// Read the declared repositories, including pre-upgrade claims that still have repo keys.
// leaseTx lapses stale entries and serializes writers before either kind of acquisition.
func currentRepoLeases(s *xorm.Session) ([]*Lease, error) {
	var held []*Lease
	err := s.In("state", LeaseStateActive, LeaseStateReview).Asc("id").Find(&held)
	for _, l := range held {
		l.Paths = normalizedOrWildcard(l.Paths)
	}
	return held, err
}

// Two tasks can coexist. Explicit reservations conflict when repos and paths overlap.
func checkReposFree(s *xorm.Session, repos, paths []string, claiming bool, excludeLeaseID int64) error {
	if len(repos) == 0 {
		return nil
	}
	held, err := currentRepoLeases(s)
	if err != nil {
		return err
	}
	reqPaths := normalizedOrWildcard(paths)
	conflict := &ErrLeaseConflict{}
	for _, repo := range repos {
		for _, other := range held {
			if other.ID == excludeLeaseID {
				continue
			}
			if claiming && other.WorkItem > 0 && other.Sweep == "" {
				continue
			}
			if !slices.Contains(other.Repos, repo) {
				continue
			}
			otherPaths := normalizedOrWildcard(other.Paths)
			if !PathsOverlap(reqPaths, otherPaths) {
				continue
			}
			conflict.Conflicts = append(conflict.Conflicts, LeaseConflict{
				Repo: repo, LeaseID: other.ID, Holder: other.Holder,
				Title: other.Title, Paths: otherPaths, Branch: other.Branch,
				ThreadID: other.ThreadID, ThreadURL: other.ThreadURL,
				ExpiresAt: other.ExpiresAt,
			})
		}
	}
	if len(conflict.Conflicts) == 0 {
		return nil
	}
	return conflict
}

// UpdateLease updates a held lease's paths, branch, PR URL, thread metadata, or title.
// Widening paths re-checks conflicts; narrowing paths frees matching waiters.
func UpdateLease(ctx context.Context, a *user.User, id int64, u *LeaseUpdate) (lease *Lease, err error) {
	if u.PRURL != nil && strings.TrimSpace(*u.PRURL) != "" && !isHTTPURL(strings.TrimSpace(*u.PRURL)) {
		return nil, leaseInvalid("pr_url must be an http(s) URL")
	}
	if u.ThreadURL != nil && strings.TrimSpace(*u.ThreadURL) != "" && !isHTTPURL(strings.TrimSpace(*u.ThreadURL)) {
		return nil, leaseInvalid("thread_url must be an http(s) URL")
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		l, err := getOwnedLease(s, owner, id)
		if err != nil {
			return err
		}
		if !isHeld(l) {
			return ErrLeaseGone
		}
		l.Paths = normalizedOrWildcard(l.Paths)
		cols := []string{}
		pathsChanged := false
		if u.Title != nil {
			t := strings.TrimSpace(*u.Title)
			if t == "" {
				return leaseInvalid("title must not be empty")
			}
			l.Title = t
			cols = append(cols, "title")
		}
		if u.Branch != nil {
			l.Branch = strings.TrimSpace(*u.Branch)
			cols = append(cols, "branch")
		}
		if u.PRURL != nil {
			l.PRURL = strings.TrimSpace(*u.PRURL)
			cols = append(cols, "pr_url")
		}
		if u.ThreadID != nil {
			l.ThreadID = strings.TrimSpace(*u.ThreadID)
			cols = append(cols, "thread_id")
		}
		if u.ThreadURL != nil {
			l.ThreadURL = strings.TrimSpace(*u.ThreadURL)
			cols = append(cols, "thread_url")
		}
		if u.Paths != nil {
			newPaths, err := validateScopedPaths(l.Repos, u.Paths, l.Sweep)
			if err != nil {
				return err
			}
			isTaskClaim := l.WorkItem > 0 && l.Sweep == ""
			if err := checkReposFree(s, l.Repos, newPaths, isTaskClaim, l.ID); err != nil {
				return err
			}
			wasWide := isRepoWide(l.Paths)
			nowWide := isRepoWide(newPaths)
			l.Paths = newPaths
			cols = append(cols, "paths")
			pathsChanged = true
			if !isTaskClaim && l.Sweep == "" && wasWide != nowWide {
				if _, err := s.Where("lease_id = ?", l.ID).Delete(&LeaseRepo{}); err != nil {
					return err
				}
				if nowWide {
					for _, repo := range l.Repos {
						if _, err := s.Insert(&LeaseRepo{Repo: repo, LeaseID: l.ID}); err != nil {
							return err
						}
					}
				}
			}
		}
		if len(cols) > 0 {
			if _, err := s.ID(l.ID).Cols(cols...).Update(l); err != nil {
				return err
			}
		}
		if pathsChanged {
			note := "paths: " + strings.Join(l.Paths, ", ")
			if err := addLeaseEvent(s, l.ID, "scoped", note, l.PrsDone, l.PrsTotal); err != nil {
				return err
			}
			if err := wakeUnblockedWaitersForRepos(s, owner.ID, l.Repos, "scope_narrowed", l.Branch, l.PRURL, "", time.Now().UTC()); err != nil {
				return err
			}
		}
		if err := syncLeaseCard(s, l); err != nil {
			return err
		}
		lease = l
		return addLeaseEvents(s, []*Lease{lease})
	})
	return lease, err
}

// takeLease holds repository keys for exclusive reservations or one item key for a task.
// A racing acquire that took a key first fails the unique index, and leaseTx retries.
func takeLease(s *xorm.Session, l *Lease, keys []string) error {
	if _, err := s.Insert(l); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := s.Insert(&LeaseRepo{Repo: key, LeaseID: l.ID}); err != nil {
			return err
		}
	}
	if err := addLeaseEvent(s, l.ID, "acquired", "", 0, 0); err != nil {
		return err
	}
	if err := syncLeaseCard(s, l); err != nil {
		return err
	}
	return addLeaseEvents(s, []*Lease{l})
}

// getOwnedLease loads a lease of this owner; someone else's lease is reported as missing.
func getOwnedLease(s *xorm.Session, owner *user.User, id int64) (*Lease, error) {
	l := &Lease{}
	has, err := s.ID(id).Get(l)
	if err != nil {
		return nil, err
	}
	if !has || l.OwnerID != owner.ID {
		return nil, ErrLeaseNotFound
	}
	return l, nil
}

func isHeld(l *Lease) bool { return l.State == LeaseStateActive || l.State == LeaseStateReview }

// RenewLease moves a held lease's end to ttl minutes from now.
func RenewLease(ctx context.Context, a *user.User, id int64, ttl int) (lease *Lease, err error) {
	if err := validateTTL(&ttl); err != nil {
		return nil, err
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		l, err := getOwnedLease(s, owner, id)
		if err != nil {
			return err
		}
		if !isHeld(l) {
			return ErrLeaseGone
		}
		l.ExpiresAt = leaseEnd(ttl)
		if _, err := s.ID(l.ID).Cols("expires_at").Update(l); err != nil {
			return err
		}
		if err := addLeaseEvent(s, l.ID, "renewed", "", l.PrsDone, l.PrsTotal); err != nil {
			return err
		}
		lease = l
		if err := syncLeaseCard(s, l); err != nil {
			return err
		}
		return addLeaseEvents(s, []*Lease{l})
	})
	return lease, err
}

// LeaseProgress is the body of POST /leases/{id}/progress.
type LeaseProgress struct {
	Note     string `json:"note"`
	PrsDone  *int64 `json:"prs_done"`
	PrsTotal *int64 `json:"prs_total"`
}

// ReportLeaseProgress appends a note to a held lease's timeline.
func ReportLeaseProgress(ctx context.Context, a *user.User, id int64, p *LeaseProgress) (lease *Lease, err error) {
	p.Note = strings.TrimSpace(p.Note)
	if p.Note == "" {
		return nil, leaseInvalid("note is required")
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		l, err := getOwnedLease(s, owner, id)
		if err != nil {
			return err
		}
		if !isHeld(l) {
			return ErrLeaseGone
		}
		if p.PrsDone != nil {
			l.PrsDone = *p.PrsDone
		}
		if p.PrsTotal != nil {
			l.PrsTotal = *p.PrsTotal
		}
		if l.PrsDone < 0 || l.PrsTotal < 0 || (l.PrsTotal > 0 && l.PrsDone > l.PrsTotal) {
			return leaseInvalid("prs_done must be between 0 and prs_total")
		}
		l.Note = p.Note
		if _, err := s.ID(l.ID).Cols("note", "prs_done", "prs_total").Update(l); err != nil {
			return err
		}
		if err := addLeaseEvent(s, l.ID, "progress", p.Note, l.PrsDone, l.PrsTotal); err != nil {
			return err
		}
		lease = l
		if err := syncLeaseCard(s, l); err != nil {
			return err
		}
		return addLeaseEvents(s, []*Lease{l})
	})
	return lease, err
}

// ReleaseLease ends a lease ("released", the default) or parks it in Review, where
// its repos stay held until a later release. Releasing an ended lease does nothing.
func ReleaseLease(ctx context.Context, a *user.User, id int64, state string) error {
	return ReleaseLeaseWithOptions(ctx, a, id, &LeaseReleaseOptions{State: state})
}

// ReleaseLeaseWithOptions ends or reviews a lease and records optional branch/PR/merge metadata for waiters.
func ReleaseLeaseWithOptions(ctx context.Context, a *user.User, id int64, opts *LeaseReleaseOptions) error {
	if opts == nil {
		opts = &LeaseReleaseOptions{}
	}
	state := strings.TrimSpace(opts.State)
	if state == "" {
		state = LeaseStateReleased
	}
	if state != LeaseStateReleased && state != LeaseStateReview {
		return leaseInvalid(`state must be "released" or "review"`)
	}
	if opts.PRURL != "" && !isHTTPURL(strings.TrimSpace(opts.PRURL)) {
		return leaseInvalid("pr_url must be an http(s) URL")
	}
	return leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		l, err := getOwnedLease(s, owner, id)
		if err != nil {
			return err
		}
		if !isHeld(l) {
			return nil
		}
		if state == LeaseStateReleased {
			return endLeaseWithMeta(s, l, LeaseStateReleased, time.Now().UTC(), opts.Branch, opts.PRURL, strings.TrimSpace(opts.MergedSHA))
		}
		return reviewLeaseWithMeta(s, l, opts.Branch, opts.PRURL)
	})
}

// reviewLease parks a held lease in review; its repos stay held until it is released.
func reviewLease(s *xorm.Session, l *Lease) error {
	return reviewLeaseWithMeta(s, l, "", "")
}

func reviewLeaseWithMeta(s *xorm.Session, l *Lease, branch, prURL string) error {
	cols := []string{}
	changedToReview := l.State != LeaseStateReview
	if changedToReview {
		l.State = LeaseStateReview
		cols = append(cols, "state")
	}
	if b := strings.TrimSpace(branch); b != "" {
		l.Branch = b
		cols = append(cols, "branch")
	}
	if p := strings.TrimSpace(prURL); p != "" {
		l.PRURL = p
		cols = append(cols, "pr_url")
	}
	if len(cols) > 0 {
		if _, err := s.ID(l.ID).Cols(cols...).Update(l); err != nil {
			return err
		}
	}
	if changedToReview {
		if err := addLeaseEvent(s, l.ID, LeaseStateReview, "", l.PrsDone, l.PrsTotal); err != nil {
			return err
		}
		if err := syncLeaseCard(s, l); err != nil {
			return err
		}
		return wakeWaitersForLease(s, l, LeaseStateReview, branch, prURL, "", time.Now().UTC())
	}
	return nil
}

// LeaseList is the answer of GET /leases: leases, or waiters for state=waiting.
type LeaseList struct {
	Leases  []*Lease
	Waiters []*LeaseWaiter
}

// ListLeases returns the owner's held ("active", which includes review), ended
// ("done", the last 100) or waiting leases, lapsing stale ones first.
func ListLeases(ctx context.Context, a *user.User, state string) (list *LeaseList, err error) {
	if state == "" {
		state = "active"
	}
	if state != "active" && state != LeaseStateWaiting && state != "done" {
		return nil, leaseInvalid(`state must be "active", "waiting" or "done"`)
	}
	list = &LeaseList{Leases: []*Lease{}, Waiters: []*LeaseWaiter{}}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		if state == LeaseStateWaiting {
			list.Waiters = list.Waiters[:0]
			if err := s.Where("owner_id = ? AND (state = ? OR state = '')", owner.ID, WaiterStateWaiting).OrderBy("id").Find(&list.Waiters); err != nil {
				return err
			}
			for _, w := range list.Waiters {
				normalizeWaiterDefaults(w)
			}
			return nil
		}
		list.Leases = list.Leases[:0]
		q := s.Where("owner_id = ?", owner.ID)
		if state == "active" {
			q = q.In("state", LeaseStateActive, LeaseStateReview).OrderBy("id")
		} else {
			q = q.In("state", LeaseStateReleased, LeaseStateLapsed).OrderBy("id DESC").Limit(100)
		}
		if err := q.Find(&list.Leases); err != nil {
			return err
		}
		for _, l := range list.Leases {
			l.Paths = normalizedOrWildcard(l.Paths)
		}
		return addLeaseEvents(s, list.Leases)
	})
	return list, err
}

func addLeaseEvents(s *xorm.Session, leases []*Lease) error {
	if len(leases) == 0 {
		return nil
	}
	byID := map[int64]*Lease{}
	ids := []int64{}
	for _, l := range leases {
		l.Events = []*LeaseEvent{}
		byID[l.ID] = l
		ids = append(ids, l.ID)
	}
	evs := []*LeaseEvent{}
	if err := s.In("lease_id", ids).OrderBy("id").Find(&evs); err != nil {
		return err
	}
	for _, e := range evs {
		byID[e.LeaseID].Events = append(byID[e.LeaseID].Events, e)
	}
	return nil
}

func normalizeWaiterDefaults(w *LeaseWaiter) {
	w.Paths = normalizedOrWildcard(w.Paths)
	if w.State == "" {
		w.State = WaiterStateWaiting
	}
	if w.WakeOn == "" {
		w.WakeOn = WakeOnMerge
	}
}

// ownWork reports whether a lease or session belongs to the waiter's own thread. It must not keep that thread asleep.
func (w *LeaseWaiter) ownWork(threadID string) bool {
	return w.ThreadID != "" && w.ThreadID == threadID
}

// hasActiveBlockerForWaiter reports whether another thread's active lease or session still overlaps the waiter's scope.
// Work in review only blocks a waiter that waits for the merge, whatever event made the caller ask.
func hasActiveBlockerForWaiter(s *xorm.Session, w *LeaseWaiter) (bool, error) {
	wPaths := normalizedOrWildcard(w.Paths)
	held, err := currentRepoLeases(s)
	if err != nil {
		return false, err
	}
	for _, l := range held {
		if (w.WakeOn == WakeOnReview && l.State == LeaseStateReview) || w.ownWork(l.ThreadID) {
			continue
		}
		if reposIntersect(w.Repos, l.Repos) && PathsOverlap(wPaths, normalizedOrWildcard(l.Paths)) {
			return true, nil
		}
	}
	activeSessions := []*AgentSession{}
	if err := s.Where("state = ?", AgentSessionStateActive).Find(&activeSessions); err != nil {
		return false, err
	}
	for _, sess := range activeSessions {
		if w.ownWork(sess.ThreadID) {
			continue
		}
		if slices.Contains(w.Repos, sess.Repo) && PathsOverlap(wPaths, normalizedOrWildcard(sess.Paths)) {
			return true, nil
		}
	}
	return false, nil
}

func markWaiterReady(s *xorm.Session, w *LeaseWaiter, reason, branch, prURL, sha string, at time.Time) error {
	w.State = WaiterStateReadyToWake
	w.WakeReason = reason
	w.WakeBranch = strings.TrimSpace(branch)
	w.WakePRURL = strings.TrimSpace(prURL)
	w.WakeSHA = strings.TrimSpace(sha)
	w.ReadyAt = &at
	_, err := s.ID(w.ID).Cols("state", "wake_reason", "wake_branch", "wake_pr_url", "wake_sha", "ready_at").Update(w)
	return err
}

// readyIfUnblocked marks a new waiter ready when what it waits for has already happened. Its blocker can end between
// the agent's 409 and its park, and no later release would wake it.
func readyIfUnblocked(s *xorm.Session, w *LeaseWaiter, at time.Time) error {
	onReview := w.WakeOn == WakeOnReview
	reason, branch, prURL := LeaseStateReleased, "", ""
	switch {
	case w.BlockedByLeaseID != 0:
		l := &Lease{}
		has, err := s.ID(w.BlockedByLeaseID).Get(l)
		if err != nil {
			return err
		}
		if has && isHeld(l) && (!onReview || l.State != LeaseStateReview) {
			return nil
		}
		if has && l.OwnerID == w.OwnerID {
			reason, branch, prURL = l.State, l.Branch, l.PRURL
		}
	case w.BlockedBySessionID != 0:
		sess := &AgentSession{}
		has, err := s.ID(w.BlockedBySessionID).Get(sess)
		if err != nil {
			return err
		}
		if has && sess.State == AgentSessionStateActive {
			return nil
		}
		if has && sess.OwnerID == w.OwnerID {
			reason, branch, prURL = sess.State, sess.Branch, sess.PRURL
		}
	default:
		blocked, err := hasActiveBlockerForWaiter(s, w)
		if err != nil || blocked {
			return err
		}
	}
	return markWaiterReady(s, w, reason, branch, prURL, "", at)
}

func wakeWaitersForLease(s *xorm.Session, l *Lease, eventKind, branch, prURL, mergedSHA string, at time.Time) error {
	waiters := []*LeaseWaiter{}
	if err := s.Where("owner_id = ? AND (state = ? OR state = '')", l.OwnerID, WaiterStateWaiting).OrderBy("id").Find(&waiters); err != nil {
		return err
	}
	lPaths := normalizedOrWildcard(l.Paths)
	effBranch := firstNonEmpty(branch, l.Branch)
	effPR := firstNonEmpty(prURL, l.PRURL)
	reason := eventKind
	if strings.TrimSpace(mergedSHA) != "" {
		reason = "merged"
	}
	for _, w := range waiters {
		normalizeWaiterDefaults(w)
		if eventKind == LeaseStateReview && w.WakeOn != WakeOnReview {
			continue
		}
		matched := false
		if w.BlockedByLeaseID == l.ID {
			matched = true
		} else if w.BlockedByLeaseID == 0 && w.BlockedBySessionID == 0 &&
			reposIntersect(w.Repos, l.Repos) && PathsOverlap(w.Paths, lPaths) {
			blocked, err := hasActiveBlockerForWaiter(s, w)
			if err != nil {
				return err
			}
			matched = !blocked
		}
		if matched {
			if err := markWaiterReady(s, w, reason, effBranch, effPR, mergedSHA, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func wakeWaitersForSession(s *xorm.Session, sess *AgentSession, eventKind, branch, prURL, mergedSHA string, at time.Time) error {
	waiters := []*LeaseWaiter{}
	if err := s.Where("owner_id = ? AND (state = ? OR state = '')", sess.OwnerID, WaiterStateWaiting).OrderBy("id").Find(&waiters); err != nil {
		return err
	}
	sPaths := normalizedOrWildcard(sess.Paths)
	effBranch := firstNonEmpty(branch, sess.Branch)
	effPR := firstNonEmpty(prURL, sess.PRURL)
	reason := eventKind
	if strings.TrimSpace(mergedSHA) != "" {
		reason = "merged"
	}
	for _, w := range waiters {
		normalizeWaiterDefaults(w)
		matched := false
		if w.BlockedBySessionID == sess.ID {
			matched = true
		} else if w.BlockedByLeaseID == 0 && w.BlockedBySessionID == 0 &&
			slices.Contains(w.Repos, sess.Repo) && PathsOverlap(w.Paths, sPaths) {
			blocked, err := hasActiveBlockerForWaiter(s, w)
			if err != nil {
				return err
			}
			matched = !blocked
		}
		if matched {
			if err := markWaiterReady(s, w, reason, effBranch, effPR, mergedSHA, at); err != nil {
				return err
			}
		}
	}
	return nil
}

func wakeUnblockedWaitersForRepos(s *xorm.Session, ownerID int64, repos []string, reason, branch, prURL, sha string, at time.Time) error {
	waiters := []*LeaseWaiter{}
	if err := s.Where("owner_id = ? AND (state = ? OR state = '')", ownerID, WaiterStateWaiting).OrderBy("id").Find(&waiters); err != nil {
		return err
	}
	for _, w := range waiters {
		normalizeWaiterDefaults(w)
		if w.BlockedByLeaseID != 0 || w.BlockedBySessionID != 0 || !reposIntersect(w.Repos, repos) {
			continue
		}
		blocked, err := hasActiveBlockerForWaiter(s, w)
		if err != nil {
			return err
		}
		if !blocked {
			if err := markWaiterReady(s, w, reason, branch, prURL, sha, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// AddLeaseWaiter parks a request; it shows in the Waiting column.
func AddLeaseWaiter(ctx context.Context, a *user.User, r *LeaseRequest) (waiter *LeaseWaiter, err error) {
	if err := validateLeaseRequest(r, true); err != nil {
		return nil, err
	}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		waiter = &LeaseWaiter{
			OwnerID:            owner.ID,
			Holder:             r.Holder,
			Title:              r.Title,
			Repos:              r.Repos,
			Paths:              r.Paths,
			ThreadID:           r.ThreadID,
			ThreadURL:          r.ThreadURL,
			BlockedByLeaseID:   r.BlockedByLeaseID,
			BlockedBySessionID: r.BlockedBySessionID,
			WakeOn:             r.WakeOn,
			Note:               r.Note,
			State:              WaiterStateWaiting,
		}
		if _, err := s.Insert(waiter); err != nil {
			return err
		}
		board, err := getLeaseBoard(s, owner)
		if err != nil {
			return err
		}
		taskID, err := board.createCard(s, owner, waiter.Title, waiterDescription(waiter), leaseBucketWaiting, time.Time{})
		if err != nil {
			return err
		}
		waiter.TaskID = taskID
		if _, err = s.ID(waiter.ID).Cols("task_id").Update(waiter); err != nil {
			return err
		}
		return readyIfUnblocked(s, waiter, time.Now().UTC())
	})
	return waiter, err
}

// ListLeaseWaiters lists waiters by state (waiting, ready_to_wake, notified, open for the first two, or all), optionally filtered by repo/thread.
func ListLeaseWaiters(ctx context.Context, a *user.User, state, repo, threadID string) (waiters []*LeaseWaiter, err error) {
	state = strings.TrimSpace(state)
	if state == "" {
		state = WaiterStateWaiting
	}
	if state != WaiterStateWaiting && state != WaiterStateReadyToWake && state != WaiterStateNotified && state != waiterFilterOpen && state != "all" {
		return nil, leaseInvalid(`state must be "waiting", "ready_to_wake", "notified", "open" or "all"`)
	}
	repo = strings.TrimSpace(repo)
	threadID = strings.TrimSpace(threadID)
	waiters = []*LeaseWaiter{}
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		found := []*LeaseWaiter{}
		q := s.Where("owner_id = ?", owner.ID)
		switch state {
		case WaiterStateWaiting:
			q = q.And("(state = ? OR state = '')", WaiterStateWaiting)
		case WaiterStateReadyToWake, WaiterStateNotified:
			q = q.And("state = ?", state)
		case waiterFilterOpen:
			q = q.And("state <> ?", WaiterStateNotified)
		}
		if threadID != "" {
			q = q.And("thread_id = ?", threadID)
		}
		if err := q.OrderBy("id").Find(&found); err != nil {
			return err
		}
		out := make([]*LeaseWaiter, 0, len(found))
		for _, w := range found {
			normalizeWaiterDefaults(w)
			if repo != "" && !slices.Contains(w.Repos, repo) {
				continue
			}
			out = append(out, w)
		}
		waiters = out
		return nil
	})
	return waiters, err
}

// MarkWaiterNotified idempotently marks a waiter notified and removes its Waiting card.
func MarkWaiterNotified(ctx context.Context, a *user.User, id int64) (waiter *LeaseWaiter, err error) {
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		w := &LeaseWaiter{}
		has, err := s.ID(id).Get(w)
		if err != nil {
			return err
		}
		if !has || w.OwnerID != owner.ID {
			return ErrLeaseNotFound
		}
		normalizeWaiterDefaults(w)
		if w.State != WaiterStateNotified {
			now := time.Now().UTC()
			w.State = WaiterStateNotified
			w.NotifiedAt = &now
			if _, err := s.ID(w.ID).Cols("state", "notified_at").Update(w); err != nil {
				return err
			}
			if w.TaskID != 0 {
				if exists, err := s.ID(w.TaskID).Exist(&Task{}); err != nil {
					return err
				} else if exists {
					if err := (&Task{ID: w.TaskID}).Delete(s, owner); err != nil {
						return err
					}
				}
			}
		}
		waiter = w
		return nil
	})
	return waiter, err
}

// RemoveLeaseWaiter drops a parked request and its card.
func RemoveLeaseWaiter(ctx context.Context, a *user.User, id int64) error {
	return leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		w := &LeaseWaiter{}
		has, err := s.ID(id).Get(w)
		if err != nil {
			return err
		}
		if !has || w.OwnerID != owner.ID {
			return ErrLeaseNotFound
		}
		if _, err := s.ID(w.ID).Delete(&LeaseWaiter{}); err != nil {
			return err
		}
		if exists, err := s.ID(w.TaskID).Exist(&Task{}); err != nil || !exists {
			return err
		}
		return (&Task{ID: w.TaskID}).Delete(s, owner)
	})
}

// ---- the board ----

// leaseBoard is a project the agent APIs keep: the lease board or the Work board.
type leaseBoard struct {
	projectID int64
	viewID    int64
	buckets   map[string]int64 // the columns the API needs, by title
	titles    map[int64]string // every column of the view, the owner's own included
}

// getLeaseBoard finds or makes the owner's "Agent leases" project with its four columns.
func getLeaseBoard(s *xorm.Session, owner *user.User) (*leaseBoard, error) {
	p := &Project{}
	has, err := s.Where("owner_id = ? AND title = ? AND is_archived = ?", owner.ID, LeaseBoardTitle, false).OrderBy("id").Get(p)
	if err != nil {
		return nil, err
	}
	if !has {
		p = &Project{Title: LeaseBoardTitle, Description: "Agent leases: who holds which repositories. Kept in sync by the lease API."}
		if err := CreateProject(s, p, owner, false, true); err != nil {
			return nil, err
		}
	}
	return ensureBoard(s, owner, p, leaseBucketTitles)
}

// ensureBoard finds or makes p's kanban view, first among its views, with the columns in order. The first column
// is the view's default bucket, the last its done bucket.
func ensureBoard(s *xorm.Session, owner *user.User, p *Project, columns []string) (*leaseBoard, error) {
	view := &ProjectView{}
	has, err := s.Where("project_id = ? AND view_kind = ?", p.ID, ProjectViewKindKanban).OrderBy("position, id").Get(view)
	if err != nil {
		return nil, err
	}
	if !has {
		view = &ProjectView{ProjectID: p.ID, Title: "Kanban", ViewKind: ProjectViewKindKanban, Position: 400, BucketConfigurationMode: BucketConfigurationModeManual}
		if err := createProjectView(s, view, owner, false, true); err != nil {
			return nil, err
		}
	}
	if view.Position > 50 {
		// The board opens on its first view, so the kanban comes first.
		view.Position = 50
		if _, err := s.ID(view.ID).Cols("position").Update(view); err != nil {
			return nil, err
		}
	}
	b := &leaseBoard{projectID: p.ID, viewID: view.ID, buckets: map[string]int64{}, titles: map[int64]string{}}
	existing := []*Bucket{}
	if err := s.Where("project_view_id = ?", view.ID).OrderBy("id").Find(&existing); err != nil {
		return nil, err
	}
	for _, bucket := range existing {
		b.titles[bucket.ID] = bucket.Title
		if _, has := b.buckets[bucket.Title]; !has {
			b.buckets[bucket.Title] = bucket.ID
		}
	}
	for i, title := range columns {
		if _, has := b.buckets[title]; has {
			continue
		}
		bucket := &Bucket{Title: title, ProjectViewID: view.ID, Position: float64((i + 1) * 100)}
		if _, err := s.Insert(bucket); err != nil {
			return nil, err
		}
		b.buckets[title] = bucket.ID
		b.titles[bucket.ID] = title
	}
	first, last := b.buckets[columns[0]], b.buckets[columns[len(columns)-1]]
	if view.DoneBucketID != last || view.DefaultBucketID != first {
		view.DoneBucketID = last
		view.DefaultBucketID = first
		if _, err := s.ID(view.ID).Cols("done_bucket_id", "default_bucket_id").Update(view); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// columnOf is the title of the column the task is in ("" when it is on none of this board's columns).
func (b *leaseBoard) columnOf(s *xorm.Session, taskID int64) (string, error) {
	tb := &TaskBucket{}
	has, err := s.Where("task_id = ? AND project_view_id = ?", taskID, b.viewID).Get(tb)
	if err != nil || !has {
		return "", err
	}
	return b.titles[tb.BucketID], nil
}

func (b *leaseBoard) move(s *xorm.Session, owner *user.User, taskID int64, column string) error {
	move := &TaskBucket{TaskID: taskID, ProjectViewID: b.viewID, BucketID: b.buckets[column], ProjectID: b.projectID}
	return move.Update(s, owner)
}

// place moves a card to follow its lease. The owner's board never blocks a lease: when it refuses the move (the
// column is at its task limit, or the project is archived) the card stays where it is. Both refusals come before the
// move writes anything, so the transaction goes on.
func (b *leaseBoard) place(s *xorm.Session, owner *user.User, taskID int64, column string) error {
	err := b.move(s, owner, taskID, column)
	if IsErrBucketLimitExceeded(err) || IsErrProjectIsArchived(err) {
		return nil
	}
	return err
}

func (b *leaseBoard) createCard(s *xorm.Session, owner *user.User, title, description, bucket string, due time.Time) (int64, error) {
	t := &Task{Title: title, Description: description, ProjectID: b.projectID, BucketID: b.buckets[bucket], DueDate: due}
	if err := createTask(s, t, owner, false, true); err != nil {
		return 0, err
	}
	return t.ID, nil
}

func leaseBucket(l *Lease) string {
	switch l.State {
	case LeaseStateActive:
		return leaseBucketLeased
	case LeaseStateReview:
		return leaseBucketReview
	}
	return leaseBucketDone
}

// syncLeaseCard writes the lease onto its card, making a new card if the owner deleted it.
func syncLeaseCard(s *xorm.Session, l *Lease) error {
	if l.WorkItem != 0 {
		return syncClaimedItem(s, l)
	}
	owner, err := user.GetUserByID(s, l.OwnerID)
	if err != nil {
		return err
	}
	board, err := getLeaseBoard(s, owner)
	if err != nil {
		return err
	}
	due := l.ExpiresAt
	if !isHeld(l) {
		due = time.Time{}
	}
	desc, err := leaseDescription(s, l)
	if err != nil {
		return err
	}
	bucket := leaseBucket(l)

	exists := false
	if l.TaskID != 0 {
		if exists, err = s.Where("id = ? AND project_id = ?", l.TaskID, board.projectID).Exist(&Task{}); err != nil {
			return err
		}
	}
	if !exists {
		if l.TaskID, err = board.createCard(s, owner, l.Title, desc, bucket, due); err != nil {
			return err
		}
		_, err = s.ID(l.ID).Cols("task_id").Update(l)
		return err
	}

	card := &Task{Title: l.Title, Description: desc, DueDate: due}
	if l.PrsTotal > 0 {
		card.PercentDone = float64(l.PrsDone) / float64(l.PrsTotal)
	}
	if _, err := s.ID(l.TaskID).Cols("title", "description", "due_date", "percent_done").Update(card); err != nil {
		return err
	}
	return board.place(s, owner, l.TaskID, bucket)
}

func repoTags(repos []string) string {
	tags := make([]string, 0, len(repos))
	for _, r := range repos {
		tags = append(tags, "<code>"+html.EscapeString(r)+"</code>")
	}
	return strings.Join(tags, " ")
}

func threadLink(u string) string {
	if u == "" {
		return ""
	}
	e := html.EscapeString(u)
	return `<p>Thread: <a href="` + e + `">` + e + `</a></p>`
}

func waiterDescription(w *LeaseWaiter) string {
	var b strings.Builder
	b.WriteString("<p>Waiting: " + html.EscapeString(w.Holder) + "</p>")
	b.WriteString("<p>Repos: " + repoTags(w.Repos) + "</p>")
	if len(w.Paths) > 0 && !isRepoWide(w.Paths) {
		b.WriteString("<p>Paths: " + repoTags(w.Paths) + "</p>")
	}
	if w.WakeOn != "" {
		b.WriteString("<p>Wake on: <code>" + html.EscapeString(w.WakeOn) + "</code></p>")
	}
	if w.BlockedByLeaseID != 0 {
		b.WriteString(fmt.Sprintf("<p>Waiting on lease: <code>#%d</code></p>", w.BlockedByLeaseID))
	}
	if w.BlockedBySessionID != 0 {
		b.WriteString(fmt.Sprintf("<p>Waiting on session: <code>#%d</code></p>", w.BlockedBySessionID))
	}
	if w.Note != "" {
		b.WriteString("<p>Note: " + html.EscapeString(w.Note) + "</p>")
	}
	b.WriteString(threadLink(w.ThreadURL))
	return b.String()
}

func leaseDescription(s *xorm.Session, l *Lease) (string, error) {
	evs := []*LeaseEvent{}
	if err := s.Where("lease_id = ?", l.ID).OrderBy("id").Find(&evs); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("<p>Holder: " + html.EscapeString(l.Holder) + "</p>")
	b.WriteString("<p>Repos: " + repoTags(l.Repos) + "</p>")
	if len(l.Paths) > 0 && !isRepoWide(l.Paths) {
		b.WriteString("<p>Paths: " + repoTags(l.Paths) + "</p>")
	}
	if l.Branch != "" {
		b.WriteString("<p>Branch: <code>" + html.EscapeString(l.Branch) + "</code></p>")
	}
	if l.PRURL != "" {
		e := html.EscapeString(l.PRURL)
		b.WriteString(`<p>PR: <a href="` + e + `">` + e + `</a></p>`)
	}
	if l.Sweep != "" {
		b.WriteString("<p>Sweep: <code>" + html.EscapeString(string(l.Sweep)) + "</code></p>")
	}
	b.WriteString(threadLink(l.ThreadURL))
	b.WriteString("<ul>")
	for _, e := range evs {
		line := e.Created.UTC().Format("2006-01-02 15:04Z") + " " + e.Kind
		if e.Note != "" {
			line += ": " + e.Note
		}
		b.WriteString("<li>" + html.EscapeString(line) + "</li>")
	}
	b.WriteString("</ul>")
	return b.String(), nil
}
