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

import (
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathsOverlap(t *testing.T) {
	assert.True(t, PathsOverlap([]string{"services/ops"}, []string{"services/ops/public/app.js"}))
	assert.True(t, PathsOverlap([]string{"services/ops/public/app.js"}, []string{"services/ops"}))
	assert.True(t, PathsOverlap([]string{"*"}, []string{"services/books"}))
	assert.False(t, PathsOverlap([]string{"services/ops"}, []string{"services/ops-extra"}))
	assert.False(t, PathsOverlap([]string{"services/ops"}, []string{"services/books"}))
}

func TestAgentSessionOverlapsAndLapse(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	s1, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder:    "agent-a",
		Title:     "Ops drawer polish",
		Repo:      "home-microservices",
		Branch:    "feat/ops-drawer",
		Paths:     []string{"services/ops/"},
		ThreadID:  "thread-a",
		ThreadURL: "https://app.t3.codes/thread/a",
	})
	require.NoError(t, err)
	assert.Empty(t, s1.Overlaps)
	assert.Equal(t, []string{"services/ops"}, s1.Paths)

	// Disjoint path in same repo: zero overlaps.
	s2, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder: "agent-b",
		Title:  "Books ingest fix",
		Repo:   "home-microservices",
		Branch: "feat/books-fix",
		Paths:  []string{"services/books/"},
	})
	require.NoError(t, err)
	assert.Empty(t, s2.Overlaps)

	// Overlapping subpath sees agent-a.
	s3, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder: "agent-c",
		Title:  "Ops JS fix",
		Repo:   "home-microservices",
		Paths:  []string{"services/ops/public/app.js"},
	})
	require.NoError(t, err)
	require.Len(t, s3.Overlaps, 1)
	assert.Equal(t, "session", s3.Overlaps[0].Kind)
	assert.Equal(t, s1.ID, s3.Overlaps[0].ID)
	assert.Equal(t, "thread-a", s3.Overlaps[0].ThreadID)

	// Active repo lease also shows up as an overlap.
	l, err := acquire(t, "sweeper", "home-microservices")
	require.NoError(t, err)
	defer func() { _ = ReleaseLease(ctx, leaseUser, l.ID, "") }()

	s4, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder: "agent-d",
		Title:  "Fleet map tweak",
		Repo:   "home-microservices",
		Paths:  []string{"services/fleet-map"},
	})
	require.NoError(t, err)
	require.Len(t, s4.Overlaps, 1)
	assert.Equal(t, "lease", s4.Overlaps[0].Kind)
	assert.Equal(t, l.ID, s4.Overlaps[0].ID)

	// Expire s1 and confirm it lapses and disappears from active list.
	sess := db.NewSession()
	_, err = sess.ID(s1.ID).Cols("expires_at").Update(&AgentSession{ExpiresAt: time.Now().Add(-time.Minute)})
	require.NoError(t, err)
	require.NoError(t, sess.Commit())
	sess.Close()

	active, err := ListAgentSessions(ctx, leaseUser, AgentSessionStateActive, "home-microservices", []string{"services/ops"})
	require.NoError(t, err)
	for _, a := range active {
		assert.NotEqual(t, s1.ID, a.ID)
	}
}

