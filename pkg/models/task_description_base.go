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

package models

import (
	"fmt"
	"net/http"

	"code.vikunja.io/api/pkg/web"

	"xorm.io/xorm"
)

// TaskUpdateFromDescription is a task update that only goes ahead while the task still holds the description the
// caller's edit started from. The lock is taken before the comparison and kept until the update is stored, so of two
// saves that started from the same text only one gets through.
type TaskUpdateFromDescription struct {
	TaskID int64
	// ProjectID is where the update moves the task to, or 0. The views are locked in the order the update itself uses.
	ProjectID int64
	// Matches tells whether the update may replace the stored description.
	Matches func(stored string) bool

	// The update itself.
	web.CRUDable
	web.Permissions
}

// Update refuses with ErrTaskDescriptionChanged when the description is another one by now.
func (u *TaskUpdateFromDescription) Update(s *xorm.Session, a web.Auth) error {
	tasks, _, err := lockViewsAndTasksForWrite(s, a, []int64{u.TaskID}, u.ProjectID)
	if err != nil {
		return err
	}
	if stored := tasks[u.TaskID].Description; !u.Matches(stored) {
		return ErrTaskDescriptionChanged{
			ID:          u.TaskID,
			Description: stored,
		}
	}
	return u.CRUDable.Update(s, a)
}

// ErrTaskDescriptionChanged represents an error where the description was changed since the caller's edit started.
type ErrTaskDescriptionChanged struct {
	ID          int64  `json:"id"`
	Description string `json:"description"`
}

func (err ErrTaskDescriptionChanged) Error() string {
	return fmt.Sprintf("The task description was changed since the edit started. [ID: %d]", err.ID)
}

// ErrCodeTaskDescriptionChanged holds the unique world-error code of this error
const ErrCodeTaskDescriptionChanged = 4043

// HTTPError holds the http error description. Its details carry the stored description.
func (err ErrTaskDescriptionChanged) HTTPError() web.HTTPError {
	return web.HTTPError{
		HTTPCode: http.StatusConflict,
		Code:     ErrCodeTaskDescriptionChanged,
		Message:  "The description of this task was changed since you started to edit it. Nothing was saved.",
		Details:  err,
	}
}
