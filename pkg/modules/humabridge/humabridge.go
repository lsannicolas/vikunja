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

// Package humabridge mounts Huma's echo/v5 adapter (upstream humaecho) onto
// an Echo group and adds the Vikunja-specific glue upstream doesn't provide:
//
//   - every request through the group stashes its *echo.Context on the
//     request context under EchoContextKey, so handlers can reach the echo
//     context via auth.GetAuthFromContext without per-handler wiring, and
//   - internal Huma dispatches (autopatch's GET+PUT round trip) resolve
//     paths relative to the group, so the returned API's Adapter() rewrites
//     them onto absolute URLs before re-entering the root router.
package humabridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
)

type echoContextKey struct{}

// EchoContextKey retrieves the underlying *echo.Context from a Huma
// handler's context.Context.
var EchoContextKey = echoContextKey{}

// EchoContextFrom returns nil when ctx did not come through the humabridge group middleware.
func EchoContextFrom(ctx context.Context) *echo.Context {
	ec, _ := ctx.Value(EchoContextKey).(*echo.Context)
	return ec
}

type internalDispatchKey struct{}

// InternalDispatchRoute returns the echo route template of the client request
// Huma re-dispatched this one from. Unset for client requests, and unforgeable
// because the key type is unexported.
func InternalDispatchRoute(ctx context.Context) (route string, ok bool) {
	route, ok = ctx.Value(internalDispatchKey{}).(string)
	return route, ok
}

// patchReadKey holds what a PATCH read before it applied the patch; patchedFieldsKey what the patch changed in it.
type (
	patchReadKey     struct{}
	patchedFieldsKey struct{}
)

// PatchedFields returns the top-level fields a client's PATCH changed. ok is false outside the PUT of a PATCH.
// That PUT carries the whole resource as it was read a moment ago, so a handler that stores all of it puts back
// whatever another request changed in between.
func PatchedFields(ctx context.Context) (fields []string, ok bool) {
	fields, ok = ctx.Value(patchedFieldsKey{}).([]string)
	return fields, ok
}

func decodeObject(body []byte) (object map[string]any, err error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	err = decoder.Decode(&object)
	return object, err
}

func changedFields(before, after []byte) ([]string, bool) {
	was, err := decodeObject(before)
	if err != nil {
		return nil, false
	}
	is, err := decodeObject(after)
	if err != nil {
		return nil, false
	}
	fields := []string{}
	for field, value := range is {
		if old, had := was[field]; !had || !reflect.DeepEqual(old, value) {
			fields = append(fields, field)
		}
	}
	for field := range was {
		if _, kept := is[field]; !kept {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)
	return fields, true
}

func stashEchoContext(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		req := c.Request()
		c.SetRequest(req.WithContext(context.WithValue(req.Context(), EchoContextKey, c)))
		return next(c)
	}
}

// groupPrefixAdapter prepends groupPrefix to internal Huma dispatches whose
// path doesn't already start with it, and marks them with the route the client
// request they descend from was matched against. External requests never pass
// through here — they hit the echo router directly.
type groupPrefixAdapter struct {
	huma.Adapter
	groupPrefix string
}

func (a *groupPrefixAdapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	if op.Method == http.MethodPatch {
		patch := handler
		handler = func(ctx huma.Context) { patch(huma.WithValue(ctx, patchReadKey{}, &bytes.Buffer{})) }
	}
	a.Adapter.Handle(op, handler)
}

func (a *groupPrefixAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	route := ""
	if c := EchoContextFrom(ctx); c != nil {
		route = c.Path()
	}
	// Always write the key: an inherited marker from an outer dispatch would
	// otherwise describe a route this one isn't on.
	ctx = context.WithValue(ctx, internalDispatchKey{}, route)
	patchRead, isPatch := ctx.Value(patchReadKey{}).(*bytes.Buffer)
	if isPatch && r.Method == http.MethodPut {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if fields, ok := changedFields(patchRead.Bytes(), body); ok {
			ctx = context.WithValue(ctx, patchedFieldsKey{}, fields)
		}
	}
	r = r.Clone(ctx)
	if a.groupPrefix != "" && !strings.HasPrefix(r.URL.Path, a.groupPrefix) {
		r.URL.Path = a.groupPrefix + r.URL.Path
		if r.URL.RawPath != "" {
			r.URL.RawPath = a.groupPrefix + r.URL.RawPath
		}
	}
	a.Adapter.ServeHTTP(w, r)
	if read, ok := w.(*httptest.ResponseRecorder); ok && isPatch && r.Method == http.MethodGet {
		patchRead.Write(read.Body.Bytes())
	}
}

type groupPrefixAPI struct {
	huma.API
	adapter huma.Adapter
}

// Adapter overrides the embedded API's adapter so everything huma resolves
// through api.Adapter() — operation registration and autopatch's internal
// ServeHTTP round trips — goes through the prefix rewrite.
func (a *groupPrefixAPI) Adapter() huma.Adapter { return a.adapter }

// NewWithGroup mounts a Huma API on a group so handlers inherit its
// middleware. groupPrefix must equal the prefix g was constructed with.
func NewWithGroup(e *echo.Echo, g *echo.Group, groupPrefix string, config huma.Config) huma.API {
	// Must run before humaecho registers any route: echo snapshots a group's
	// middleware chain at route-registration time.
	g.Use(stashEchoContext)
	api := humaecho.NewWithGroup(e, g, config)
	return &groupPrefixAPI{
		API:     api,
		adapter: &groupPrefixAdapter{Adapter: api.Adapter(), groupPrefix: groupPrefix},
	}
}
