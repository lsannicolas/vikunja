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
	"time"

	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
)

// Fork: agent leases (lsannicolas/vikunja). The structs mirror pkg/models/leases.go.

type leases20261212120000 struct {
	ID        int64      `xorm:"bigint autoincr not null unique pk"`
	OwnerID   int64      `xorm:"bigint not null index"`
	Holder    string     `xorm:"varchar(250) not null"`
	Title     string     `xorm:"text not null"`
	Repos     []string   `xorm:"json not null"`
	Sweep     string     `xorm:"varchar(100) not null default ''"`
	ThreadURL string     `xorm:"text null 'thread_url'"`
	State     string     `xorm:"varchar(20) not null index"`
	ExpiresAt time.Time  `xorm:"datetime not null index"`
	EndedAt   *time.Time `xorm:"datetime null"`
	PrsDone   int64      `xorm:"bigint not null default 0"`
	PrsTotal  int64      `xorm:"bigint not null default 0"`
	Note      string     `xorm:"text null"`
	TaskID    int64      `xorm:"bigint not null default 0"`
	CreatedAt time.Time  `xorm:"created not null"`
	UpdatedAt time.Time  `xorm:"updated not null"`
}

func (leases20261212120000) TableName() string { return "leases" }

type leaseRepos20261212120000 struct {
	ID      int64  `xorm:"bigint autoincr not null unique pk"`
	Repo    string `xorm:"varchar(250) not null unique"`
	LeaseID int64  `xorm:"bigint not null index"`
}

func (leaseRepos20261212120000) TableName() string { return "lease_repos" }

type leaseEvents20261212120000 struct {
	ID       int64     `xorm:"bigint autoincr not null unique pk"`
	LeaseID  int64     `xorm:"bigint not null index"`
	Kind     string    `xorm:"varchar(20) not null"`
	Note     string    `xorm:"text null"`
	PrsDone  int64     `xorm:"bigint not null default 0"`
	PrsTotal int64     `xorm:"bigint not null default 0"`
	Created  time.Time `xorm:"created not null"`
}

func (leaseEvents20261212120000) TableName() string { return "lease_events" }

type leaseWaiters20261212120000 struct {
	ID        int64     `xorm:"bigint autoincr not null unique pk"`
	OwnerID   int64     `xorm:"bigint not null index"`
	Holder    string    `xorm:"varchar(250) not null"`
	Title     string    `xorm:"text not null"`
	Repos     []string  `xorm:"json not null"`
	ThreadURL string    `xorm:"text null 'thread_url'"`
	TaskID    int64     `xorm:"bigint not null default 0"`
	CreatedAt time.Time `xorm:"created not null"`
}

func (leaseWaiters20261212120000) TableName() string { return "lease_waiters" }

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261212120000",
		Description: "Add agent lease tables",
		Migrate: func(tx *xorm.Engine) error {
			// New tables only, so plain Sync is safe here. lease_repos holds a row only
			// while its repo is held, so its plain unique index is the "one holder" invariant.
			return tx.Sync( //nolint:forbidigo // brand-new tables
				leases20261212120000{},
				leaseRepos20261212120000{},
				leaseEvents20261212120000{},
				leaseWaiters20261212120000{},
			)
		},
		Rollback: func(tx *xorm.Engine) error {
			return tx.DropTables(
				leases20261212120000{},
				leaseRepos20261212120000{},
				leaseEvents20261212120000{},
				leaseWaiters20261212120000{},
			)
		},
	})
}
