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
	"strconv"
	"sync"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
)

func newWorkItem(t *testing.T, title string, ready bool, repos ...string) *WorkItem {
	t.Helper()
	item, err := CreateWorkItem(t.Context(), leaseUser, &WorkNewItem{Title: title, Repos: repos, Ready: ready}, true)
	require.NoError(t, err)
	return item
}

func claimItem(t *testing.T, ref, holder string, repos ...string) (*WorkItem, *Lease, error) {
	t.Helper()
	return ClaimWorkItem(t.Context(), leaseUser, ref, &WorkClaimRequest{Holder: holder, Repos: repos})
}

func workRefusal(t *testing.T, err error) *ErrWorkConflict {
	t.Helper()
	var refused *ErrWorkConflict
	require.ErrorAs(t, err, &refused)
	return refused
}

func getItem(t *testing.T, ref string) *WorkItem {
	t.Helper()
	item, err := GetWorkItem(t.Context(), leaseUser, ref)
	require.NoError(t, err)
	return item
}

// onWorkBoard changes the Work board the way the owner would in the web UI.
func onWorkBoard(t *testing.T, change func(s *xorm.Session, owner *user.User, b *leaseBoard) error) {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	owner, err := user.GetUserByID(s, leaseUser.ID)
	require.NoError(t, err)
	b, err := getWorkBoard(s, owner)
	require.NoError(t, err)
	require.NoError(t, change(s, owner, b))
	require.NoError(t, s.Commit())
}

func limitColumn(t *testing.T, column string, limit int64) {
	t.Helper()
	onWorkBoard(t, func(s *xorm.Session, _ *user.User, b *leaseBoard) error {
		_, err := s.ID(b.buckets[column]).Cols("limit").Update(&Bucket{Limit: limit})
		return err
	})
}

func TestWorkCreateAndFind(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()

	draft, err := CreateWorkItem(ctx, leaseUser, &WorkNewItem{
		Title:       "Fix the backup timer",
		Description: "## Brief\n\nKeep the `--offsite` flag.",
		Repos:       []string{"home-microservices", "home-server-host"},
		Priority:    3,
	}, true)
	require.NoError(t, err)
	assert.Equal(t, "SL-1", draft.Ref)
	assert.Equal(t, "inbox", draft.Bucket)
	assert.Equal(t, []string{"home-microservices", "home-server-host"}, draft.Repos)
	assert.Equal(t, []string{"repo:home-microservices", "repo:home-server-host"}, draft.Labels)
	assert.Equal(t, int64(3), draft.Priority)
	assert.Contains(t, draft.Description, "## Brief", "the brief round-trips as markdown")
	assert.Contains(t, draft.Description, "`--offsite`")
	assert.Nil(t, draft.Claim)
	assert.Empty(t, draft.Prs)

	t.Run("ready needs create_ready", func(t *testing.T) {
		ctx := t.Context()
		asked, err := CreateWorkItem(ctx, leaseUser, &WorkNewItem{Title: "agent idea", Ready: true}, false)
		require.NoError(t, err)
		assert.Equal(t, "inbox", asked.Bucket)
		allowed := newWorkItem(t, "owner's pick", true)
		assert.Equal(t, "ready", allowed.Bucket)
	})
	t.Run("ref in any case, or the task id", func(t *testing.T) {
		ctx := t.Context()
		assert.Equal(t, draft.ID, getItem(t, "sl-1").ID)
		assert.Equal(t, draft.ID, getItem(t, " SL-1 ").ID)
		assert.Equal(t, draft.ID, getItem(t, strconv.FormatInt(draft.ID, 10)).ID)
		for _, ref := range []string{"SL-999", "XX-1", "SL-", "SL-0", "1"} {
			_, err := GetWorkItem(ctx, leaseUser, ref)
			require.ErrorIs(t, err, ErrWorkItemNotFound, ref) // task 1 is a fixture outside the Work project
		}
	})
	t.Run("lists by column", func(t *testing.T) {
		ctx := t.Context()
		inbox, err := ListWorkItems(ctx, leaseUser, "inbox")
		require.NoError(t, err)
		assert.Len(t, inbox, 2)
		assert.Equal(t, draft.ID, inbox[0].ID, "highest priority first")
		ready, err := ListWorkItems(ctx, leaseUser, "")
		require.NoError(t, err)
		require.Len(t, ready, 1)
		assert.Equal(t, "owner's pick", ready[0].Title)
		_, err = ListWorkItems(ctx, leaseUser, "someday")
		var bad *ErrLeaseInvalid
		require.ErrorAs(t, err, &bad)
	})
	t.Run("bad input", func(t *testing.T) {
		ctx := t.Context()
		for name, r := range map[string]*WorkNewItem{
			"no title":  {Title: " "},
			"bad repo":  {Title: "t", Repos: []string{"not a repo"}},
			"duplicate": {Title: "t", Repos: []string{"x", "x"}},
			"priority":  {Title: "t", Priority: 9},
		} {
			_, err := CreateWorkItem(ctx, leaseUser, r, true)
			var bad *ErrLeaseInvalid
			require.ErrorAs(t, err, &bad, name)
		}
	})

	s := db.NewSession()
	defer s.Close()
	n, err := s.Where("owner_id = ? AND identifier = ?", 1, WorkProjectIdentifier).Count(&Project{})
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "the Work project is made once")
}

