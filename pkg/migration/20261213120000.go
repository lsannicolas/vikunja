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

package migration

import (
	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
)

// Fork: Slate work items (lsannicolas/vikunja, docs/work.md). A claim is a lease whose work_item is the task.

type leases20261213120000 struct {
	WorkItem int64 `xorm:"bigint not null default 0 index"`
}

func (leases20261213120000) TableName() string { return "leases" }

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261213120000",
		Description: "Add work_item to leases",
		Migrate: func(tx *xorm.Engine) error {
			return partialSync(tx, leases20261213120000{})
		},
		Rollback: func(tx *xorm.Engine) error {
			return nil
		},
	})
}
