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

// Fork: feature-scoped leases/claims, peer thread metadata, and merge-wake waiters (lsannicolas/vikunja).

type leases20261217120000 struct {
	Paths    []string `xorm:"json null"`
	Branch   string   `xorm:"varchar(250) not null default ''"`
	PRURL    string   `xorm:"text null 'pr_url'"`
	ThreadID string   `xorm:"varchar(250) not null default '' 'thread_id'"`
}

func (leases20261217120000) TableName() string { return "leases" }

type agentSessions20261217120000 struct {
	PRURL string `xorm:"text null 'pr_url'"`
}

func (agentSessions20261217120000) TableName() string { return "agent_sessions" }

type leaseWaiters20261217120000 struct {
	Paths              []string   `xorm:"json null"`
	ThreadID           string     `xorm:"varchar(250) not null default '' 'thread_id'"`
	BlockedByLeaseID   int64      `xorm:"bigint not null default 0 'blocked_by_lease_id'"`
	BlockedBySessionID int64      `xorm:"bigint not null default 0 'blocked_by_session_id'"`
	WakeOn             string     `xorm:"varchar(20) not null default 'merge' 'wake_on'"`
	Note               string     `xorm:"text null"`
	State              string     `xorm:"varchar(20) not null default 'waiting' index 'state'"`
	WakeReason         string     `xorm:"varchar(40) not null default '' 'wake_reason'"`
	WakeBranch         string     `xorm:"varchar(250) not null default '' 'wake_branch'"`
	WakePRURL          string     `xorm:"text null 'wake_pr_url'"`
	WakeSHA            string     `xorm:"varchar(64) not null default '' 'wake_sha'"`
	ReadyAt            *time.Time `xorm:"datetime null 'ready_at'"`
	NotifiedAt         *time.Time `xorm:"datetime null 'notified_at'"`
}

func (leaseWaiters20261217120000) TableName() string { return "lease_waiters" }

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261217120000",
		Description: "Add feature paths, thread metadata, and merge-wake state to leases, sessions, and waiters",
		Migrate: func(tx *xorm.Engine) error {
			return partialSync(tx,
				leases20261217120000{},
				agentSessions20261217120000{},
				leaseWaiters20261217120000{},
			)
		},
		Rollback: func(tx *xorm.Engine) error {
			return nil
		},
	})
}
