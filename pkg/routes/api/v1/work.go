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

// Fork (lsannicolas/vikunja): Slate work items for agents. The contract lives in the
// fork's docs/work.md; tokens are limited to it with the "work" permission group.

import (
	"net/http"
	"slices"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
)

type workNote struct {
	Note string `json:"note"`
}

// ListWork lists the items in one column of the Work board.
// @Summary List work items
// @tags work
// @Produce json
// @Security JWTKeyAuth
// @Param state query string false "inbox, ready (default), doing, review or done"
// @Success 200 {array} models.WorkItem
// @Router /work [get]
func ListWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	items, err := models.ListWorkItems(c.Request().Context(), u, c.QueryParam("state"))
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, items)
}

// GetWork returns one item.
// @Summary Get a work item
// @tags work
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 404 {object} models.Message "No such item in the Work project"
// @Router /work/{ref} [get]
func GetWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	item, err := models.GetWorkItem(c.Request().Context(), u, c.Param("ref"))
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// CreateWork adds an item to Inbox, or to Ready with ready=true and the work.create_ready permission.
// @Summary Create a work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param item body models.WorkNewItem true "title, description (markdown), repos, priority, ready"
// @Success 201 {object} models.WorkItem
// @Failure 400 {object} models.Message "Bad input"
// @Router /work [post]
func CreateWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	r := &models.WorkNewItem{}
	if err := readLeaseBody(c, r); err != nil {
		return leaseFail(c, err)
	}
	// A session (the owner in the web UI) may; a token needs the permission.
	token, isToken := c.Get("api_token").(*models.APIToken)
	mayReady := !isToken || slices.Contains(token.APIPermissions["work"], models.WorkCreateReadyPermission)
	item, err := models.CreateWorkItem(c.Request().Context(), u, r, mayReady)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusCreated, item)
}

// ClaimWork takes a Ready item and the lease on its repos in one transaction.
// @Summary Claim a work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Param claim body models.WorkClaimRequest true "holder, thread_url, ttl_minutes (default 240, at most 480), repos"
// @Success 201 {object} models.WorkClaimed
// @Failure 409 {object} models.ErrWorkConflict "claimed, not_ready, repos_held or doing_full; nothing was taken"
// @Router /work/{ref}/claim [post]
func ClaimWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	r := &models.WorkClaimRequest{}
	if err := readLeaseBody(c, r); err != nil {
		return leaseFail(c, err)
	}
	item, lease, err := models.ClaimWorkItem(c.Request().Context(), u, c.Param("ref"), r)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusCreated, &models.WorkClaimed{Item: item, Lease: lease})
}

// PromoteWork moves an unclaimed Inbox work item to Ready.
// @Summary Promote an Inbox work item to Ready
// @tags work
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "claimed or not_inbox"
// @Router /work/{ref}/promote [post]
func PromoteWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	item, err := models.PromoteWorkItem(c.Request().Context(), u, c.Param("ref"))
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// NoteWork adds a note to a claimed item: a task comment and a line on its lease.
// @Summary Note on a claimed work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "not_claimed"
// @Router /work/{ref}/note [post]
func NoteWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	body := &workNote{}
	if err := readLeaseBody(c, body); err != nil {
		return leaseFail(c, err)
	}
	item, err := models.NoteWorkItem(c.Request().Context(), u, c.Param("ref"), body.Note)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// AddWorkPR records a pull request of a claimed item.
// @Summary Add a pull request to a claimed work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "not_claimed"
// @Router /work/{ref}/pr [post]
func AddWorkPR(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	body := struct {
		URL string `json:"url"`
	}{}
	if err := readLeaseBody(c, &body); err != nil {
		return leaseFail(c, err)
	}
	item, err := models.AddWorkItemPR(c.Request().Context(), u, c.Param("ref"), body.URL)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// FinishWork moves a claimed item to Review (lease kept) or Done (lease released).
// @Summary Finish a claimed work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "not_claimed"
// @Router /work/{ref}/finish [post]
func FinishWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	body := struct {
		State string `json:"state"`
		Note  string `json:"note"`
	}{}
	if err := readLeaseBody(c, &body); err != nil {
		return leaseFail(c, err)
	}
	item, err := models.FinishWorkItem(c.Request().Context(), u, c.Param("ref"), body.State, body.Note)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// UnclaimWork releases a claim and returns the item to Ready.
// @Summary Release a claimed work item
// @tags work
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "not_claimed"
// @Router /work/{ref}/unclaim [post]
func UnclaimWork(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	body := &workNote{}
	if err := readLeaseBody(c, body); err != nil {
		return leaseFail(c, err)
	}
	item, err := models.UnclaimWorkItem(c.Request().Context(), u, c.Param("ref"), body.Note)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

// ClearWorkLapse is the owner's "seen" on a lapsed claim: the item stops showing the lapse.
// @Summary Clear a work item's lapsed claim
// @tags work
// @Produce json
// @Security JWTKeyAuth
// @Param ref path string true "SL-12 (any case) or the task id"
// @Success 200 {object} models.WorkItem
// @Failure 409 {object} models.ErrWorkConflict "not_lapsed: the item's last claim did not lapse, or it was cleared"
// @Router /work/{ref}/clear-lapse [post]
func ClearWorkLapse(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	item, err := models.ClearWorkItemLapse(c.Request().Context(), u, c.Param("ref"))
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, item)
}
