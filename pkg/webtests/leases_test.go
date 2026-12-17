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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A token whose permissions are only the "leases" group can use the lease API
// and nothing else; a token without it cannot use the lease API.
func TestLeaseTokenPermission(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)

	routes := models.GetAPITokenRoutes()["leases"]
	require.NotNil(t, routes, "the leases permission group must be advertised")
	for _, p := range []string{"read_all", "create", "renew", "progress", "delete", "waiters_create", "waiters_delete"} {
		assert.Contains(t, routes, p)
	}

	s := db.NewSession()
	u, err := user.GetUserByID(s, 1)
	require.NoError(t, err)
	tok := &models.APIToken{
		Title:          "lease agent",
		APIPermissions: models.APIPermissions{"leases": {"read_all", "create", "renew", "progress", "delete", "waiters_create", "waiters_delete"}},
		ExpiresAt:      u.Created.AddDate(200, 0, 0),
	}
	require.NoError(t, tok.Create(s, u))
	require.NoError(t, s.Commit())
	s.Close()

	do := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		return res
	}

	res := do(http.MethodPost, "/api/v1/leases", `{"holder":"agent","title":"t","repos":["home-microservices"]}`, tok.Token)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"repos":["home-microservices"]`)

	res = do(http.MethodPost, "/api/v1/leases", `{"holder":"other","title":"t","repos":["home-microservices"]}`, tok.Token)
	assert.Equal(t, http.StatusConflict, res.Code)
	assert.Contains(t, res.Body.String(), `"conflicts":[{"repo":"home-microservices"`)

	res = do(http.MethodPost, "/api/v1/leases", `{"holder":"x","title":"t","repos":[]}`, tok.Token)
	assert.Equal(t, http.StatusBadRequest, res.Code)

	res = do(http.MethodPost, "/api/v1/leases/99999/renew", `{}`, tok.Token)
	assert.Equal(t, http.StatusNotFound, res.Code)

	res = do(http.MethodGet, "/api/v1/leases?state=active", "", tok.Token)
	assert.Equal(t, http.StatusOK, res.Code)

	// Limited to leases: the rest of the API is refused.
	res = do(http.MethodGet, "/api/v1/projects", "", tok.Token)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// A token without the group cannot touch leases.
	res = do(http.MethodGet, "/api/v1/leases", "", "tk_readonly_tasks_user1_00000000abcd1234")
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	// New scope-update and waiter-wake routes work under the existing leases token group.
	res = do(http.MethodPost, "/api/v1/leases", `{"holder":"T3 a","title":"sparks","repos":["nexus"],"paths":["nexusv2/web/js/chats"],"thread_id":"t-a","branch":"feat/sparks"}`, tok.Token)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(), `"paths":["nexusv2/web/js/chats"]`)

	res = do(http.MethodGet, "/api/v1/leases/waiters?state=ready_to_wake", "", tok.Token)
	assert.Equal(t, http.StatusOK, res.Code, res.Body.String())
}
