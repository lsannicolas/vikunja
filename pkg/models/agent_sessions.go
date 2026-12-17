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

// Fork (lsannicolas/vikunja): path-scoped agent sessions and positive task-bound handoffs.
// Unlike repo-wide exclusive leases, sessions are advisory so parallel agents on disjoint paths
// never block each other, while overlapping paths surface the active holder and support a
// persisted 1-hop handoff deliverable that gates merge/close until accounted for.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"code.vikunja.io/api/pkg/user"

	"xorm.io/xorm"
)

const (
	AgentSessionStateActive = "active"
	AgentSessionStateEnded  = "ended"
	AgentSessionStateLapsed = "lapsed"

	HandoffStatusOpen     = "open"
	HandoffStatusDone     = "done"
	HandoffStatusReleased = "released"

	AgentSessionDefaultTTLMinutes = 120 // 2h idle expiry
	AgentSessionMaxTTLMinutes     = 480
	HandoffMaxHops                = 1
)

// AgentSession tracks an active agent working on a repo and set of path prefixes.
type AgentSession struct {
	ID              int64      `xorm:"bigint autoincr not null unique pk" json:"id"`
	OwnerID         int64      `xorm:"bigint not null index" json:"-"`
	Holder          string     `xorm:"varchar(250) not null" json:"holder"`
	Title           string     `xorm:"text not null" json:"title"`
	Repo            string     `xorm:"varchar(250) not null index" json:"repo"`
	Branch          string     `xorm:"varchar(250) not null default ''" json:"branch"`
	PRURL           string     `xorm:"text null 'pr_url'" json:"pr_url,omitempty"`
	Paths           []string   `xorm:"json not null" json:"paths"`
	ThreadID        string     `xorm:"varchar(250) not null default '' 'thread_id'" json:"thread_id"`
	ThreadURL       string     `xorm:"text null 'thread_url'" json:"thread_url"`
	State           string     `xorm:"varchar(20) not null index" json:"state"`
	LastHeartbeatAt time.Time  `xorm:"datetime not null 'last_heartbeat_at'" json:"last_heartbeat_at"`
	ExpiresAt       time.Time  `xorm:"datetime not null index" json:"expires_at"`
	EndedAt         *time.Time `xorm:"datetime null" json:"ended_at,omitempty"`
	CreatedAt       time.Time  `xorm:"created not null" json:"created_at"`
	UpdatedAt       time.Time  `xorm:"updated not null" json:"updated_at"`

	Overlaps []SessionOverlap  `xorm:"-" json:"overlaps,omitempty"`
	Handoffs []*SessionHandoff `xorm:"-" json:"handoffs"`
}

func (*AgentSession) TableName() string { return "agent_sessions" }

// SessionHandoff is a persisted deliverable handed off from one agent to an active driver.
type SessionHandoff struct {
	ID             int64      `xorm:"bigint autoincr not null unique pk" json:"id"`
	SessionID      int64      `xorm:"bigint not null index" json:"session_id"`
	FromHolder     string     `xorm:"varchar(250) not null 'from_holder'" json:"from_holder"`
	Title          string     `xorm:"text not null" json:"title"`
	Ask            string     `xorm:"text not null" json:"ask"`
	Paths          []string   `xorm:"json not null" json:"paths"`
	SourceRef      string     `xorm:"varchar(250) not null default '' 'source_ref'" json:"source_ref"`
	HopCount       int        `xorm:"int not null default 1 'hop_count'" json:"hop_count"`
	Status         string     `xorm:"varchar(20) not null index" json:"status"`
	ResolutionNote string     `xorm:"text null 'resolution_note'" json:"resolution_note"`
	CreatedAt      time.Time  `xorm:"created not null" json:"created_at"`
	UpdatedAt      time.Time  `xorm:"updated not null" json:"updated_at"`
	ResolvedAt     *time.Time `xorm:"datetime null 'resolved_at'" json:"resolved_at,omitempty"`
}

func (*SessionHandoff) TableName() string { return "session_handoffs" }