func TestWorkConcurrentClaim(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	item := newWorkItem(t, "one item, two agents", true, "alpha")
	for round := range 10 {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range 2 {
			wg.Go(func() {
				_, _, errs[i] = claimItem(t, item.Ref, "agent-"+strconv.Itoa(i))
			})
		}
		wg.Wait()

		wins := 0
		for _, err := range errs {
			if err == nil {
				wins++
				continue
			}
			assert.Equal(t, "claimed", workRefusal(t, err).Reason)
		}
		require.Equal(t, 1, wins, "round %d: exactly one claim must win: %v", round, errs)

		_, err := UnclaimWorkItem(t.Context(), leaseUser, item.Ref, "")
		require.NoError(t, err)
	}
}

func TestWorkClaim(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	item := newWorkItem(t, "Retire the old timer", true, "home-microservices")

	claimed, lease, err := ClaimWorkItem(ctx, leaseUser, "sl-1", &WorkClaimRequest{
		Holder:    "T3 thread",
		ThreadURL: "https://example.com/t/1",
		Repos:     []string{"home-server-host", "home-microservices"},
	})
	require.NoError(t, err)
	assert.Equal(t, "doing", claimed.Bucket)
	require.NotNil(t, claimed.Claim)
	assert.Equal(t, "T3 thread", claimed.Claim.Holder)
	assert.Equal(t, lease.ID, claimed.Claim.LeaseID)
	assert.Equal(t, "SL-1: Retire the old timer", lease.Title)
	assert.Equal(t, []string{"home-microservices", "home-server-host"}, lease.Repos, "item repos, then the extra ones")
	assert.Equal(t, item.ID, lease.WorkItem)
	assert.Equal(t, item.ID, lease.TaskID, "the item is the lease's card")
	assert.Equal(t, "Doing", cardBucket(t, item.ID))

	s := db.NewSession()
	n, err := s.Where("title = ?", lease.Title).Count(&Task{})
	s.Close()
	require.NoError(t, err)
	assert.Zero(t, n, "no card of its own on the Agent leases board")

	_, err = acquire(t, "someone", "home-server-host")
	assert.Equal(t, []string{"home-server-host"}, conflictRepos(t, err), "the claim holds the extra repos too")

	_, _, err = claimItem(t, "SL-1", "late agent")
	refused := workRefusal(t, err)
	assert.Equal(t, "claimed", refused.Reason)
	assert.Equal(t, "T3 thread", refused.Holder)
	require.NotNil(t, refused.ExpiresAt)

	t.Run("an item with no repos is claimable", func(t *testing.T) {
		bare := newWorkItem(t, "Write the note", true)
		_, l, err := claimItem(t, bare.Ref, "agent")
		require.NoError(t, err)
		assert.Empty(t, l.Repos)
		_, _, err = claimItem(t, bare.Ref, "other")
		assert.Equal(t, "claimed", workRefusal(t, err).Reason)
	})
}

