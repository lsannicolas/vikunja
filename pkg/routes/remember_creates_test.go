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

package routes

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRememberCreatesForgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		made := 0
		create := rememberCreates()(func(c *echo.Context) error {
			made++
			return c.String(http.StatusCreated, "made")
		})
		for _, sent := range []struct {
			after time.Duration
			made  int
		}{{0, 1}, {14 * time.Minute, 1}, {2 * time.Minute, 2}} {
			time.Sleep(sent.after)
			req := httptest.NewRequest(http.MethodPost, "/api/v2/labels", strings.NewReader("{}"))
			req.Header.Set(createIDHeader, "a")
			rec := httptest.NewRecorder()
			c := echo.New().NewContext(req, rec)
			c.Set("api_token", &models.APIToken{})
			c.Set("api_user", &user.User{ID: 1})

			require.NoError(t, create(c))
			assert.Equal(t, "made", rec.Body.String())
			assert.Equal(t, sent.made, made)
		}
	})
}

func TestRememberCreatesKeepsNoSecretAndNothingLarge(t *testing.T) {
	small, large := "{}", strings.Repeat("a", createBytesKept+1)
	for _, sent := range []struct {
		path, body, answer string
		made               int
	}{
		{"/api/v2/projects/1/tasks", small, "made", 1},
		{"/api/v2/projects/1/tasks/bulk", small, "made", 1},
		{"/api/v2/projects/1/views/2/buckets", small, "made", 1},
		{"/api/v2/tasks/1/comments", small, large, 2},
		{"/api/v2/tasks/1/comments", large, "made", 2},
		{"/api/v2/tokens", small, "secret", 2},
		{"/api/v2/admin/invite-links", small, "secret", 2},
		{"/api/v2/projects/1/shares", small, "secret", 2},
		{"/api/v2/user/settings/token/caldav", small, "secret", 2},
	} {
		made := 0
		create := rememberCreates()(func(c *echo.Context) error {
			made++
			body, err := io.ReadAll(c.Request().Body)
			require.NoError(t, err)
			assert.Len(t, body, len(sent.body))
			return c.String(http.StatusCreated, sent.answer)
		})
		for _, length := range []int64{int64(len(sent.body)), -1} {
			req := httptest.NewRequest(http.MethodPost, sent.path, strings.NewReader(sent.body))
			req.ContentLength = length
			req.Header.Set(createIDHeader, "a")
			rec := httptest.NewRecorder()
			c := echo.New().NewContext(req, rec)
			c.Set("api_token", &models.APIToken{})
			c.Set("api_user", &user.User{ID: 1})

			require.NoError(t, create(c))
			assert.Equal(t, sent.answer, rec.Body.String())
		}
		assert.Equal(t, sent.made, made, sent.path)
	}
}

func TestRememberCreatesKeepsLimitedBytes(t *testing.T) {
	answer := strings.Repeat("a", createBytesKept)
	made := 0
	create := rememberCreates()(func(c *echo.Context) error {
		made++
		return c.String(http.StatusCreated, answer)
	})
	fits := createBytesMost / createBytesKept
	send := func(id int) {
		req := httptest.NewRequest(http.MethodPost, "/api/v2/labels", strings.NewReader("{}"))
		req.Header.Set(createIDHeader, strconv.Itoa(id))
		c := echo.New().NewContext(req, httptest.NewRecorder())
		c.Set("api_token", &models.APIToken{})
		c.Set("api_user", &user.User{ID: 1})
		require.NoError(t, create(c))
	}
	for id := range fits + 1 {
		send(id)
	}
	send(0)
	assert.Equal(t, fits+1, made, "the first one is remembered")
	send(fits)
	assert.Equal(t, fits+2, made, "the one past the limit is not")
}
