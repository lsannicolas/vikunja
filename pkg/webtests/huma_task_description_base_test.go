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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"code.vikunja.io/api/pkg/db"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHumaTaskDescriptionBase(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)
	token := humaTokenFor(t, &testuser1)

	send := func(method, contentType, format string, body map[string]any) *httptest.ResponseRecorder {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/v2/tasks/1", strings.NewReader(string(payload)))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Authorization", "Bearer "+token)
		if format != "" {
			req.Header.Set("X-Vikunja-Format", format)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	patch := func(body map[string]any) *httptest.ResponseRecorder {
		return send(http.MethodPatch, "application/merge-patch+json", "", body)
	}
	store := func(description string) {
		require.Less(t, patch(map[string]any{"description": description}).Code, 400)
	}
	stored := func() (description, title string) {
		s := db.NewSession()
		defer s.Close()
		task := struct{ Description, Title string }{}
		_, err := s.Table("tasks").Where("id = 1").Get(&task)
		require.NoError(t, err)
		return task.Description, task.Title
	}
	assertRefused := func(t *testing.T, rec *httptest.ResponseRecorder, holds string) {
		t.Helper()
		require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
		answer := struct {
			Code    int
			Details struct{ Description string }
		}{}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer))
		assert.Equal(t, 4043, answer.Code)
		assert.Equal(t, holds, answer.Details.Description)
	}

	t.Run("saves over the text the edit started from", func(t *testing.T) {
		store("<p>one</p>")
		rec := patch(map[string]any{"description": "<p>one two</p>", "description_base": "<p>one</p>"})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "description_base")
		description, _ := stored()
		assert.Equal(t, "<p>one two</p>", description)
	})
	t.Run("an empty text is a text too", func(t *testing.T) {
		store("")
		require.Equal(t, http.StatusOK, patch(map[string]any{"description": "<p>one</p>", "description_base": ""}).Code)
		assertRefused(t, patch(map[string]any{"description": "<p>two</p>", "description_base": ""}), "<p>one</p>")
	})
	t.Run("refuses over a newer text and changes nothing at all", func(t *testing.T) {
		store("<p>one phone</p>")
		_, title := stored()
		assertRefused(t, patch(map[string]any{
			"title":            "not this either",
			"description":      "<p>one laptop</p>",
			"description_base": "<p>one</p>",
		}), "<p>one phone</p>")
		description, titleAfter := stored()
		assert.Equal(t, "<p>one phone</p>", description)
		assert.Equal(t, title, titleAfter)
	})
	t.Run("the same save sent again after a lost answer is no conflict", func(t *testing.T) {
		store("<p>one</p>")
		for range 2 {
			rec := patch(map[string]any{"description": "<p>one two</p>", "description_base": "<p>one</p>"})
			assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		}
	})
	t.Run("without a base the last one wins, as before", func(t *testing.T) {
		store("<p>newer</p>")
		require.Equal(t, http.StatusOK, patch(map[string]any{"description": "<p>from an agent</p>"}).Code)
		description, _ := stored()
		assert.Equal(t, "<p>from an agent</p>", description)
	})
	t.Run("a whole task", func(t *testing.T) {
		store("<p>one phone</p>")
		body := map[string]any{"title": "whole", "description": "<p>one laptop</p>", "description_base": "<p>one</p>"}
		assertRefused(t, send(http.MethodPut, "application/json", "", body), "<p>one phone</p>")
		body["description_base"] = "<p>one phone</p>"
		rec := send(http.MethodPut, "application/json", "", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
	t.Run("in markdown", func(t *testing.T) {
		store("<p>one <strong>bold</strong></p>")
		md := func(text, base string) *httptest.ResponseRecorder {
			return send(http.MethodPatch, "application/merge-patch+json", "markdown",
				map[string]any{"description": text, "description_base": base})
		}
		rec := md("one **bold** two", "one **bold**")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assertRefused(t, md("one **bold** three", "one **bold**"), "one **bold** two")
	})
	t.Run("refuses when the text changes while the save is under way", func(t *testing.T) {
		store("<p>one</p>")
		raced, err := setupTestEnv()
		require.NoError(t, err)
		store("<p>one</p>")
		// A PATCH reads the task first. The other save lands right after that.
		raced.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c *echo.Context) error {
				err := next(c)
				if c.Request().Method == http.MethodGet {
					store("<p>one phone</p>")
				}
				return err
			}
		})
		rec := humaRequest(t, raced, http.MethodPatch, "/api/v2/tasks/1",
			`{"description":"<p>one laptop</p>","description_base":"<p>one</p>"}`, token, "application/merge-patch+json")
		assertRefused(t, rec, "<p>one phone</p>")
		description, _ := stored()
		assert.Equal(t, "<p>one phone</p>", description)
	})
	t.Run("of saves at the same moment one gets through", func(t *testing.T) {
		if os.Getenv("VIKUNJA_TESTS_USE_CONFIG") != "1" {
			t.Skip("the in-memory test database answers \"table is locked\" instead of letting saves queue")
		}
		for round := range 20 {
			base := fmt.Sprintf("<p>round %d</p>", round)
			store(base)
			const savers = 4
			codes := [savers]int{}
			var wg sync.WaitGroup
			for i := range savers {
				wg.Go(func() {
					codes[i] = patch(map[string]any{
						"description":      fmt.Sprintf("<p>round %d by %d</p>", round, i),
						"description_base": base,
					}).Code
				})
			}
			wg.Wait()
			winner := -1
			for i, code := range codes {
				if code == http.StatusOK {
					require.Equal(t, -1, winner, "two saves got through: %v", codes)
					winner = i
					continue
				}
				require.Equal(t, http.StatusConflict, code, "%v", codes)
			}
			require.NotEqual(t, -1, winner, "%v", codes)
			description, _ := stored()
			require.Equal(t, fmt.Sprintf("<p>round %d by %d</p>", round, winner), description)
		}
	})
}