func TestWorkClaimNotReady(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	draft := newWorkItem(t, "Still a draft", false)
	_, _, err := claimItem(t, draft.Ref, "agent")
	assert.Equal(t, "not_ready", workRefusal(t, err).Reason)
	assert.Nil(t, getItem(t, draft.Ref).Claim)
}

func TestWorkClaimsShareRepo(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	const repo = "home-microservices"
	first := newWorkItem(t, "Overclock", true, repo)
	second := newWorkItem(t, "Spellforge", true, repo)
	var wg sync.WaitGroup
	var a, b *Lease
	var firstErr, secondErr error
	wg.Go(func() { _, a, firstErr = claimItem(t, first.Ref, "one") })
	wg.Go(func() { _, b, secondErr = claimItem(t, second.Ref, "two") })
	wg.Wait()
	require.NoError(t, firstErr)
	require.NoError(t, secondErr)
	_, err := FinishWorkItem(ctx, leaseUser, first.Ref, "review", "")
	require.NoError(t, err)
	_, _, err = claimItem(t, first.Ref, "three")
	require.Equal(t, "claimed", workRefusal(t, err).Reason)

	session, err := StartAgentSession(ctx, leaseUser, &AgentSessionRequest{
		Repo: repo, Paths: []string{"services/arcade"}, Branch: "feat/arcade", Title: "Arcade", Holder: "three",
	})
	require.NoError(t, err)
	require.Len(t, session.Overlaps, 2)
	assert.ElementsMatch(t, []int64{a.ID, b.ID}, []int64{session.Overlaps[0].ID, session.Overlaps[1].ID})
	_, err = FinishWorkItem(ctx, leaseUser, first.Ref, "done", "")
	require.NoError(t, err)
	_, err = acquire(t, "maintenance", repo)
	assert.Equal(t, []string{repo}, conflictRepos(t, err))
	_, err = FinishWorkItem(ctx, leaseUser, second.Ref, "done", "")
	require.NoError(t, err)
	_, err = acquire(t, "maintenance", repo)
	require.NoError(t, err)
}

func TestWorkClaimRacesMaintenance(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	const repo = "home-microservices"
	item := newWorkItem(t, "Ship a game", true, repo)
	var wg sync.WaitGroup
	var claimErr, maintenanceErr error
	wg.Go(func() { _, _, claimErr = claimItem(t, item.Ref, "one") })
	wg.Go(func() { _, maintenanceErr = acquire(t, "maintenance", repo) })
	wg.Wait()
	if claimErr == nil {
		assert.Equal(t, []string{repo}, conflictRepos(t, maintenanceErr))
	} else {
		require.NoError(t, maintenanceErr)
		assert.Equal(t, "repos_held", workRefusal(t, claimErr).Reason)
	}
}

func TestWorkClaimReposHeld(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	other, err := acquire(t, "other agent", "vm-orchestrator")
	require.NoError(t, err)
	item := newWorkItem(t, "Touches two repos", true, "home-microservices", "vm-orchestrator")

	_, _, err = claimItem(t, item.Ref, "agent")
	refused := workRefusal(t, err)
	assert.Equal(t, "repos_held", refused.Reason)
	require.Len(t, refused.Conflicts, 1)
	assert.Equal(t, "vm-orchestrator", refused.Conflicts[0].Repo)
	assert.Equal(t, other.ID, refused.Conflicts[0].LeaseID)
	assert.Equal(t, "other agent", refused.Conflicts[0].Holder)

	// Nothing was taken: the item is still Ready and unclaimed, its free repo still free.
	after := getItem(t, item.Ref)
	assert.Equal(t, "ready", after.Bucket)
	assert.Nil(t, after.Claim)
	free, err := acquire(t, "third", "home-microservices")
	require.NoError(t, err)
	require.NoError(t, ReleaseLease(t.Context(), leaseUser, free.ID, ""))

	t.Run("an extra repo held refuses too", func(t *testing.T) {
		bare := newWorkItem(t, "No repos of its own", true)
		_, _, err := claimItem(t, bare.Ref, "agent", "vm-orchestrator")
		assert.Equal(t, "repos_held", workRefusal(t, err).Reason)
	})

	require.NoError(t, ReleaseLease(t.Context(), leaseUser, other.ID, ""))
	_, _, err = claimItem(t, item.Ref, "agent")
	require.NoError(t, err)
}

