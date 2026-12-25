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
	"net/http"
	"net/http/httptest"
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
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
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
