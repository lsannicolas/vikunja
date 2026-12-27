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

package apiv2

import (
	"context"

	"code.vikunja.io/api/pkg/modules/humabridge"
	"code.vikunja.io/api/pkg/web"
	"code.vikunja.io/api/pkg/web/handler"
	"xorm.io/xorm"
)

// A task's picker must not rely on the page staying open for a second
// request. Both creates use DoCreate's transaction and permission checks.
type attachedCreate struct {
	handler.CObject
	link func() handler.CObject
}

func (c attachedCreate) Create(s *xorm.Session, a web.Auth) error {
	if err := c.CObject.Create(s, a); err != nil {
		return err
	}
	link := c.link()
	ok, err := link.CanCreate(s, a)
	if err != nil {
		return err
	}
	if !ok {
		return handler.ErrGenericForbidden{}
	}
	return link.Create(s, a)
}

func createWithLink(ctx context.Context, obj handler.CObject, a web.Auth, taskID int64, link func() handler.CObject) error {
	if taskID == 0 {
		return handler.DoCreate(ctx, obj, a)
	}
	// A scoped token allowed to create may not be allowed to attach.
	ec := humabridge.EchoContextFrom(ctx)
	if ec == nil || (*ec).Get("api_token") != nil {
		return handler.ErrGenericForbidden{}
	}
	return handler.DoCreate(ctx, attachedCreate{obj, link}, a)
}