func TestWorkClaimLapse(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	item := newWorkItem(t, "Sleepy agent", true, "knowledge-vault")
	_, first, err := claimItem(t, item.Ref, "sleepy")
	require.NoError(t, err)
	expireLease(t, first.ID)

	// Any call lapses it: the item is back in Ready, unclaimed, its repo free.
	ready, err := ListWorkItems(ctx, leaseUser, "ready")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.Equal(t, item.ID, ready[0].ID)
	assert.Nil(t, ready[0].Claim)
	done, err := ListLeases(ctx, leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, done.Leases, 1)
	assert.Equal(t, LeaseStateLapsed, done.Leases[0].State)
	assert.Equal(t, item.ID, done.Leases[0].WorkItem)

	t.Run("a claim lapses a stale claim itself", func(t *testing.T) {
		_, second, err := claimItem(t, item.Ref, "second")
		require.NoError(t, err)
		expireLease(t, second.ID)
		claimed, _, err := claimItem(t, item.Ref, "third")
		require.NoError(t, err)
		assert.Equal(t, "third", claimed.Claim.Holder)
		assert.Equal(t, "doing", claimed.Bucket)
	})
	t.Run("a card the owner moved stays put", func(t *testing.T) {
		moved := newWorkItem(t, "Owner takes it back", true)
		_, l, err := claimItem(t, moved.Ref, "agent")
		require.NoError(t, err)
		onWorkBoard(t, func(s *xorm.Session, owner *user.User, b *leaseBoard) error {
			return b.move(s, owner, moved.ID, workInbox)
		})
		expireLease(t, l.ID)
		after := getItem(t, moved.Ref)
		assert.Nil(t, after.Claim)
		assert.Equal(t, "inbox", after.Bucket)
	})
}

