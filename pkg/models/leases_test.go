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
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var leaseUser = &user.User{ID: 1}

func acquire(t *testing.T, holder string, repos ...string) (*Lease, error) {
	t.Helper()
	return AcquireLease(t.Context(), leaseUser, &LeaseRequest{Holder: holder, Title: holder + " work", Repos: repos})
}

func conflictRepos(t *testing.T, err error) []string {
	t.Helper()
	var c *ErrLeaseConflict
	require.ErrorAs(t, err, &c)
	repos := []string{}
	for _, x := range c.Conflicts {
		repos = append(repos, x.Repo)
	}
	return repos
}

// cardBucket returns the title of the board column the lease's card is in.
func cardBucket(t *testing.T, taskID int64) string {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	tb := &TaskBucket{}
	has, err := s.Where("task_id = ?", taskID).Get(tb)
	require.NoError(t, err)
	require.True(t, has, "card %d is on no board column", taskID)
	b := &Bucket{}
	_, err = s.ID(tb.BucketID).Get(b)
	require.NoError(t, err)
	return b.Title
}

func expireLease(t *testing.T, id int64) {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	_, err := s.ID(id).Cols("expires_at").Update(&Lease{ExpiresAt: time.Now().Add(-time.Minute)})
	require.NoError(t, err)
	require.NoError(t, s.Commit())
}

func TestLeaseConcurrentAcquire(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	for round := 0; round < 10; round++ {
		var wg sync.WaitGroup
		results := make([]*Lease, 2)
		errs := make([]error, 2)
		sets := [][]string{{"alpha", "beta"}, {"beta", "gamma"}}
		for i := range 2 {
			wg.Go(func() {
				results[i], errs[i] = acquire(t, "agent", sets[i]...)
			})
		}
		wg.Wait()

		wins := 0
		for i := range 2 {
			if errs[i] == nil {
				wins++
				continue
			}
			assert.Equal(t, []string{"beta"}, conflictRepos(t, errs[i]))
		}
		require.Equal(t, 1, wins, "round %d: exactly one acquire must win: %v", round, errs)

		for _, l := range results {
			if l != nil {
				require.NoError(t, ReleaseLease(context.Background(), leaseUser, l.ID, ""))
			}
		}
	}
}

func TestLeaseAllOrNothing(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	first, err := acquire(t, "one", "home-microservices")
	require.NoError(t, err)
	assert.Equal(t, LeaseStateActive, first.State)
	assert.Equal(t, "Leased", cardBucket(t, first.TaskID))
	assert.WithinDuration(t, time.Now().Add(240*time.Minute), first.ExpiresAt, time.Minute)

	_, err = acquire(t, "two", "vm-orchestrator", "home-microservices")
	assert.Equal(t, []string{"home-microservices"}, conflictRepos(t, err))

	// Nothing was taken: the free repo of the refused request is still free.
	second, err := acquire(t, "three", "vm-orchestrator")
	require.NoError(t, err)
	assert.NotZero(t, second.ID)
}

func TestLeaseBadInput(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := context.Background()
	for name, r := range map[string]*LeaseRequest{
		"no repos":   {Holder: "a", Title: "t"},
		"duplicate":  {Holder: "a", Title: "t", Repos: []string{"x", "x"}},
		"star":       {Holder: "a", Title: "t", Repos: []string{"*"}},
		"ttl":        {Holder: "a", Title: "t", Repos: []string{"x"}, TTLMinutes: 481},
		"no holder":  {Title: "t", Repos: []string{"x"}},
		"bad thread": {Holder: "a", Title: "t", Repos: []string{"x"}, ThreadURL: "javascript:alert(1)"},
		"bad sweep":  {Holder: "a", Title: "t", Repos: []string{"x"}, Sweep: "no spaces"},
	} {
		_, err := AcquireLease(ctx, leaseUser, r)
		var bad *ErrLeaseInvalid
		assert.ErrorAs(t, err, &bad, name)
	}
}

