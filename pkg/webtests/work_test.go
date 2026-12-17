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

package webtests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var workPermissions = []string{"read_all", "create", "claim", "note", "pr", "finish", "unclaim"}

func newAgentToken(t *testing.T, title string, permissions models.APIPermissions) string {
	t.Helper()
	s := db.NewSession()
	defer s.Close()
	u, err := user.GetUserByID(s, 1)
	require.NoError(t, err)
	tok := &models.APIToken{
		Title:          title,
		APIPermissions: permissions,
		ExpiresAt:      u.Created.AddDate(200, 0, 0),
	}
	require.NoError(t, tok.Create(s, u))
	require.NoError(t, s.Commit())
	return tok.Token
}

// The agents' token (all of leases and of work but create_ready) drives a claim end to end on /api/v1 and
// /api/v2; it cannot make Ready items, and a token without the work group cannot use the work API.
func TestWorkTokenPermission(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)

	routes := models.GetAPITokenRoutes()["work"]
	require.NotNil(t, routes, "the work permission group must be advertised")
	for _, p := range append(workPermissions, "create_ready", "promote") {
		assert.Contains(t, routes, p)
	}

	agent := newAgentToken(t, "agents", models.APIPermissions{
		"leases": {"read_all", "create", "renew", "progress", "delete", "waiters_create", "waiters_delete"},
		"work":   workPermissions,
	})
	owner := newAgentToken(t, "owner script", models.APIPermissions{"work": {"read_all", "create_ready"}})
	leasesOnly := newAgentToken(t, "leases only", models.APIPermissions{
		"leases": {"read_all", "create", "renew", "progress", "delete"},
	})

	do := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		return res
	}

	res := do(http.MethodPost, "/api/v1/work", `{"title":"agent idea","repos":["home-microservices"],"ready":true}`, agent)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"ref":"SL-1"`)
	assert.Contains(t, res.Body.String(), `"bucket":"inbox"`, "without create_ready an item lands in Inbox")

	res = do(http.MethodPost, "/api/v1/work/sl-1/claim", `{"holder":"T3 thread"}`, agent)
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"reason":"not_ready"`)

	res = do(http.MethodPost, "/api/v1/work", `{"title":"Ready for agents","repos":["vm-orchestrator"],"ready":true}`, owner)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"ready"`, "create_ready lands it in Ready")

	res = do(http.MethodGet, "/api/v1/work?state=ready", "", agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"ref":"SL-2"`)

	assert.Contains(t, res.Body.String(), `"path_claims_supported":true`)
	res = do(http.MethodPost, "/api/v1/work/SL-2/claim", `{"holder":"T3 thread","thread_url":"https://example.com/t/2","ttl_minutes":60,"paths":["services/arcade"]}`, agent)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"doing"`)
	assert.Contains(t, res.Body.String(), `"lease":{"id":`)
	assert.Contains(t, res.Body.String(), `"title":"SL-2: Ready for agents"`)
	assert.Contains(t, res.Body.String(), `"paths":["services/arcade"]`)

	res = do(http.MethodPost, "/api/v1/work/SL-2/claim", `{"holder":"other thread"}`, agent)
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"reason":"claimed","holder":"T3 thread"`)

	res = do(http.MethodPost, "/api/v1/work/SL-2/note", `{"note":"PR open"}`, agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"notes_count":1`)

	res = do(http.MethodPost, "/api/v1/work/SL-2/pr", `{"url":"https://github.com/lsannicolas/vm-orchestrator/pull/1"}`, agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"prs":["https://github.com/lsannicolas/vm-orchestrator/pull/1"]`)

	// The web UI's mount.
	res = do(http.MethodPost, "/api/v2/work/sl-2/finish", `{"state":"review"}`, agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"review"`)

	res = do(http.MethodGet, "/api/v2/work/SL-2", "", agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"claim":{"holder":"T3 thread"`)

	res = do(http.MethodPost, "/api/v1/work/SL-2/unclaim", ``, agent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"ready"`)
	assert.NotContains(t, res.Body.String(), `"claim"`)

	res = do(http.MethodPost, "/api/v1/work/SL-2/finish", `{"state":"done"}`, agent)
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"reason":"not_claimed"`)

	res = do(http.MethodGet, "/api/v1/work/SL-99", "", agent)
	assert.Equal(t, http.StatusNotFound, res.Code)

	res = do(http.MethodGet, "/api/v1/work?state=someday", "", agent)
	assert.Equal(t, http.StatusBadRequest, res.Code)

	// The owner's script token holds only read_all and create_ready: no claims.
	res = do(http.MethodPost, "/api/v1/work/SL-2/claim", `{"holder":"x"}`, owner)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// Limited to its groups: the rest of the API is refused.
	res = do(http.MethodGet, "/api/v1/projects", "", agent)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// A token without the work group cannot touch work items.
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/work"},
		{http.MethodGet, "/api/v1/work/SL-2"},
		{http.MethodPost, "/api/v1/work"},
		{http.MethodPost, "/api/v1/work/SL-2/claim"},
		{http.MethodGet, "/api/v2/work"},
	} {
		res = do(r.method, r.path, `{"title":"t","holder":"h"}`, leasesOnly)
		assert.Equal(t, http.StatusUnauthorized, res.Code, r.method+" "+r.path)
	}
	res = do(http.MethodGet, "/api/v1/leases", "", leasesOnly)
	assert.Equal(t, http.StatusOK, res.Code, "the lease group still works on its own")
}