// A lapse sends the item back to Ready; the item says so (when, who, how many PRs) until it is claimed again or the
// owner clears it.
func TestWorkLapseShows(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	item := newWorkItem(t, "Lease column polish", true, "vikunja")
	_, l, err := ClaimWorkItem(ctx, leaseUser, item.Ref, &WorkClaimRequest{Holder: "T3 · Board polish", ThreadURL: "https://example.com/t/4"})
	require.NoError(t, err)
	for _, n := range []string{"3", "4"} {
		_, err := AddWorkItemPR(ctx, leaseUser, item.Ref, "https://github.com/lsannicolas/vikunja/pull/"+n)
		require.NoError(t, err)
	}
	_, err = ReportLeaseProgress(ctx, leaseUser, l.ID, &LeaseProgress{Note: "1 merged", PrsDone: new(int64(1)), PrsTotal: new(int64(2))})
	require.NoError(t, err)
	expireLease(t, l.ID)

	lapsed := getItem(t, item.Ref)
	assert.Equal(t, "ready", lapsed.Bucket)
	assert.Nil(t, lapsed.Claim)
	require.NotNil(t, lapsed.Lapsed)
	assert.Equal(t, "T3 · Board polish", lapsed.Lapsed.Holder)
	assert.Equal(t, "https://example.com/t/4", lapsed.Lapsed.ThreadURL)
	assert.Equal(t, l.ID, lapsed.Lapsed.LeaseID)
	assert.Equal(t, int64(1), lapsed.Lapsed.PrsDone)
	assert.Equal(t, int64(2), lapsed.Lapsed.PrsTotal)
	assert.WithinDuration(t, time.Now().Add(-time.Minute), lapsed.Lapsed.LapsedAt, 5*time.Second, "when the claim ran out")
	ready, err := ListWorkItems(ctx, leaseUser, "ready")
	require.NoError(t, err)
	require.Len(t, ready, 1)
	assert.NotNil(t, ready[0].Lapsed, "the list shows it too")

	cleared, err := ClearWorkItemLapse(ctx, leaseUser, item.Ref)
	require.NoError(t, err)
	assert.Nil(t, cleared.Lapsed)
	assert.Equal(t, "ready", cleared.Bucket)
	_, err = ClearWorkItemLapse(ctx, leaseUser, item.Ref)
	assert.Equal(t, "not_lapsed", workRefusal(t, err).Reason)
	done, err := ListLeases(ctx, leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, done.Leases, 1)
	kinds := []string{}
	for _, e := range done.Leases[0].Events {
		kinds = append(kinds, e.Kind)
	}
	assert.Equal(t, []string{"acquired", "pr", "pr", "progress", "lapsed", "cleared"}, kinds, "the timeline keeps the lapse")

	t.Run("a new claim ends the lapse", func(t *testing.T) {
		ctx := t.Context()
		_, second, err := claimItem(t, item.Ref, "sleepy")
		require.NoError(t, err)
		expireLease(t, second.ID)
		require.NotNil(t, getItem(t, item.Ref).Lapsed, "a second lapse shows again")
		claimed, _, err := claimItem(t, item.Ref, "awake")
		require.NoError(t, err)
		assert.Nil(t, claimed.Lapsed)
		released, err := UnclaimWorkItem(ctx, leaseUser, item.Ref, "")
		require.NoError(t, err)
		assert.Nil(t, released.Lapsed, "a release is not a lapse")
		_, err = ClearWorkItemLapse(ctx, leaseUser, item.Ref)
		assert.Equal(t, "not_lapsed", workRefusal(t, err).Reason)
	})
	t.Run("an item never claimed has nothing to clear", func(t *testing.T) {
		fresh := newWorkItem(t, "Fresh", true)
		assert.Nil(t, fresh.Lapsed)
		_, err := ClearWorkItemLapse(t.Context(), leaseUser, fresh.Ref)
		assert.Equal(t, "not_lapsed", workRefusal(t, err).Reason)
	})
}

// A lapse found hours late (nothing called the API overnight) still lapsed when the claim ran out: the item, the
// lease and the lease's timeline all say the claim's end, not the time of the call that noticed it.
func TestWorkLapseKeepsItsTime(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	item := newWorkItem(t, "Overnight", true)
	_, l, err := claimItem(t, item.Ref, "T3 · Night shift")
	require.NoError(t, err)
	ranOut := time.Now().Add(-3 * time.Hour).UTC().Truncate(time.Second)
	s := db.NewSession()
	_, err = s.ID(l.ID).Cols("expires_at").Update(&Lease{ExpiresAt: ranOut})
	require.NoError(t, err)
	require.NoError(t, s.Commit())
	require.NoError(t, s.Close())

	lapsed := getItem(t, item.Ref) // the first call since the claim ran out notices the lapse
	require.NotNil(t, lapsed.Lapsed)
	assert.WithinDuration(t, ranOut, lapsed.Lapsed.LapsedAt, 0)
	done, err := ListLeases(t.Context(), leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, done.Leases, 1)
	require.NotNil(t, done.Leases[0].EndedAt)
	assert.WithinDuration(t, ranOut, *done.Leases[0].EndedAt, 0)
	last := done.Leases[0].Events[len(done.Leases[0].Events)-1]
	assert.Equal(t, LeaseStateLapsed, last.Kind)
	assert.WithinDuration(t, ranOut, last.Created, 0)
}