func TestLeaseSweepJSON(t *testing.T) {
	for in, want := range map[string]LeaseSweep{`"fleet-block"`: "fleet-block", `true`: "sweep", `false`: "", `null`: ""} {
		var r LeaseRequest
		require.NoError(t, json.Unmarshal([]byte(`{"sweep":`+in+`}`), &r))
		assert.Equal(t, want, r.Sweep, in)
	}
	var r LeaseRequest
	assert.Error(t, json.Unmarshal([]byte(`{"sweep":3}`), &r))
}

func TestLeaseLapse(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := context.Background()
	old, err := acquire(t, "sleepy", "knowledge-vault")
	require.NoError(t, err)
	expireLease(t, old.ID)

	// The acquire lapses the stale lease inside its own transaction and wins.
	fresh, err := acquire(t, "awake", "knowledge-vault")
	require.NoError(t, err)
	assert.NotEqual(t, old.ID, fresh.ID)

	done, err := ListLeases(ctx, leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, done.Leases, 1)
	assert.Equal(t, LeaseStateLapsed, done.Leases[0].State)
	assert.NotNil(t, done.Leases[0].EndedAt)
	assert.Equal(t, "Done", cardBucket(t, old.TaskID))

	t.Run("renew after lapse is gone", func(t *testing.T) {
		_, err := RenewLease(ctx, leaseUser, old.ID, 0)
		assert.ErrorIs(t, err, ErrLeaseGone)
	})
	t.Run("renew of an expired lease nobody lapsed yet is gone", func(t *testing.T) {
		expireLease(t, fresh.ID)
		_, err := RenewLease(ctx, leaseUser, fresh.ID, 30)
		assert.ErrorIs(t, err, ErrLeaseGone)
	})
	t.Run("lapse on read", func(t *testing.T) {
		l, err := AcquireLease(ctx, leaseUser, &LeaseRequest{Holder: "reader", Title: "t", Repos: []string{"dotfiles"}})
		require.NoError(t, err)
		expireLease(t, l.ID)
		active, err := ListLeases(ctx, leaseUser, "active")
		require.NoError(t, err)
		for _, a := range active.Leases {
			assert.NotEqual(t, l.ID, a.ID)
		}
	})
	t.Run("unknown lease", func(t *testing.T) {
		_, err := RenewLease(ctx, leaseUser, 99999, 0)
		assert.ErrorIs(t, err, ErrLeaseNotFound)
	})
	t.Run("someone else's lease is unknown", func(t *testing.T) {
		l, err := AcquireLease(ctx, leaseUser, &LeaseRequest{Holder: "mine", Title: "t", Repos: []string{"raycaststuff"}})
		require.NoError(t, err)
		_, err = RenewLease(ctx, &user.User{ID: 2}, l.ID, 0)
		assert.ErrorIs(t, err, ErrLeaseNotFound)
	})
}

func TestLeaseRenewProgressReview(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := context.Background()
	l, err := acquire(t, "worker", "nexus", "ai-config")
	require.NoError(t, err)

	renewed, err := RenewLease(ctx, leaseUser, l.ID, 60)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(time.Hour), renewed.ExpiresAt, time.Minute)

	two, four := int64(2), int64(4)
	p, err := ReportLeaseProgress(ctx, leaseUser, l.ID, &LeaseProgress{Note: "PR 1 open", PrsDone: &two, PrsTotal: &four})
	require.NoError(t, err)
	assert.Equal(t, int64(2), p.PrsDone)

	s := db.NewSession()
	card := &Task{}
	_, err = s.ID(l.TaskID).Get(card)
	s.Close()
	require.NoError(t, err)
	assert.InDelta(t, 0.5, card.PercentDone, 0.001)
	assert.Contains(t, card.Description, "PR 1 open")

	require.NoError(t, ReleaseLease(ctx, leaseUser, l.ID, LeaseStateReview))
	assert.Equal(t, "Review", cardBucket(t, l.TaskID))
	_, err = acquire(t, "other", "nexus")
	assert.Equal(t, []string{"nexus"}, conflictRepos(t, err), "repos stay held in review")

	require.NoError(t, ReleaseLease(ctx, leaseUser, l.ID, ""))
	assert.Equal(t, "Done", cardBucket(t, l.TaskID))
	require.NoError(t, ReleaseLease(ctx, leaseUser, l.ID, ""), "a second release does nothing")
	_, err = acquire(t, "other", "nexus")
	require.NoError(t, err)

	list, err := ListLeases(ctx, leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, list.Leases, 1)
	kinds := []string{}
	for _, e := range list.Leases[0].Events {
		kinds = append(kinds, e.Kind)
	}
	assert.Equal(t, []string{"acquired", "renewed", "progress", "review", "released"}, kinds)
}

