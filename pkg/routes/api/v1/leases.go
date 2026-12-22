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

// Fork (lsannicolas/vikunja): the agent lease API. The contract lives in the fork's
// docs/leases.md; tokens are limited to it with the "leases" permission group.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/user"

	"github.com/labstack/echo/v5"
)

type leaseError struct {
	Message string `json:"message"`
}

// leaseFail answers the lease and work APIs' own errors; anything else goes to the default handler.
func leaseFail(c *echo.Context, err error) error {
	var conflict *models.ErrLeaseConflict
	var refused *models.ErrWorkConflict
	var bad *models.ErrLeaseInvalid
	switch {
	case errors.As(err, &conflict):
		return c.JSON(http.StatusConflict, conflict)
	case errors.As(err, &refused):
		return c.JSON(http.StatusConflict, refused)
	case errors.As(err, &bad):
		return c.JSON(http.StatusBadRequest, leaseError{bad.Message})
	case errors.Is(err, models.ErrLeaseNotFound), errors.Is(err, models.ErrWorkItemNotFound):
		return c.JSON(http.StatusNotFound, leaseError{err.Error()})
	case errors.Is(err, models.ErrLeaseGone):
		return c.JSON(http.StatusGone, leaseError{err.Error()})
	}
	return err
}

// readLeaseBody decodes an optional JSON body; an empty body leaves v unchanged.
func readLeaseBody(c *echo.Context, v any) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, 1<<20))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return &models.ErrLeaseInvalid{Message: "body is not valid JSON: " + err.Error()}
	}
	return nil
}

func leaseID(c *echo.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, models.ErrLeaseNotFound
	}
	return id, nil
}

// AcquireLease takes every requested repo or none.
// @Summary Acquire a lease on repositories
// @tags leases
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param lease body models.LeaseRequest true "holder, title, repos, sweep, ttl_minutes (default 240, at most 480), thread_url"
// @Success 201 {object} models.Lease
// @Failure 400 {object} models.Message "Bad input"
// @Failure 409 {object} models.ErrLeaseConflict "A requested repo is held; nothing was taken"
// @Router /leases [post]
func AcquireLease(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	r := &models.LeaseRequest{}
	if err := readLeaseBody(c, r); err != nil {
		return leaseFail(c, err)
	}
	l, err := models.AcquireLease(c.Request().Context(), u, r)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusCreated, l)
}

// RenewLease extends a held lease.
// @Summary Renew a lease
// @tags leases
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param id path int true "Lease ID"
// @Success 200 {object} models.Lease
// @Failure 404 {object} models.Message "Unknown lease"
// @Failure 410 {object} models.Message "Already released or lapsed"
// @Router /leases/{id}/renew [post]
func RenewLease(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	body := struct {
		TTLMinutes int `json:"ttl_minutes"`
	}{}
	if err := readLeaseBody(c, &body); err != nil {
		return leaseFail(c, err)
	}
	l, err := models.RenewLease(c.Request().Context(), u, id, body.TTLMinutes)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, l)
}

// UpdateLease narrows/updates a held lease's paths, branch, PR URL, thread metadata, or title.
// @Summary Update a held lease's scope or metadata
// @tags leases
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param id path int true "Lease ID"
// @Success 200 {object} models.Lease
// @Failure 400 {object} models.Message "Bad input"
// @Failure 404 {object} models.Message "Unknown lease"
// @Failure 409 {object} models.ErrLeaseConflict "Widened scope conflicts with another lease"
// @Failure 410 {object} models.Message "Already released or lapsed"
// @Router /leases/{id} [patch]
func UpdateLease(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	body := &models.LeaseUpdate{}
	if err := readLeaseBody(c, body); err != nil {
		return leaseFail(c, err)
	}
	l, err := models.UpdateLease(c.Request().Context(), u, id, body)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, l)
}