// The owner's card move (Vikunja's task bucket route) may not take a claimed item out of Doing and Review: it is a
// 409 that names the holder, and the board stays as it was.
func TestWorkClaimedCardMove(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	item := newWorkItem(t, "Fleet block", true, "home-server-host")
	_, l, err := claimItem(t, item.Ref, "T3 · Fleet block sweep")
	require.NoError(t, err)
	free := newWorkItem(t, "Free", true)

	moveBy := func(taskID int64, column string) error {
		var refusal error
		onWorkBoard(t, func(s *xorm.Session, owner *user.User, b *leaseBoard) error {
			move := &TaskBucket{TaskID: taskID, BucketID: b.buckets[column], ProjectViewID: b.viewID, ProjectID: b.projectID}
			can, err := move.CanUpdate(s, owner)
			if err != nil {
				refusal = err
				return nil //nolint:nilerr // the refusal is what the test checks; the board stays unchanged
			}
			require.True(t, can)
			return move.Update(s, owner)
		})
		return refusal
	}

	for _, column := range []string{workReady, workInbox, workDone} {
		err := moveBy(item.ID, column)
		refused := workRefusal(t, err)
		assert.Equal(t, "claimed", refused.Reason, column)
		assert.Equal(t, "T3 · Fleet block sweep", refused.Holder)
		assert.Equal(t, 409, refused.HTTPError().HTTPCode)
		assert.Equal(t, ErrCodeWorkItemClaimed, refused.HTTPError().Code)
	}
	assert.Equal(t, "doing", getItem(t, item.Ref).Bucket)
	require.NoError(t, moveBy(item.ID, workReview), "Doing and Review are the claim's columns")
	require.NoError(t, moveBy(item.ID, workDoing))
	require.NoError(t, moveBy(free.ID, workInbox), "an unclaimed item moves freely")

	expireLease(t, l.ID)
	require.NoError(t, moveBy(item.ID, workInbox), "a claim past its end holds nothing")
}

// Vikunja's task update moves a card too: done sends it to Done, a project move off the board. On a claimed item both
// are the same 409 as a drag, and nothing changes; its other fields stay the owner's to edit.
func TestWorkClaimedTaskUpdate(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	item := newWorkItem(t, "Fleet block", true)
	_, l, err := claimItem(t, item.Ref, "T3 · Fleet block sweep")
	require.NoError(t, err)

	update := func(change *Task, fields ...string) error {
		var refusal error
		onWorkBoard(t, func(s *xorm.Session, owner *user.User, _ *leaseBoard) error {
			change.ID = item.ID
			if err := change.updateSingleTask(s, owner, fields); err != nil {
				refusal = err
			}
			return nil
		})
		return refusal
	}

	refused := workRefusal(t, update(&Task{Done: true}, "done"))
	assert.Equal(t, "claimed", refused.Reason)
	assert.Equal(t, "T3 · Fleet block sweep", refused.Holder)
	assert.Equal(t, "The work item is claimed by T3 (Fleet block sweep): release the claim before moving it out of Doing or Review.",
		refused.HTTPError().Message, "the message names the holder without its middle dot")
	assert.Equal(t, "claimed", workRefusal(t, update(&Task{ProjectID: 1}, "project_id")).Reason)
	after := getItem(t, item.Ref)
	assert.Equal(t, "doing", after.Bucket)
	assert.NotNil(t, after.Claim)

	require.NoError(t, update(&Task{Title: "Fleet block, renamed"}, "title"), "a claimed item's title is the owner's")
	assert.Equal(t, "Fleet block, renamed", getItem(t, item.Ref).Title)

	expireLease(t, l.ID)
	require.NoError(t, update(&Task{Done: true}, "done"), "a claim past its end holds nothing")
	assert.Equal(t, "done", getItem(t, item.Ref).Bucket)
}