func TestSessionHandoffGateAndOneHopLimit(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	driver, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder: "driver-a",
		Title:  "Nexus shell refactor",
		Repo:   "nexus",
		Branch: "feat/shell-refactor",
		Paths:  []string{"nexusv2/web/css/shell.css"},
	})
	require.NoError(t, err)

	// Reject >1 hop.
	_, err = CreateSessionHandoff(ctx, leaseUser, driver.ID, &SessionHandoffRequest{
		FromHolder: "agent-b",
		Title:      "Chained hop",
		Ask:        "Should fail",
		HopCount:   2,
	})
	var bad *ErrLeaseInvalid
	require.ErrorAs(t, err, &bad)

	// Attach a valid 1-hop handoff deliverable.
	h, err := CreateSessionHandoff(ctx, leaseUser, driver.ID, &SessionHandoffRequest{
		FromHolder: "renovate-bot",
		Title:      "Include Renovate shell fix",
		Ask:        "Fold the padding fix from #1099 into feat/shell-refactor",
		Paths:      []string{"nexusv2/web/css/shell.css"},
		SourceRef:  "nexus#1099",
	})
	require.NoError(t, err)
	assert.Equal(t, HandoffStatusOpen, h.Status)
	assert.Equal(t, 1, h.HopCount)

	// Closing session without resolving handoff is refused (409).
	err = EndAgentSession(ctx, leaseUser, driver.ID, false)
	var openErr *ErrSessionOpenHandoffs
	require.ErrorAs(t, err, &openErr)
	require.Len(t, openErr.OpenHandoffs, 1)

	// Mark handoff done, then session closes cleanly.
	resolved, err := ResolveSessionHandoff(ctx, leaseUser, driver.ID, h.ID, &SessionHandoffResolve{
		Status:         HandoffStatusDone,
		ResolutionNote: "Folded into commit abc123",
	})
	require.NoError(t, err)
	assert.Equal(t, HandoffStatusDone, resolved.Status)
	assert.NotNil(t, resolved.ResolvedAt)

	openList, err := ListSessionHandoffs(ctx, leaseUser, driver.ID, HandoffStatusOpen)
	require.NoError(t, err)
	assert.Empty(t, openList)

	require.NoError(t, EndAgentSession(ctx, leaseUser, driver.ID, false))
}

func TestSessionEndAndLapseWakeWaitersAndRespectScopedLeases(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	// A feature-scoped lease on areas does not show up as an overlap for sparks.
	areasLease, err := AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-areas",
		Title:    "Areas work",
		Repos:    []string{"nexus"},
		Paths:    []string{"nexusv2/web/js/areas"},
		Branch:   "feat/areas",
		ThreadID: "thread-areas",
	})
	require.NoError(t, err)
	defer func() { _ = ReleaseLease(ctx, leaseUser, areasLease.ID, "") }()

	sparksSess, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder:   "T3 thread-sparks",
		Title:    "Sparks wheel",
		Repo:     "nexus",
		Branch:   "feat/sparks-wheel",
		Paths:    []string{"nexusv2/web/js/chats/sparks.js"},
		ThreadID: "thread-sparks",
	})
	require.NoError(t, err)
	assert.Empty(t, sparksSess.Overlaps)

	// Waiter blocked on sparksSess wakes when the session ends with merge metadata.
	w, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
		Holder:             "T3 thread-followup",
		Title:              "Sparks polish",
		Repos:              []string{"nexus"},
		Paths:              []string{"nexusv2/web/js/chats/sparks.js"},
		ThreadID:           "thread-followup",
		BlockedBySessionID: sparksSess.ID,
	})
	require.NoError(t, err)

	require.NoError(t, EndAgentSessionWithOptions(ctx, leaseUser, sparksSess.ID, false, &SessionEndOptions{
		Branch:    "feat/sparks-wheel",
		PRURL:     "https://github.com/lsannicolas/nexus/pull/1010",
		MergedSHA: "1234567890abcdef",
	}))

	ready, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "thread-followup")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, w.ID, ready[0].ID)
	assert.Equal(t, "merged", ready[0].WakeReason)
	assert.Equal(t, "feat/sparks-wheel", ready[0].WakeBranch)
	assert.Equal(t, "1234567890abcdef", ready[0].WakeSHA)
}

func TestSessionListGroupsHandoffsBySession(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	want := map[int64][]string{}
	for _, titles := range [][]string{{"a", "b"}, {}, {"c"}} {
		sess, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
			Holder: "T3",
			Title:  "Session",
			Repo:   "nexus",
		})
		require.NoError(t, err)
		want[sess.ID] = titles
		for _, title := range titles {
			_, err := CreateSessionHandoff(ctx, leaseUser, sess.ID, &SessionHandoffRequest{
				FromHolder: "peer",
				Title:      title,
				Ask:        "carry it",
			})
			require.NoError(t, err)
		}
	}

	list, err := ListAgentSessions(ctx, leaseUser, "", "nexus", nil)
	require.NoError(t, err)
	require.Len(t, list, 3)
	for _, sess := range list {
		require.NotNil(t, sess.Handoffs, "no handoffs is [], not null")
		got := []string{}
		for _, h := range sess.Handoffs {
			got = append(got, h.Title)
		}
		assert.Equal(t, want[sess.ID], got)
	}
}
