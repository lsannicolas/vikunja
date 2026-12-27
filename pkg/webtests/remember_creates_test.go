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
	"sync"
	"testing"

	"code.vikunja.io/api/pkg/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRememberCreates(t *testing.T) {
	e, err := setupTestEnv()
	require.NoError(t, err)
	token := humaTokenFor(t, &testuser1)
	create := func(token, id, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if id != "" {
			req.Header.Set("Idempotency-Key", id)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	labels := func(title string) int64 {
		s := db.NewSession()
		defer s.Close()
		n, err := s.Table("labels").Where("title = ?", title).Count()
		require.NoError(t, err)
		return n
	}

	t.Run("create and attach in one transaction", func(t *testing.T) {
		for _, tc := range []struct{ path, table, join, column string }{
			{"/api/v2/labels?attach_to=", "labels", "label_tasks", "label_id"},
			{"/api/v2/projects/1/tasks?relation=related&attach_to=", "tasks", "task_relations", "other_task_id"},
		} {
			body := `{"title":"atomic attachment"}`
			for _, target := range []string{"9999999", "15", "1", "1"} {
				rec := create(token, "linked", tc.path+target, body)
				if target == "1" {
					require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
				} else {
					require.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code)
				}
			}
			s := db.NewSession()
			defer s.Close()
			n, err := s.Table(tc.table).Where("title = ?", "atomic attachment").Count()
			require.NoError(t, err)
			assert.Equal(t, int64(1), n)
			n, err = s.Table(tc.join).Where("task_id = ? AND "+tc.column+" IN (SELECT id FROM "+tc.table+" WHERE title = ?)", 1, "atomic attachment").Count()
			require.NoError(t, err)
			assert.Equal(t, int64(1), n)
		}
	})
	t.Run("the same create sent again gets the first answer", func(t *testing.T) {
		first := create(token, "a", "/api/v2/labels", `{"title":"sent again"}`)
		again := create(token, "a", "/api/v2/labels", `{"title":"sent again"}`)
		require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
		assert.Equal(t, http.StatusCreated, again.Code)
		assert.JSONEq(t, first.Body.String(), again.Body.String())
		assert.Equal(t, first.Header().Get("Content-Type"), again.Header().Get("Content-Type"))
		assert.Equal(t, int64(1), labels("sent again"))
	})
	t.Run("sent again while the first still runs", func(t *testing.T) {
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				assert.Equal(t, http.StatusCreated, create(token, "b", "/api/v2/labels", `{"title":"at once"}`).Code)
			})
		}
		wg.Wait()
		assert.Equal(t, int64(1), labels("at once"))
	})
	t.Run("many tasks in one create, sent again and at once", func(t *testing.T) {
		tasks := func(title string) int64 {
			s := db.NewSession()
			defer s.Close()
			n, err := s.Table("tasks").Where("title = ?", title).Count()
			require.NoError(t, err)
			return n
		}
		bulk := func(title string) string {
			return `{"tasks":[` + strings.TrimSuffix(strings.Repeat(`{"title":"`+title+`"},`, 100), ",") + `]}`
		}
		long := strings.Repeat("long ", 40) + "title"
		first := create(token, "g", "/api/v2/projects/1/tasks/bulk", bulk(long))
		again := create(token, "g", "/api/v2/projects/1/tasks/bulk", bulk(long))
		require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
		assert.Equal(t, http.StatusCreated, again.Code)
		assert.JSONEq(t, first.Body.String(), again.Body.String())
		assert.Equal(t, int64(100), tasks(long))

		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				assert.Equal(t, http.StatusCreated, create(token, "h", "/api/v2/projects/1/tasks/bulk", bulk("bulk at once")).Code)
			})
		}
		wg.Wait()
		assert.Equal(t, int64(100), tasks("bulk at once"))
	})
	t.Run("nothing is shared without the id, with another id, body or person", func(t *testing.T) {
		other := humaTokenFor(t, &testuser2)
		for _, r := range [][3]string{{token, "", "x"}, {token, "", "x"}, {token, "c", "x"}, {token, "d", "x"}, {other, "c", "x"}, {token, "c", "y"}} {
			rec := create(r[0], r[1], "/api/v2/labels", `{"title":"apart","description":"`+r[2]+`"}`)
			require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		}
		assert.Equal(t, int64(6), labels("apart"))
	})
	t.Run("a new token is never kept, so asking again makes another", func(t *testing.T) {
		body := `{"title":"kept nowhere","permissions":{"tasks":["read_all"]},"expires_at":"2099-01-01T00:00:00Z"}`
		first, again := create(token, "f", "/api/v2/tokens", body), create(token, "f", "/api/v2/tokens", body)
		require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
		require.Equal(t, http.StatusCreated, again.Code, again.Body.String())
		assert.NotEqual(t, first.Body.String(), again.Body.String())
	})
	t.Run("a refused create is tried anew", func(t *testing.T) {
		for range 2 {
			assert.Equal(t, http.StatusNotFound, create(token, "e", "/api/v2/projects/99999/tasks", `{"title":"nowhere"}`).Code)
		}
	})
}