func TestLeaseWaiters(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := context.Background()
	_, err := acquire(t, "holder", "knowledge-vault")
	require.NoError(t, err)
	w, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{Holder: "patient", Title: "wants vault", Repos: []string{"knowledge-vault"}})
	require.NoError(t, err)
	assert.Equal(t, "Waiting", cardBucket(t, w.TaskID))

	list, err := ListLeases(ctx, leaseUser, LeaseStateWaiting)
	require.NoError(t, err)
	require.Len(t, list.Waiters, 1)
	assert.Equal(t, "patient", list.Waiters[0].Holder)

	require.NoError(t, RemoveLeaseWaiter(ctx, leaseUser, w.ID))
	list, err = ListLeases(ctx, leaseUser, LeaseStateWaiting)
	require.NoError(t, err)
	assert.Empty(t, list.Waiters)
	assert.ErrorIs(t, RemoveLeaseWaiter(ctx, leaseUser, w.ID), ErrLeaseNotFound)
}

func TestLeaseBoardIsReused(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	_, err := acquire(t, "a", "one")
	require.NoError(t, err)
	_, err = acquire(t, "b", "two")
	require.NoError(t, err)

	s := db.NewSession()
	defer s.Close()
	n, err := s.Where("owner_id = ? AND title = ?", 1, LeaseBoardTitle).Count(&Project{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

// A task limit the owner puts on a lease board column never blocks a lease: the card stays where it is.
func TestLeaseBoardLimit(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	finished, err := acquire(t, "finished", "alpha")
	require.NoError(t, err)
	require.NoError(t, ReleaseLease(t.Context(), leaseUser, finished.ID, ""))
	sleepy, err := acquire(t, "sleepy", "beta")
	require.NoError(t, err)

	s := db.NewSession()
	owner, err := user.GetUserByID(s, leaseUser.ID)
	require.NoError(t, err)
	board, err := getLeaseBoard(s, owner)
	require.NoError(t, err)
	_, err = s.ID(board.buckets[leaseBucketDone]).Cols("limit").Update(&Bucket{Limit: 1})
	require.NoError(t, err)
	require.NoError(t, s.Commit())
	s.Close()
	expireLease(t, sleepy.ID)

	_, err = acquire(t, "unrelated", "gamma")
	require.NoError(t, err, "the lapse must not fail the call")
	assert.Equal(t, leaseBucketLeased, cardBucket(t, sleepy.TaskID))
}

func TestFeatureScopedLeasesAndScopeNarrowing(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	sparks, err := AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-sparks",
		Title:    "Refactor sparks",
		Repos:    []string{"nexus"},
		Paths:    []string{"nexusv2/web/js/chats/sparks.js"},
		Branch:   "feat/sparks-wheel",
		ThreadID: "thread-sparks",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"nexusv2/web/js/chats/sparks.js"}, sparks.Paths)
	assert.Equal(t, "thread-sparks", sparks.ThreadID)

	// Disjoint feature in the same repo proceeds without conflict.
	areas, err := AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-areas",
		Title:    "Areas nav",
		Repos:    []string{"nexus"},
		Paths:    []string{"nexusv2/web/js/areas"},
		Branch:   "feat/areas-nav",
		ThreadID: "thread-areas",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"nexusv2/web/js/areas"}, areas.Paths)

	// Overlapping subpath conflicts and reports peer thread_id, branch, and paths.
	_, err = AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder: "T3 thread-other",
		Title:  "Sparks follow-up",
		Repos:  []string{"nexus"},
		Paths:  []string{"nexusv2/web/js/chats"},
	})
	var conflict *ErrLeaseConflict
	require.ErrorAs(t, err, &conflict)
	require.Len(t, conflict.Conflicts, 1)
	assert.Equal(t, "thread-sparks", conflict.Conflicts[0].ThreadID)
	assert.Equal(t, "feat/sparks-wheel", conflict.Conflicts[0].Branch)
	assert.Equal(t, []string{"nexusv2/web/js/chats/sparks.js"}, conflict.Conflicts[0].Paths)

	// Narrowing a whole-repo lease frees sibling features and wakes waiters.
	require.NoError(t, ReleaseLease(ctx, leaseUser, sparks.ID, ""))
	require.NoError(t, ReleaseLease(ctx, leaseUser, areas.ID, ""))

	wide, err := AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-wide",
		Title:    "Initially wide nexus work",
		Repos:    []string{"nexus"},
		ThreadID: "thread-wide",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"*"}, wide.Paths)

	w, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-waiter",
		Title:    "Update sparks",
		Repos:    []string{"nexus"},
		Paths:    []string{"nexusv2/web/js/chats/sparks.js"},
		ThreadID: "thread-waiter",
	})
	require.NoError(t, err)
	assert.Equal(t, WaiterStateWaiting, w.State)
	assert.Equal(t, WakeOnMerge, w.WakeOn)

	narrowed, err := UpdateLease(ctx, leaseUser, wide.ID, &LeaseUpdate{
		Paths: []string{"nexusv2/web/js/wheels.js"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"nexusv2/web/js/wheels.js"}, narrowed.Paths)

	ready, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "thread-waiter")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, "scope_narrowed", ready[0].WakeReason)

	acked, err := MarkWaiterNotified(ctx, leaseUser, w.ID)
	require.NoError(t, err)
	assert.Equal(t, WaiterStateNotified, acked.State)
	assert.NotNil(t, acked.NotifiedAt)

	// Idempotent re-ack stays notified and ready_to_wake list is now empty.
	acked2, err := MarkWaiterNotified(ctx, leaseUser, w.ID)
	require.NoError(t, err)
	assert.Equal(t, WaiterStateNotified, acked2.State)
	ready, err = ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "")
	require.NoError(t, err)
	assert.Empty(t, ready)
}

