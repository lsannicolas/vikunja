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
	"strings"
	"testing"

	"code.vikunja.io/api/pkg/db"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A PATCH reads the task and stores it a moment later. A change that lands in between must survive it.
func TestHumaTaskPatchKeepsOtherChanges(t *testing.T) {
	patchWhile := func(t *testing.T, change map[string]any, patch, contentType string) string {
		e, err := setupTestEnv()
		require.NoError(t, err)
		e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c *echo.Context) error {
				err := next(c)
				if c.Request().Method == http.MethodGet && strings.HasSuffix(c.Request().URL.Path, "/tasks/1") {
					s := db.NewSession()
					defer s.Close()
					_, dbErr := s.Table("tasks").Where("id = 1").Update(change)
					require.NoError(t, dbErr)
					require.NoError(t, s.Commit())
				}
				return err
			}
		})
		rec := humaRequest(t, e, http.MethodPatch, "/api/v2/tasks/1", patch, humaTokenFor(t, &testuser1), contentType)
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		return rec.Body.String()
	}

	for contentType, patch := range map[string]string{
		"application/json-patch+json":  `[{"op":"add","path":"/priority","value":4}]`,
		"application/merge-patch+json": `{"priority":4}`,
	} {
		t.Run(contentType, func(t *testing.T) {
			body := patchWhile(t, map[string]any{
				"title":       "an agent's title",
				"description": "an agent's findings",
				"done":        true,
			}, patch, contentType)
			db.AssertExists(t, "tasks", map[string]interface{}{
				"id":          1,
				"title":       "an agent's title",
				"description": "an agent's findings",
				"done":        true,
				"priority":    4,
			}, false)
			assert.Contains(t, body, `"title":"an agent's title"`)
		})
	}

	for name, patch := range map[string]string{
		"only relations":                    `{"is_favorite":true,"assignees":[],"reminders":[]}`,
		"a relation and a read-only field":  `{"is_favorite":true,"index":773,"created":"2025-01-01T00:00:00Z"}`,
		"only fields a task update ignores": `{"labels":[],"index":773,"position":1234,"created":"2025-01-01T00:00:00Z"}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := patchWhile(t, map[string]any{
				"description": "an agent's findings",
				"index":       742,
			}, patch, "application/merge-patch+json")
			db.AssertExists(t, "tasks", map[string]interface{}{
				"id":          1,
				"description": "an agent's findings",
				"index":       742,
			}, false)
			assert.Contains(t, body, `"description":"an agent's findings"`)
			assert.Contains(t, body, `"index":742`)
		})
	}

	t.Run("a patch that stores nothing still needs write access", func(t *testing.T) {
		e, err := setupTestEnv()
		require.NoError(t, err)
		rec := humaRequest(t, e, http.MethodPatch, "/api/v2/tasks/18", `{"position":1234}`, humaTokenFor(t, &testuser1), "application/merge-patch+json")
		assert.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())
	})

	t.Run("the last one wins on the same field", func(t *testing.T) {
		patchWhile(t, map[string]any{"title": "an agent's title"}, `{"title":"mine"}`, "application/merge-patch+json")
		db.AssertExists(t, "tasks", map[string]interface{}{
			"id":    1,
			"title": "mine",
		}, false)
	})

	t.Run("a whole stale task from an old page still replaces every field it carries", func(t *testing.T) {
		patchWhile(t, map[string]any{"index": 1},
			`[{"op":"add","path":"/title","value":"old page"},{"op":"add","path":"/description","value":"old words"},{"op":"add","path":"/done","value":true}]`,
			"application/json-patch+json")
		db.AssertExists(t, "tasks", map[string]interface{}{
			"id":          1,
			"title":       "old page",
			"description": "old words",
			"done":        true,
		}, false)
	})
}