// SessionOverlap describes an active session or repo lease overlapping a requested scope.
type SessionOverlap struct {
	Kind            string    `json:"kind"` // "session" or "lease"
	ID              int64     `json:"id"`
	Holder          string    `json:"holder"`
	Title           string    `json:"title"`
	Repo            string    `json:"repo"`
	Branch          string    `json:"branch,omitempty"`
	PRURL           string    `json:"pr_url,omitempty"`
	Paths           []string  `json:"paths"`
	ThreadID        string    `json:"thread_id,omitempty"`
	ThreadURL       string    `json:"thread_url,omitempty"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// AgentSessionRequest is the body of POST /sessions.
type AgentSessionRequest struct {
	Holder     string   `json:"holder"`
	Title      string   `json:"title"`
	Repo       string   `json:"repo"`
	Branch     string   `json:"branch"`
	PRURL      string   `json:"pr_url"`
	Paths      []string `json:"paths"`
	ThreadID   string   `json:"thread_id"`
	ThreadURL  string   `json:"thread_url"`
	TTLMinutes int      `json:"ttl_minutes"`
}

// AgentSessionUpdate is the body of PATCH /sessions/:id.
type AgentSessionUpdate struct {
	Title      *string  `json:"title"`
	Branch     *string  `json:"branch"`
	PRURL      *string  `json:"pr_url"`
	Paths      []string `json:"paths"`
	ThreadID   *string  `json:"thread_id"`
	ThreadURL  *string  `json:"thread_url"`
	TTLMinutes int      `json:"ttl_minutes"`
}

// SessionEndOptions is the optional JSON body of DELETE /sessions/:id.
type SessionEndOptions struct {
	Branch    string `json:"branch"`
	PRURL     string `json:"pr_url"`
	MergedSHA string `json:"merged_sha"`
	Note      string `json:"note"`
}

// SessionHandoffRequest is the body of POST /sessions/:id/handoffs.
type SessionHandoffRequest struct {
	FromHolder string   `json:"from_holder"`
	Title      string   `json:"title"`
	Ask        string   `json:"ask"`
	Paths      []string `json:"paths"`
	SourceRef  string   `json:"source_ref"`
	HopCount   int      `json:"hop_count"`
}

// SessionHandoffResolve is the body of PATCH /sessions/:id/handoffs/:handoffId.
type SessionHandoffResolve struct {
	Status         string `json:"status"`
	ResolutionNote string `json:"resolution_note"`
}

// ErrSessionOpenHandoffs is returned (409) when closing a session with unresolved handoffs.
type ErrSessionOpenHandoffs struct {
	OpenHandoffs []*SessionHandoff `json:"open_handoffs"`
}

func (e *ErrSessionOpenHandoffs) Error() string {
	return fmt.Sprintf("session still has %d open handoff(s); mark them done or released first", len(e.OpenHandoffs))
}

var (
	ErrAgentSessionNotFound = errors.New("session not found")
	ErrSessionGone          = errors.New("session already ended or lapsed")
	ErrHandoffNotFound      = errors.New("handoff not found")
)

// NormalizeSessionPath canonicalizes a repo-relative path or prefix.
func NormalizeSessionPath(raw string) (string, error) {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if p == "" || p == "*" || p == "." || p == "./" {
		return "*", nil
	}
	p = strings.TrimLeft(p, "/")
	p = path.Clean(p)
	if p == "." || p == "" {
		return "*", nil
	}
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", leaseInvalid("path %q must stay inside the repository", raw)
	}
	return p, nil
}

func normalizeSessionPaths(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{"*"}, nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		n, err := NormalizeSessionPath(r)
		if err != nil {
			return nil, err
		}
		if n == "*" {
			return []string{"*"}, nil
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []string{"*"}, nil
	}
	return out, nil
}

// PathsOverlap reports whether two normalized path lists intersect by exact or directory-prefix match.
func PathsOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, x := range a {
		if x == "*" {
			return true
		}
		for _, y := range b {
			if y == "*" || x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				return true
			}
		}
	}
	return false
}

func validateSessionTTL(ttl *int) error {
	if *ttl == 0 {
		*ttl = AgentSessionDefaultTTLMinutes
	}
	if *ttl < 1 || *ttl > AgentSessionMaxTTLMinutes {
		return leaseInvalid("ttl_minutes must be between 1 and %d", AgentSessionMaxTTLMinutes)
	}
	return nil
}

func lapseAgentSessions(s *xorm.Session, now time.Time) error {
	active := []*AgentSession{}
	if err := s.Where("state = ?", AgentSessionStateActive).Find(&active); err != nil {
		return err
	}
	for _, sess := range active {
		if sess.ExpiresAt.After(now) {
			continue
		}
		at := sess.ExpiresAt
		sess.State = AgentSessionStateLapsed
		sess.EndedAt = &at
		if _, err := s.ID(sess.ID).Cols("state", "ended_at").Update(sess); err != nil {
			return err
		}
		if err := wakeWaitersForSession(s, sess, AgentSessionStateLapsed, "", "", "", at); err != nil {
			return err
		}
	}
	return nil
}

func loadSessionHandoffs(s *xorm.Session, sessionID int64, status string) ([]*SessionHandoff, error) {
	list := []*SessionHandoff{}
	q := s.Where("session_id = ?", sessionID)
	if status != "" {
		q = q.And("status = ?", status)
	}
	if err := q.Asc("id").Find(&list); err != nil {
		return nil, err
	}
	return list, nil
}

func findSessionOverlaps(s *xorm.Session, repo string, paths []string, excludeSessionID int64) ([]SessionOverlap, error) {
	overlaps := []SessionOverlap{}

	// 1. Overlapping active sessions in the same repo.
	others := []*AgentSession{}
	if err := s.Where("state = ? AND repo = ?", AgentSessionStateActive, repo).Asc("id").Find(&others); err != nil {
		return nil, err
	}
	for _, o := range others {
		if o.ID == excludeSessionID {
			continue
		}
		if PathsOverlap(paths, o.Paths) {
			overlaps = append(overlaps, SessionOverlap{
				Kind:            "session",
				ID:              o.ID,
				Holder:          o.Holder,
				Title:           o.Title,
				Repo:            o.Repo,
				Branch:          o.Branch,
				PRURL:           o.PRURL,
				Paths:           o.Paths,
				ThreadID:        o.ThreadID,
				ThreadURL:       o.ThreadURL,
				LastHeartbeatAt: o.LastHeartbeatAt,
				ExpiresAt:       o.ExpiresAt,
			})
		}
	}

	// 2. Announce active leases/claims in this repository whose path scope overlaps.
	held, err := currentRepoLeases(s)
	if err != nil {
		return nil, err
	}
	for _, l := range held {
		if slices.Contains(l.Repos, repo) {
			lPaths := normalizedOrWildcard(l.Paths)
			if !PathsOverlap(paths, lPaths) {
				continue
			}
			hb := l.UpdatedAt
			if hb.IsZero() {
				hb = l.CreatedAt
			}
			overlaps = append(overlaps, SessionOverlap{
				Kind:            "lease",
				ID:              l.ID,
				Holder:          l.Holder,
				Title:           l.Title,
				Repo:            repo,
				Branch:          l.Branch,
				PRURL:           l.PRURL,
				Paths:           lPaths,
				ThreadID:        l.ThreadID,
				ThreadURL:       l.ThreadURL,
				LastHeartbeatAt: hb,
				ExpiresAt:       l.ExpiresAt,
			})
		}
	}
	return overlaps, nil
}

// StartAgentSession registers an advisory path-scoped session and returns any active overlaps.
func StartAgentSession(ctx context.Context, a *user.User, r *AgentSessionRequest) (*AgentSession, error) {
	r.Holder = strings.TrimSpace(r.Holder)
	r.Title = strings.TrimSpace(r.Title)
	r.Repo = strings.TrimSpace(r.Repo)
	r.Branch = strings.TrimSpace(r.Branch)
	r.PRURL = strings.TrimSpace(r.PRURL)
	r.ThreadID = strings.TrimSpace(r.ThreadID)
	r.ThreadURL = strings.TrimSpace(r.ThreadURL)
	if r.Holder == "" || len(r.Holder) > 250 {
		return nil, leaseInvalid("holder is required (at most 250 characters)")
	}
	if r.Title == "" {
		return nil, leaseInvalid("title is required")
	}
	if !leaseRepoName.MatchString(r.Repo) {
		return nil, leaseInvalid("repo %q is not a bare GitHub repository name", r.Repo)
	}
	if r.PRURL != "" && !isHTTPURL(r.PRURL) {
		return nil, leaseInvalid("pr_url must be an http(s) URL")
	}
	if r.ThreadURL != "" && !isHTTPURL(r.ThreadURL) {
		return nil, leaseInvalid("thread_url must be an http(s) URL")
	}
	paths, err := normalizeSessionPaths(r.Paths)
	if err != nil {
		return nil, err
	}
	if err := validateSessionTTL(&r.TTLMinutes); err != nil {
		return nil, err
	}

	var out *AgentSession
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		now := time.Now().UTC()
		if err := lapseAgentSessions(s, now); err != nil {
			return err
		}
		sess := &AgentSession{
			OwnerID:         owner.ID,
			Holder:          r.Holder,
			Title:           r.Title,
			Repo:            r.Repo,
			Branch:          r.Branch,
			PRURL:           r.PRURL,
			Paths:           paths,
			ThreadID:        r.ThreadID,
			ThreadURL:       r.ThreadURL,
			State:           AgentSessionStateActive,
			LastHeartbeatAt: now,
			ExpiresAt:       now.Add(time.Duration(r.TTLMinutes) * time.Minute),
			Handoffs:        []*SessionHandoff{},
		}
		if _, err := s.Insert(sess); err != nil {
			return err
		}
		overlaps, err := findSessionOverlaps(s, sess.Repo, sess.Paths, sess.ID)
		if err != nil {
			return err
		}
		sess.Overlaps = overlaps
		out = sess
		return nil
	})
	return out, err
}

// GetAgentSession returns one session with its attached handoffs.
func GetAgentSession(ctx context.Context, a *user.User, id int64) (*AgentSession, error) {
	var out *AgentSession
	err := leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		if err := lapseAgentSessions(s, time.Now().UTC()); err != nil {
			return err
		}
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", id, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		handoffs, err := loadSessionHandoffs(s, sess.ID, "")
		if err != nil {
			return err
		}
		sess.Handoffs = handoffs
		out = sess
		return nil
	})
	return out, err
}

// ListAgentSessions lists active (default) or done sessions, optionally filtered by repo and overlapping paths.
func ListAgentSessions(ctx context.Context, a *user.User, state, repo string, rawPaths []string) ([]*AgentSession, error) {
	if state == "" {
		state = AgentSessionStateActive
	}
	if state != AgentSessionStateActive && state != "done" && state != "all" {
		return nil, leaseInvalid("state must be active, done, or all")
	}
	var filterPaths []string
	if len(rawPaths) > 0 {
		var err error
		filterPaths, err = normalizeSessionPaths(rawPaths)
		if err != nil {
			return nil, err
		}
	}

	var out []*AgentSession
	err := leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		if err := lapseAgentSessions(s, time.Now().UTC()); err != nil {
			return err
		}
		q := s.Where("owner_id = ?", owner.ID)
		switch state {
		case AgentSessionStateActive:
			q = q.And("state = ?", AgentSessionStateActive)
		case "done":
			q = q.In("state", AgentSessionStateEnded, AgentSessionStateLapsed).Limit(100)
		}
		if repo != "" {
			q = q.And("repo = ?", repo)
		}
		found := []*AgentSession{}
		if err := q.Desc("id").Find(&found); err != nil {
			return err
		}
		result := make([]*AgentSession, 0, len(found))
		for _, sess := range found {
			if len(filterPaths) > 0 && !PathsOverlap(filterPaths, sess.Paths) {
				continue
			}
			handoffs, err := loadSessionHandoffs(s, sess.ID, "")
			if err != nil {
				return err
			}
			sess.Handoffs = handoffs
			result = append(result, sess)
		}
		out = result
		return nil
	})
	return out, err
}

// UpdateAgentSession renews a session's heartbeat/TTL and optionally updates title, branch, paths, or thread metadata.
func UpdateAgentSession(ctx context.Context, a *user.User, id int64, u *AgentSessionUpdate) (*AgentSession, error) {
	var paths []string
	if u.Paths != nil {
		var err error
		paths, err = normalizeSessionPaths(u.Paths)
		if err != nil {
			return nil, err
		}
	}
	if u.PRURL != nil && strings.TrimSpace(*u.PRURL) != "" && !isHTTPURL(strings.TrimSpace(*u.PRURL)) {
		return nil, leaseInvalid("pr_url must be an http(s) URL")
	}
	if u.ThreadURL != nil && strings.TrimSpace(*u.ThreadURL) != "" && !isHTTPURL(strings.TrimSpace(*u.ThreadURL)) {
		return nil, leaseInvalid("thread_url must be an http(s) URL")
	}
	ttl := u.TTLMinutes
	if err := validateSessionTTL(&ttl); err != nil {
		return nil, err
	}

	var out *AgentSession
	err := leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		now := time.Now().UTC()
		if err := lapseAgentSessions(s, now); err != nil {
			return err
		}
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", id, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		if sess.State != AgentSessionStateActive {
			return ErrSessionGone
		}
		cols := []string{"last_heartbeat_at", "expires_at"}
		sess.LastHeartbeatAt = now
		sess.ExpiresAt = now.Add(time.Duration(ttl) * time.Minute)
		if u.Title != nil {
			t := strings.TrimSpace(*u.Title)
			if t == "" {
				return leaseInvalid("title must not be empty")
			}
			sess.Title = t
			cols = append(cols, "title")
		}
		if u.Branch != nil {
			sess.Branch = strings.TrimSpace(*u.Branch)
			cols = append(cols, "branch")
		}
		if u.PRURL != nil {
			sess.PRURL = strings.TrimSpace(*u.PRURL)
			cols = append(cols, "pr_url")
		}
		if paths != nil {
			sess.Paths = paths
			cols = append(cols, "paths")
		}
		if u.ThreadID != nil {
			sess.ThreadID = strings.TrimSpace(*u.ThreadID)
			cols = append(cols, "thread_id")
		}
		if u.ThreadURL != nil {
			sess.ThreadURL = strings.TrimSpace(*u.ThreadURL)
			cols = append(cols, "thread_url")
		}
		if _, err := s.ID(sess.ID).Cols(cols...).Update(sess); err != nil {
			return err
		}
		if paths != nil {
			if err := wakeUnblockedWaitersForRepos(s, owner.ID, []string{sess.Repo}, "scope_narrowed", sess.Branch, sess.PRURL, "", now); err != nil {
				return err
			}
		}
		handoffs, err := loadSessionHandoffs(s, sess.ID, "")
		if err != nil {
			return err
		}
		sess.Handoffs = handoffs
		overlaps, err := findSessionOverlaps(s, sess.Repo, sess.Paths, sess.ID)
		if err != nil {
			return err
		}
		sess.Overlaps = overlaps
		out = sess
		return nil
	})
	return out, err
}

// EndAgentSession closes an active session; refuses with ErrSessionOpenHandoffs unless force is true.
func EndAgentSession(ctx context.Context, a *user.User, id int64, force bool) error {
	return EndAgentSessionWithOptions(ctx, a, id, force, nil)
}

// EndAgentSessionWithOptions closes an active session and transitions matching waiters to ready_to_wake.
func EndAgentSessionWithOptions(ctx context.Context, a *user.User, id int64, force bool, opts *SessionEndOptions) error {
	if opts == nil {
		opts = &SessionEndOptions{}
	}
	if opts.PRURL != "" && !isHTTPURL(strings.TrimSpace(opts.PRURL)) {
		return leaseInvalid("pr_url must be an http(s) URL")
	}
	return leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		now := time.Now().UTC()
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", id, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		if sess.State != AgentSessionStateActive {
			return nil
		}
		if !force {
			open, err := loadSessionHandoffs(s, sess.ID, HandoffStatusOpen)
			if err != nil {
				return err
			}
			if len(open) > 0 {
				return &ErrSessionOpenHandoffs{OpenHandoffs: open}
			}
		}
		sess.State = AgentSessionStateEnded
		sess.EndedAt = &now
		cols := []string{"state", "ended_at"}
		if b := strings.TrimSpace(opts.Branch); b != "" {
			sess.Branch = b
			cols = append(cols, "branch")
		}
		if p := strings.TrimSpace(opts.PRURL); p != "" {
			sess.PRURL = p
			cols = append(cols, "pr_url")
		}
		if _, err := s.ID(sess.ID).Cols(cols...).Update(sess); err != nil {
			return err
		}
		return wakeWaitersForSession(s, sess, AgentSessionStateEnded, opts.Branch, opts.PRURL, strings.TrimSpace(opts.MergedSHA), now)
	})
}

// CreateSessionHandoff attaches a persisted deliverable to an active driver session (max 1 hop).
func CreateSessionHandoff(ctx context.Context, a *user.User, sessionID int64, r *SessionHandoffRequest) (*SessionHandoff, error) {
	r.FromHolder = strings.TrimSpace(r.FromHolder)
	r.Title = strings.TrimSpace(r.Title)
	r.Ask = strings.TrimSpace(r.Ask)
	r.SourceRef = strings.TrimSpace(r.SourceRef)
	if r.FromHolder == "" || len(r.FromHolder) > 250 {
		return nil, leaseInvalid("from_holder is required (at most 250 characters)")
	}
	if r.Title == "" {
		return nil, leaseInvalid("title is required")
	}
	if r.Ask == "" {
		return nil, leaseInvalid("ask is required")
	}
	if r.HopCount == 0 {
		r.HopCount = 1
	}
	if r.HopCount < 1 || r.HopCount > HandoffMaxHops {
		return nil, leaseInvalid("handoffs are limited to %d hop (got %d)", HandoffMaxHops, r.HopCount)
	}
	paths, err := normalizeSessionPaths(r.Paths)
	if err != nil {
		return nil, err
	}

	var out *SessionHandoff
	err = leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		now := time.Now().UTC()
		if err := lapseAgentSessions(s, now); err != nil {
			return err
		}
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", sessionID, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		if sess.State != AgentSessionStateActive {
			return ErrSessionGone
		}
		h := &SessionHandoff{
			SessionID:  sess.ID,
			FromHolder: r.FromHolder,
			Title:      r.Title,
			Ask:        r.Ask,
			Paths:      paths,
			SourceRef:  r.SourceRef,
			HopCount:   r.HopCount,
			Status:     HandoffStatusOpen,
		}
		if _, err := s.Insert(h); err != nil {
			return err
		}
		out = h
		return nil
	})
	return out, err
}

// ListSessionHandoffs lists handoff deliverables attached to a session, optionally filtered by status.
func ListSessionHandoffs(ctx context.Context, a *user.User, sessionID int64, status string) ([]*SessionHandoff, error) {
	if status != "" && status != HandoffStatusOpen && status != HandoffStatusDone && status != HandoffStatusReleased {
		return nil, leaseInvalid("status must be open, done, or released")
	}
	var out []*SessionHandoff
	err := leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		if err := lapseAgentSessions(s, time.Now().UTC()); err != nil {
			return err
		}
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", sessionID, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		list, err := loadSessionHandoffs(s, sess.ID, status)
		if err != nil {
			return err
		}
		out = list
		return nil
	})
	return out, err
}

// ResolveSessionHandoff marks a handoff deliverable done or released with an accounting note.
func ResolveSessionHandoff(ctx context.Context, a *user.User, sessionID, handoffID int64, r *SessionHandoffResolve) (*SessionHandoff, error) {
	status := strings.TrimSpace(r.Status)
	if status != HandoffStatusDone && status != HandoffStatusReleased {
		return nil, leaseInvalid("status must be done or released")
	}
	note := strings.TrimSpace(r.ResolutionNote)
	var out *SessionHandoff
	err := leaseTx(ctx, a, func(s *xorm.Session, owner *user.User) error {
		now := time.Now().UTC()
		if err := lapseAgentSessions(s, now); err != nil {
			return err
		}
		sess := &AgentSession{}
		has, err := s.Where("id = ? AND owner_id = ?", sessionID, owner.ID).Get(sess)
		if err != nil {
			return err
		}
		if !has {
			return ErrAgentSessionNotFound
		}
		h := &SessionHandoff{}
		ok, err := s.Where("id = ? AND session_id = ?", handoffID, sess.ID).Get(h)
		if err != nil {
			return err
		}
		if !ok {
			return ErrHandoffNotFound
		}
		h.Status = status
		h.ResolutionNote = note
		h.ResolvedAt = &now
		if _, err := s.ID(h.ID).Cols("status", "resolution_note", "resolved_at").Update(h); err != nil {
			return err
		}
		out = h
		return nil
	})
	return out, err
}