func TestWorkNotesPRsAndFinish(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	item := newWorkItem(t, "Ship the fix", true, "nexus")
	_, lease, err := claimItem(t, item.Ref, "worker")
	require.NoError(t, err)

	noted, err := NoteWorkItem(ctx, leaseUser, item.Ref, "PR 1 is open")
	require.NoError(t, err)
	assert.Equal(t, int64(1), noted.NotesCount)
	s := db.NewSession()
	comment := &TaskComment{}
	has, err := s.Where("task_id = ?", item.ID).Get(comment)
	s.Close()
	require.NoError(t, err)
	require.True(t, has)
	assert.Contains(t, comment.Comment, "worker: PR 1 is open")
	assert.Equal(t, int64(1), comment.AuthorID, "written as the owner")

	pr := "https://github.com/lsannicolas/nexus/pull/7"
	withPR, err := AddWorkItemPR(ctx, leaseUser, item.Ref, pr)
	require.NoError(t, err)
	assert.Equal(t, []string{pr}, withPR.Prs)
	_, err = AddWorkItemPR(ctx, leaseUser, item.Ref, pr)
	require.NoError(t, err, "the same URL again changes nothing")
	_, err = AddWorkItemPR(ctx, leaseUser, item.Ref, "javascript:alert(1)")
	var bad *ErrLeaseInvalid
	require.ErrorAs(t, err, &bad)
	held, err := ListLeases(ctx, leaseUser, "active")
	require.NoError(t, err)
	require.Len(t, held.Leases, 1)
	assert.Equal(t, int64(1), held.Leases[0].PrsTotal)

	review, err := FinishWorkItem(ctx, leaseUser, item.Ref, "review", "")
	require.NoError(t, err)
	assert.Equal(t, "review", review.Bucket)
	require.NotNil(t, review.Claim, "review keeps the lease")
	_, err = acquire(t, "other", "nexus")
	assert.Equal(t, []string{"nexus"}, conflictRepos(t, err), "repos stay held while the deploy runs")
	_, err = RenewLease(ctx, leaseUser, lease.ID, 60)
	require.NoError(t, err, "the claim is renewed with the lease API")
	assert.Equal(t, "Review", cardBucket(t, item.ID), "a renew leaves the card where it is")

	done, err := FinishWorkItem(ctx, leaseUser, item.Ref, "done", "deployed")
	require.NoError(t, err)
	assert.Equal(t, "done", done.Bucket)
	assert.Nil(t, done.Claim)
	assert.Equal(t, []string{pr}, done.Prs, "PRs stay on the item")
	assert.Equal(t, int64(2), done.NotesCount)
	s = db.NewSession()
	task := &Task{}
	_, err = s.ID(item.ID).Get(task)
	s.Close()
	require.NoError(t, err)
	assert.True(t, task.Done, "Done is the done bucket")
	_, err = acquire(t, "other", "nexus")
	require.NoError(t, err, "done releases the lease")

	_, err = FinishWorkItem(ctx, leaseUser, item.Ref, "done", "")
	assert.Equal(t, "not_claimed", workRefusal(t, err).Reason)
	_, err = FinishWorkItem(ctx, leaseUser, item.Ref, "shipped", "")
	require.ErrorAs(t, err, &bad)
}

func TestWorkUnclaim(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	ctx := t.Context()
	item := newWorkItem(t, "Too big for one session", true, "ai-config")
	_, lease, err := claimItem(t, item.Ref, "agent")
	require.NoError(t, err)

	back, err := UnclaimWorkItem(ctx, leaseUser, item.Ref, "splitting it first")
	require.NoError(t, err)
	assert.Equal(t, "ready", back.Bucket)
	assert.Nil(t, back.Claim)
	assert.Equal(t, int64(1), back.NotesCount)
	done, err := ListLeases(ctx, leaseUser, "done")
	require.NoError(t, err)
	require.Len(t, done.Leases, 1)
	assert.Equal(t, lease.ID, done.Leases[0].ID)
	assert.Equal(t, LeaseStateReleased, done.Leases[0].State)

	_, err = UnclaimWorkItem(ctx, leaseUser, item.Ref, "")
	assert.Equal(t, "not_claimed", workRefusal(t, err).Reason)
	_, err = NoteWorkItem(ctx, leaseUser, item.Ref, "hello")
	assert.Equal(t, "not_claimed", workRefusal(t, err).Reason)

	t.Run("releasing the claim's lease is an unclaim", func(t *testing.T) {
		ctx := t.Context()
		_, l, err := claimItem(t, item.Ref, "agent")
		require.NoError(t, err)
		require.NoError(t, ReleaseLease(ctx, leaseUser, l.ID, LeaseStateReview))
		assert.Equal(t, "review", getItem(t, item.Ref).Bucket)
		require.NoError(t, ReleaseLease(ctx, leaseUser, l.ID, ""))
		after := getItem(t, item.Ref)
		assert.Equal(t, "ready", after.Bucket)
		assert.Nil(t, after.Claim)
	})
}

