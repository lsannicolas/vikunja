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

package v1

// Fork (lsannicolas/vikunja): path-scoped agent sessions and positive task-bound handoffs.
// Contract lives in docs/sessions.md; authorized under the existing "leases" token permission group.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
)

func sessionFail(c *echo.Context, err error) error {
	var openHandoffs *models.ErrSessionOpenHandoffs
	switch {
	case errors.As(err, &openHandoffs):
		return c.JSON(http.StatusConflict, openHandoffs)
	case errors.Is(err, models.ErrAgentSessionNotFound), errors.Is(err, models.ErrHandoffNotFound):
		return c.JSON(http.StatusNotFound, leaseError{err.Error()})
	case errors.Is(err, models.ErrSessionGone):
		return c.JSON(http.StatusGone, leaseError{err.Error()})
	}
	return leaseFail(c, err)
}

func paramID(c *echo.Context, name string, notFound error) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id < 1 {
		return 0, notFound
	}
	return id, nil
}

// StartSession registers a path-scoped session and returns any active overlapping sessions or leases.
func StartSession(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	r := &models.AgentSessionRequest{}
	if err := readLeaseBody(c, r); err != nil {
		return sessionFail(c, err)
	}
	sess, err := models.StartAgentSession(c.Request().Context(), u, r)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusCreated, sess)
}

// ListSessions lists active or completed sessions, optionally filtered by repo and overlapping paths.
func ListSessions(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	var rawPaths []string
	if q := strings.TrimSpace(c.QueryParam("paths")); q != "" {
		for _, p := range strings.Split(q, ",") {
			if p = strings.TrimSpace(p); p != "" {
				rawPaths = append(rawPaths, p)
			}
		}
	}
	list, err := models.ListAgentSessions(c.Request().Context(), u, c.QueryParam("state"), c.QueryParam("repo"), rawPaths)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusOK, list)
}

// GetSession returns one session with its attached handoff deliverables.
func GetSession(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	sess, err := models.GetAgentSession(c.Request().Context(), u, id)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusOK, sess)
}

// UpdateSession renews heartbeat/TTL and optionally updates branch, title, paths, or thread metadata.
func UpdateSession(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	body := &models.AgentSessionUpdate{}
	if err := readLeaseBody(c, body); err != nil {
		return sessionFail(c, err)
	}
	sess, err := models.UpdateAgentSession(c.Request().Context(), u, id, body)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusOK, sess)
}

// EndSession ends an active session (409 if open handoffs remain unless ?force=true).
func EndSession(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	force := strings.EqualFold(c.QueryParam("force"), "true") || c.QueryParam("force") == "1"
	opts := &models.SessionEndOptions{}
	if err := readLeaseBody(c, opts); err != nil {
		return sessionFail(c, err)
	}
	if err := models.EndAgentSessionWithOptions(c.Request().Context(), u, id, force, opts); err != nil {
		return sessionFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// CreateSessionHandoff attaches a persisted deliverable to an active session (max 1 hop).
func CreateSessionHandoff(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	req := &models.SessionHandoffRequest{}
	if err := readLeaseBody(c, req); err != nil {
		return sessionFail(c, err)
	}
	h, err := models.CreateSessionHandoff(c.Request().Context(), u, id, req)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusCreated, h)
}

// ListSessionHandoffs lists handoff deliverables attached to a session.
func ListSessionHandoffs(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	list, err := models.ListSessionHandoffs(c.Request().Context(), u, id, c.QueryParam("status"))
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusOK, list)
}

// ResolveSessionHandoff marks a handoff deliverable done or released.
func ResolveSessionHandoff(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := paramID(c, "id", models.ErrAgentSessionNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	hid, err := paramID(c, "handoffId", models.ErrHandoffNotFound)
	if err != nil {
		return sessionFail(c, err)
	}
	body := &models.SessionHandoffResolve{}
	if err := readLeaseBody(c, body); err != nil {
		return sessionFail(c, err)
	}
	h, err := models.ResolveSessionHandoff(c.Request().Context(), u, id, hid, body)
	if err != nil {
		return sessionFail(c, err)
	}
	return c.JSON(http.StatusOK, h)
}
