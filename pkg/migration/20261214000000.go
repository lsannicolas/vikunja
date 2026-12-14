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

// Fork: path-scoped agent sessions and positive task-bound handoffs (lsannicolas/vikunja).
// The structs mirror pkg/models/agent_sessions.go.

type agentSessions20261214000000 struct {
	ID              int64      `xorm:"bigint autoincr not null unique pk"`
	OwnerID         int64      `xorm:"bigint not null index"`
	Holder          string     `xorm:"varchar(250) not null"`
	Title           string     `xorm:"text not null"`
	Repo            string     `xorm:"varchar(250) not null index"`
	Branch          string     `xorm:"varchar(250) not null default ''"`
	Paths           []string   `xorm:"json not null"`
	ThreadID        string     `xorm:"varchar(250) not null default '' 'thread_id'"`
	ThreadURL       string     `xorm:"text null 'thread_url'"`
	State           string     `xorm:"varchar(20) not null index"`
	LastHeartbeatAt time.Time  `xorm:"datetime not null 'last_heartbeat_at'"`
	ExpiresAt       time.Time  `xorm:"datetime not null index"`
	EndedAt         *time.Time `xorm:"datetime null"`
	CreatedAt       time.Time  `xorm:"created not null"`
	UpdatedAt       time.Time  `xorm:"updated not null"`
}

func (agentSessions20261214000000) TableName() string { return "agent_sessions" }

type sessionHandoffs20261214000000 struct {
	ID             int64      `xorm:"bigint autoincr not null unique pk"`
	SessionID      int64      `xorm:"bigint not null index"`
	FromHolder     string     `xorm:"varchar(250) not null 'from_holder'"`
	Title          string     `xorm:"text not null"`
	Ask            string     `xorm:"text not null"`
	Paths          []string   `xorm:"json not null"`
	SourceRef      string     `xorm:"varchar(250) not null default '' 'source_ref'"`
	HopCount       int        `xorm:"int not null default 1 'hop_count'"`
	Status         string     `xorm:"varchar(20) not null index"`
	ResolutionNote string     `xorm:"text null 'resolution_note'"`
	CreatedAt      time.Time  `xorm:"created not null"`
	UpdatedAt      time.Time  `xorm:"updated not null"`
	ResolvedAt     *time.Time `xorm:"datetime null 'resolved_at'"`
}

func (sessionHandoffs20261214000000) TableName() string { return "session_handoffs" }

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261214000000",
		Description: "Add agent session and task-bound handoff tables",
		Migrate: func(tx *xorm.Engine) error {
			return tx.Sync( //nolint:forbidigo // brand-new tables
				agentSessions20261214000000{},
				sessionHandoffs20261214000000{},
			)
		},
		Rollback: func(tx *xorm.Engine) error {
			return tx.DropTables(
				sessionHandoffs20261214000000{},
				agentSessions20261214000000{},
			)
		},
	})
}