// The owner's board rules (an archived Work project, a column at its task limit) may refuse new work, never the end
// of a claim: a lapse, an unclaim or a release leaves the card where it is, and no other call fails.
func TestWorkBoardRules(t *testing.T) {
	ended := func(t *testing.T, items ...*WorkItem) {
		t.Helper()
		for _, item := range items {
			after := getItem(t, item.Ref)
			assert.Nil(t, after.Claim, item.Ref)
			assert.Equal(t, "doing", after.Bucket, "%s: the card stays where it is", item.Ref)
		}
	}

	t.Run("an archived Work project", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		lapsing := newWorkItem(t, "lapses", true, "alpha")
		unclaimed := newWorkItem(t, "unclaimed", true, "beta")
		waiting := newWorkItem(t, "still in Ready", true)
		_, l, err := claimItem(t, lapsing.Ref, "sleepy")
		require.NoError(t, err)
		_, _, err = claimItem(t, unclaimed.Ref, "agent")
		require.NoError(t, err)
		onWorkBoard(t, func(s *xorm.Session, _ *user.User, b *leaseBoard) error {
			_, err := s.ID(b.projectID).Cols("is_archived").Update(&Project{IsArchived: true})
			return err
		})
		expireLease(t, l.ID)

		_, err = acquire(t, "unrelated", "gamma")
		require.NoError(t, err, "the lapse must not fail the call")
		_, err = FinishWorkItem(t.Context(), leaseUser, unclaimed.Ref, "review", "")
		assert.True(t, IsErrProjectIsArchived(err), "finish moves the card as a drag does: %v", err)
		assert.NotNil(t, getItem(t, unclaimed.Ref).Claim, "a refused finish keeps the claim")
		_, err = UnclaimWorkItem(t.Context(), leaseUser, unclaimed.Ref, "")
		require.NoError(t, err)
		ended(t, lapsing, unclaimed)
		_, _, err = claimItem(t, waiting.Ref, "agent")
		assert.True(t, IsErrProjectIsArchived(err), "an archived board takes no new claim: %v", err)
	})

	t.Run("Ready at its limit", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		lapsing := newWorkItem(t, "lapses", true, "alpha")
		unclaimed := newWorkItem(t, "unclaimed", true, "beta")
		released := newWorkItem(t, "released through the lease API", true)
		claims := map[int64]*Lease{}
		for _, item := range []*WorkItem{lapsing, unclaimed, released} {
			_, l, err := claimItem(t, item.Ref, "agent")
			require.NoError(t, err)
			claims[item.ID] = l
		}
		newWorkItem(t, "next in line", true)
		limitColumn(t, workReady, 1)
		expireLease(t, claims[lapsing.ID].ID)

		_, err := acquire(t, "unrelated", "gamma")
		require.NoError(t, err, "the lapse must not fail the call")
		_, err = UnclaimWorkItem(t.Context(), leaseUser, unclaimed.Ref, "")
		require.NoError(t, err)
		require.NoError(t, ReleaseLease(t.Context(), leaseUser, claims[released.ID].ID, ""), "DELETE /leases/{id}")
		ended(t, lapsing, unclaimed, released)
	})

	t.Run("Doing at its limit refuses a claim", func(t *testing.T) {
		db.LoadAndAssertFixtures(t)
		first := newWorkItem(t, "first", true, "alpha")
		second := newWorkItem(t, "second", true, "beta")
		_, _, err := claimItem(t, first.Ref, "agent-1")
		require.NoError(t, err)
		limitColumn(t, workDoing, 1)

		_, _, err = claimItem(t, second.Ref, "agent-2")
		assert.Equal(t, "doing_full", workRefusal(t, err).Reason)
		after := getItem(t, second.Ref)
		assert.Equal(t, "ready", after.Bucket, "nothing was taken")
		assert.Nil(t, after.Claim)
		_, err = acquire(t, "check", "beta")
		require.NoError(t, err, "its repo is still free")
	})
}