// A token with work.promote may move an unclaimed Inbox item to Ready (idempotently), while a token without
// work.promote is refused (401) and a claimed item is refused (409 claimed).
func TestWorkPromotePermission(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)

	baseAgent := newAgentToken(t, "agents-base", models.AgentTokenPermissions(false, false, false))
	promoAgent := newAgentToken(t, "agents-promote", models.AgentTokenPermissions(true, true, false))

	do := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		return res
	}

	res := do(http.MethodPost, "/api/v1/work", `{"title":"Inbox item","repos":["home-microservices"]}`, baseAgent)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"ref":"SL-1"`)
	assert.Contains(t, res.Body.String(), `"bucket":"inbox"`)

	// Without work.promote: 401.
	res = do(http.MethodPost, "/api/v1/work/SL-1/promote", ``, baseAgent)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// With work.promote: moves Inbox -> Ready, and is idempotent once Ready.
	res = do(http.MethodPost, "/api/v1/work/SL-1/promote", ``, promoAgent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"ready"`)

	res = do(http.MethodPost, "/api/v2/work/SL-1/promote", ``, promoAgent)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"ready"`)

	// Once claimed, promote returns 409 claimed.
	res = do(http.MethodPost, "/api/v1/work/SL-1/claim", `{"holder":"T3 thread"}`, promoAgent)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	res = do(http.MethodPost, "/api/v1/work/SL-1/promote", ``, promoAgent)
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"reason":"claimed"`)
}

// The owner's side in the web UI (a session on /api/v2): moving a claimed card out of Doing, or marking it done, is a
// 409 that names the holder in its details, and a lapsed claim shows on the item until the owner clears it.
func TestWorkOwnerMoveAndClearLapse(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)
	owner := humaTokenFor(t, &testuser1)
	agent := newAgentToken(t, "agents", models.APIPermissions{
		"leases": {"read_all", "create", "renew", "progress", "delete"},
		"work":   workPermissions,
	})
	assert.Contains(t, models.GetAPITokenRoutes()["work"], "clear_lapse")

	res := humaRequest(t, e, http.MethodPost, "/api/v2/work", `{"title":"Fleet block","repos":["home-server-host"],"ready":true}`, owner, "")
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	res = humaRequest(t, e, http.MethodPost, "/api/v1/work/SL-1/claim", `{"holder":"T3 thread"}`, agent, "")
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())

	s := db.NewSession()
	project := &models.Project{}
	_, err = s.Where("identifier = ? AND owner_id = ?", "SL", testuser1.ID).Get(project)
	require.NoError(t, err)
	view := &models.ProjectView{}
	_, err = s.Where("project_id = ? AND view_kind = ?", project.ID, models.ProjectViewKindKanban).Get(view)
	require.NoError(t, err)
	ready := &models.Bucket{}
	_, err = s.Where("project_view_id = ? AND title = ?", view.ID, "Ready").Get(ready)
	require.NoError(t, err)
	move := fmt.Sprintf("/api/v2/projects/%d/views/%d/buckets/%d/tasks", project.ID, view.ID, ready.ID)

	item := &models.Task{}
	_, err = s.Where("project_id = ? AND `index` = ?", project.ID, 1).Get(item)
	require.NoError(t, err)
	res = humaRequest(t, e, http.MethodPut, move, fmt.Sprintf(`{"task_id":%d}`, item.ID), owner, "")
	assert.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"code":90001`)
	assert.Contains(t, res.Body.String(), `"reason":"claimed","holder":"T3 thread"`)
	require.NoError(t, s.Close())
	// Marking it done (the item page's Mark task done!, Ctrl or Cmd and a click on its card) moves it to Done: refused too.
	res = humaRequest(t, e, http.MethodPatch, fmt.Sprintf("/api/v2/tasks/%d", item.ID), `[{"op":"add","path":"/done","value":true}]`, owner, "application/json-patch+json")
	assert.Equal(t, http.StatusConflict, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"code":90001`)
	res = humaRequest(t, e, http.MethodGet, "/api/v2/work/SL-1", "", owner, "")
	assert.Contains(t, res.Body.String(), `"bucket":"doing"`)
	assert.Contains(t, res.Body.String(), `"claim":{"holder":"T3 thread"`)

	w := db.NewSession()
	_, err = w.Where("work_item = ?", item.ID).Cols("expires_at").Update(&models.Lease{ExpiresAt: time.Now().Add(-time.Minute)})
	require.NoError(t, err)
	require.NoError(t, w.Commit())
	require.NoError(t, w.Close())
	res = humaRequest(t, e, http.MethodGet, "/api/v2/work/SL-1", "", owner, "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"bucket":"ready"`)
	assert.Contains(t, res.Body.String(), `"lapsed":{"holder":"T3 thread"`)

	res = humaRequest(t, e, http.MethodPost, "/api/v1/work/SL-1/clear-lapse", ``, agent, "")
	assert.Equal(t, http.StatusUnauthorized, res.Code, "clear_lapse is the owner's: the agents' token lacks it")
	res = humaRequest(t, e, http.MethodPost, "/api/v2/work/SL-1/clear-lapse", ``, owner, "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.NotContains(t, res.Body.String(), `"lapsed"`)
	res = humaRequest(t, e, http.MethodPost, "/api/v2/work/SL-1/clear-lapse", ``, owner, "")
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"reason":"not_lapsed"`)
}