func TestWaiterWakesOnMergeByDefaultAndReviewWhenOptedIn(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	lease, err := AcquireLease(ctx, leaseUser, &LeaseRequest{
		Holder:   "T3 thread-driver",
		Title:    "Sparks wheel",
		Repos:    []string{"nexus"},
		Paths:    []string{"nexusv2/web/js/chats/sparks.js"},
		Branch:   "feat/sparks-wheel",
		ThreadID: "thread-driver",
	})
	require.NoError(t, err)

	waitMerge, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
		Holder:           "T3 thread-merge-waiter",
		Title:            "Wait for merge",
		Repos:            []string{"nexus"},
		Paths:            []string{"nexusv2/web/js/chats/sparks.js"},
		ThreadID:         "thread-merge-waiter",
		BlockedByLeaseID: lease.ID,
	})
	require.NoError(t, err)
	assert.Equal(t, WakeOnMerge, waitMerge.WakeOn)

	waitReview, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
		Holder:           "T3 thread-review-waiter",
		Title:            "Wait for review",
		Repos:            []string{"nexus"},
		Paths:            []string{"nexusv2/web/js/chats/sparks.js"},
		ThreadID:         "thread-review-waiter",
		BlockedByLeaseID: lease.ID,
		WakeOn:           WakeOnReview,
	})
	require.NoError(t, err)

	// Moving to review wakes only the wake_on=review waiter.
	require.NoError(t, ReleaseLeaseWithOptions(ctx, leaseUser, lease.ID, &LeaseReleaseOptions{
		State:  LeaseStateReview,
		Branch: "feat/sparks-wheel",
		PRURL:  "https://github.com/lsannicolas/nexus/pull/999",
	}))

	ready, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, waitReview.ID, ready[0].ID)
	assert.Equal(t, LeaseStateReview, ready[0].WakeReason)
	assert.Equal(t, "feat/sparks-wheel", ready[0].WakeBranch)
	assert.Equal(t, "https://github.com/lsannicolas/nexus/pull/999", ready[0].WakePRURL)

	// Releasing with merged_sha wakes the default wake_on=merge waiter.
	require.NoError(t, ReleaseLeaseWithOptions(ctx, leaseUser, lease.ID, &LeaseReleaseOptions{
		State:     LeaseStateReleased,
		Branch:    "feat/sparks-wheel",
		PRURL:     "https://github.com/lsannicolas/nexus/pull/999",
		MergedSHA: "abcdef1234567890",
	}))

	ready, err = ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "thread-merge-waiter")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, waitMerge.ID, ready[0].ID)
	assert.Equal(t, "merged", ready[0].WakeReason)
	assert.Equal(t, "abcdef1234567890", ready[0].WakeSHA)
}