// LeaseProgress appends a note to a lease's timeline.
// @Summary Report progress on a lease
// @tags leases
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Param id path int true "Lease ID"
// @Param progress body models.LeaseProgress true "note, prs_done, prs_total"
// @Success 200 {object} models.Lease
// @Router /leases/{id}/progress [post]
func LeaseProgress(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	p := &models.LeaseProgress{}
	if err := readLeaseBody(c, p); err != nil {
		return leaseFail(c, err)
	}
	l, err := models.ReportLeaseProgress(c.Request().Context(), u, id, p)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, l)
}

// ReleaseLease ends a lease, or parks it in Review with {"state":"review"}.
// @Summary Release a lease
// @tags leases
// @Accept json
// @Security JWTKeyAuth
// @Param id path int true "Lease ID"
// @Success 204
// @Router /leases/{id} [delete]
func ReleaseLease(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	opts := &models.LeaseReleaseOptions{State: c.QueryParam("state")}
	if err := readLeaseBody(c, opts); err != nil {
		return leaseFail(c, err)
	}
	if err := models.ReleaseLeaseWithOptions(c.Request().Context(), u, id, opts); err != nil {
		return leaseFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// ListLeases lists held (active), waiting or ended (done) leases.
// @Summary List leases
// @tags leases
// @Produce json
// @Security JWTKeyAuth
// @Param state query string false "active (default), waiting or done"
// @Success 200 {array} models.Lease
// @Router /leases [get]
func ListLeases(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	state := c.QueryParam("state")
	list, err := models.ListLeases(c.Request().Context(), u, state)
	if err != nil {
		return leaseFail(c, err)
	}
	if state == models.LeaseStateWaiting {
		return c.JSON(http.StatusOK, list.Waiters)
	}
	return c.JSON(http.StatusOK, list.Leases)
}

// ListLeaseWaiters lists parked, ready_to_wake, notified, open, or all waiters.
// @Summary List lease waiters
// @tags leases
// @Produce json
// @Security JWTKeyAuth
// @Param state query string false "waiting (default), ready_to_wake, notified, open (waiting and ready_to_wake) or all"
// @Param repo query string false "filter by repository"
// @Param thread_id query string false "filter by thread_id"
// @Success 200 {array} models.LeaseWaiter
// @Router /leases/waiters [get]
func ListLeaseWaiters(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	list, err := models.ListLeaseWaiters(c.Request().Context(), u, c.QueryParam("state"), c.QueryParam("repo"), c.QueryParam("thread_id"))
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, list)
}

// MarkWaiterNotified idempotently marks a waiter notified and clears its Waiting card.
// @Summary Mark a lease waiter notified
// @tags leases
// @Produce json
// @Security JWTKeyAuth
// @Param id path int true "Waiter ID"
// @Success 200 {object} models.LeaseWaiter
// @Failure 404 {object} models.Message "Unknown waiter"
// @Router /leases/waiters/{id}/notified [post]
func MarkWaiterNotified(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	w, err := models.MarkWaiterNotified(c.Request().Context(), u, id)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusOK, w)
}

// AddLeaseWaiter parks a request for held repos.
// @Summary Park a lease request
// @tags leases
// @Accept json
// @Produce json
// @Security JWTKeyAuth
// @Success 201 {object} models.LeaseWaiter
// @Router /leases/waiters [post]
func AddLeaseWaiter(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	r := &models.LeaseRequest{}
	if err := readLeaseBody(c, r); err != nil {
		return leaseFail(c, err)
	}
	w, err := models.AddLeaseWaiter(c.Request().Context(), u, r)
	if err != nil {
		return leaseFail(c, err)
	}
	return c.JSON(http.StatusCreated, w)
}

// RemoveLeaseWaiter drops a parked request.
// @Summary Remove a parked lease request
// @tags leases
// @Security JWTKeyAuth
// @Param id path int true "Waiter ID"
// @Success 204
// @Router /leases/waiters/{id} [delete]
func RemoveLeaseWaiter(c *echo.Context) error {
	u, err := user.GetCurrentUser(c)
	if err != nil {
		return err
	}
	id, err := leaseID(c)
	if err != nil {
		return leaseFail(c, err)
	}
	if err := models.RemoveLeaseWaiter(c.Request().Context(), u, id); err != nil {
		return leaseFail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