// What the waiter asked for decides, not the event that came last (SL-180).
func TestReviewWaiterWakesInEitherOrderOfEvents(t *testing.T) {
	review := &LeaseReleaseOptions{State: LeaseStateReview}
	release := &LeaseReleaseOptions{State: LeaseStateReleased}
	tests := []struct {
		name          string
		first, second func(t *testing.T, lease, other *Lease, session *AgentSession)
	}{
		{
			name: "review, then release",
			first: func(t *testing.T, lease, _ *Lease, session *AgentSession) {
				require.NoError(t, EndAgentSession(t.Context(), leaseUser, session.ID, false))
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, lease.ID, review))
			},
			second: func(t *testing.T, _, other *Lease, _ *AgentSession) {
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, other.ID, release))
			},
		},
		{
			name: "release, then review",
			first: func(t *testing.T, _, other *Lease, session *AgentSession) {
				require.NoError(t, EndAgentSession(t.Context(), leaseUser, session.ID, false))
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, other.ID, release))
			},
			second: func(t *testing.T, lease, _ *Lease, _ *AgentSession) {
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, lease.ID, review))
			},
		},
		{
			name: "review, then the end of a session",
			first: func(t *testing.T, lease, other *Lease, _ *AgentSession) {
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, lease.ID, review))
				require.NoError(t, ReleaseLeaseWithOptions(t.Context(), leaseUser, other.ID, release))
			},
			second: func(t *testing.T, _, _ *Lease, session *AgentSession) {
				require.NoError(t, EndAgentSession(t.Context(), leaseUser, session.ID, false))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db.LoadAndAssertFixtures(t)
			ctx := t.Context()
			lease, err := acquire(t, "one", "nexus")
			require.NoError(t, err)
			other, err := acquire(t, "two", "ui-kit")
			require.NoError(t, err)
			session, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{Holder: "T3 three", Title: "Three", Repo: "dumbpad", ThreadID: "three"})
			require.NoError(t, err)
			for _, wakeOn := range []string{WakeOnReview, WakeOnMerge} {
				_, err = AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
					Holder: "T3 " + wakeOn,
					Title:  wakeOn,
					Repos:  []string{"nexus", "ui-kit", "dumbpad"},
					WakeOn: wakeOn,
				})
				require.NoError(t, err)
			}
			ready := func() (titles []string) {
				waiters, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "", "")
				require.NoError(t, err)
				for _, w := range waiters {
					titles = append(titles, w.Title)
				}
				return titles
			}

			tt.first(t, lease, other, session)
			assert.Empty(t, ready(), "one of them is still in the way")
			tt.second(t, lease, other, session)
			assert.Equal(t, []string{WakeOnReview}, ready(), "the other one waits for the merge")

			require.NoError(t, ReleaseLeaseWithOptions(ctx, leaseUser, lease.ID, release))
			assert.ElementsMatch(t, []string{WakeOnReview, WakeOnMerge}, ready())
		})
	}
}

// The blocker can end between an agent's 409 and its park. No later release would wake that waiter.
func TestWaiterParkedAfterItsBlockerEndedIsReady(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	park := func(r *LeaseRequest) *LeaseWaiter {
		t.Helper()
		r.Holder = "T3 late"
		r.Title = "Parked late"
		r.Repos = []string{"nexus"}
		w, err := AddLeaseWaiter(ctx, leaseUser, r)
		require.NoError(t, err)
		return w
	}

	lease, err := acquire(t, "driver", "nexus")
	require.NoError(t, err)
	assert.Equal(t, WaiterStateWaiting, park(&LeaseRequest{}).State, "the repo is held")
	assert.Equal(t, WaiterStateWaiting, park(&LeaseRequest{BlockedByLeaseID: lease.ID}).State, "the named lease is held")

	require.NoError(t, ReleaseLeaseWithOptions(ctx, leaseUser, lease.ID, &LeaseReleaseOptions{
		State:  LeaseStateReview,
		Branch: "feat/driver",
	}))
	assert.Equal(t, WaiterStateWaiting, park(&LeaseRequest{BlockedByLeaseID: lease.ID}).State, "it waits for the merge")
	reviewed := park(&LeaseRequest{BlockedByLeaseID: lease.ID, WakeOn: WakeOnReview})
	assert.Equal(t, WaiterStateReadyToWake, reviewed.State)
	assert.Equal(t, LeaseStateReview, reviewed.WakeReason)
	assert.Equal(t, "feat/driver", reviewed.WakeBranch)

	require.NoError(t, ReleaseLease(ctx, leaseUser, lease.ID, ""))
	named := park(&LeaseRequest{BlockedByLeaseID: lease.ID})
	assert.Equal(t, WaiterStateReadyToWake, named.State)
	assert.Equal(t, LeaseStateReleased, named.WakeReason)
	unnamed := park(&LeaseRequest{ThreadID: "late"})
	assert.Equal(t, WaiterStateReadyToWake, unnamed.State)

	ready, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "late")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, unnamed.ID, ready[0].ID)
}

// A waiting thread usually holds a session or a work claim on the same repo. Its own work must not keep it asleep.
func TestWaiterIsNotBlockedByItsOwnThread(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	lease, err := acquire(t, "driver", "nexus")
	require.NoError(t, err)
	_, err = StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Holder:   "T3 follower",
		Title:    "Follow-up",
		Repo:     "nexus",
		ThreadID: "follower",
	})
	require.NoError(t, err)
	for _, thread := range []string{"follower", "stranger"} {
		_, err = AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
			Holder:   "T3 " + thread,
			Title:    thread,
			Repos:    []string{"nexus"},
			ThreadID: thread,
		})
		require.NoError(t, err)
	}

	require.NoError(t, ReleaseLease(ctx, leaseUser, lease.ID, ""))

	ready, err := ListLeaseWaiters(ctx, leaseUser, WaiterStateReadyToWake, "nexus", "")
	require.NoError(t, err)
	require.Len(t, ready, 1, "the stranger still waits behind the follower's session")
	assert.Equal(t, "follower", ready[0].ThreadID)
}

func TestOpenWaitersAreTheUnnotifiedOnes(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	lease, err := acquire(t, "driver", "nexus", "ui-kit")
	require.NoError(t, err)
	ids := map[string]int64{}
	for _, blocker := range []int64{lease.ID, 0, 0} {
		w, err := AddLeaseWaiter(ctx, leaseUser, &LeaseRequest{
			Holder:           "T3 waiter",
			Title:            "Parked",
			Repos:            []string{map[bool]string{true: "nexus", false: "free-repo"}[blocker != 0]},
			BlockedByLeaseID: blocker,
		})
		require.NoError(t, err)
		ids[w.State] = w.ID
	}
	_, err = MarkWaiterNotified(ctx, leaseUser, ids[WaiterStateReadyToWake])
	require.NoError(t, err)

	open, err := ListLeaseWaiters(ctx, leaseUser, "open", "", "")
	require.NoError(t, err)
	states := []string{}
	for _, w := range open {
		states = append(states, w.State)
	}
	assert.Equal(t, []string{WaiterStateWaiting, WaiterStateReadyToWake}, states)
}

// The contract gives every lease its events; null broke clients that iterate them.
func TestLeaseAnswersCarryTheirEvents(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	l, err := acquire(t, "worker", "nexus")
	require.NoError(t, err)
	require.Len(t, l.Events, 1)
	l, err = RenewLease(ctx, leaseUser, l.ID, 60)
	require.NoError(t, err)
	require.Len(t, l.Events, 2)
	l, err = ReportLeaseProgress(ctx, leaseUser, l.ID, &LeaseProgress{Note: "half way"})
	require.NoError(t, err)
	require.Len(t, l.Events, 3)
	assert.Equal(t, "progress", l.Events[2].Kind)
}
