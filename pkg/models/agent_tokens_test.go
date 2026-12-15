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
	"testing"
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentTokenPermissions(t *testing.T) {
	base := AgentTokenPermissions(false, false, false)
	assert.Contains(t, base["leases"], "read_all")
	assert.Contains(t, base["leases"], "waiters_delete")
	assert.Contains(t, base["work"], "claim")
	assert.NotContains(t, base["work"], WorkCreateReadyPermission)
	assert.NotContains(t, base["work"], "promote")
	assert.NotContains(t, base["work"], "clear_lapse")

	full := AgentTokenPermissions(true, true, false)
	assert.Contains(t, full["work"], WorkCreateReadyPermission)
	assert.Contains(t, full["work"], "promote")
	assert.NotContains(t, full["work"], "clear_lapse")
}

func TestSyncAgentAPIToken(t *testing.T) {
	db.LoadAndAssertFixtures(t)
	s := db.NewSession()
	defer s.Close()

	owner, err := user.GetUserByID(s, 1)
	require.NoError(t, err)

	now := time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)

	// Missing token fails closed without CreateIfMissing.
	_, err = SyncAgentAPIToken(s, owner, AgentTokenSyncOptions{
		Title: "T3 agents",
		Now:   now,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--create")

	// Create issues a new token with canonical base agent permissions.
	created, err := SyncAgentAPIToken(s, owner, AgentTokenSyncOptions{
		Title:           "T3 agents",
		CreateIfMissing: true,
		TTLDays:         90,
		Now:             now,
	})
	require.NoError(t, err)
	require.True(t, created.Created)
	require.False(t, created.Updated)
	assert.NotEmpty(t, created.Token.Token)
	origHash := created.Token.TokenSha256
	assert.NotContains(t, created.Token.APIPermissions["work"], "promote")
	assert.NotContains(t, created.Token.APIPermissions["work"], WorkCreateReadyPermission)

	// Idempotent re-sync changes nothing and returns no cleartext secret.
	same, err := SyncAgentAPIToken(s, owner, AgentTokenSyncOptions{
		Title: "T3 agents",
		Now:   now,
	})
	require.NoError(t, err)
	assert.False(t, same.Created)
	assert.False(t, same.Updated)
	assert.Empty(t, same.Token.Token)
	assert.Equal(t, origHash, same.Token.TokenSha256)

	// Upgrading permissions updates in place without rotating TokenSha256, and extends expiry when requested.
	upgraded, err := SyncAgentAPIToken(s, owner, AgentTokenSyncOptions{
		Title:              "T3 agents",
		IncludeCreateReady: true,
		IncludePromote:     true,
		ExtendDays:         180,
		Now:                now,
	})
	require.NoError(t, err)
	assert.False(t, upgraded.Created)
	assert.True(t, upgraded.Updated)
	assert.Equal(t, origHash, upgraded.Token.TokenSha256)
	assert.Contains(t, upgraded.Token.APIPermissions["work"], WorkCreateReadyPermission)
	assert.Contains(t, upgraded.Token.APIPermissions["work"], "promote")
	assert.True(t, upgraded.Token.ExpiresAt.Equal(now.AddDate(0, 0, 180)))

	// Persisted state matches.
	reloaded, err := GetAPITokenByID(s, created.Token.ID)
	require.NoError(t, err)
	assert.Equal(t, origHash, reloaded.TokenSha256)
	assert.Contains(t, reloaded.APIPermissions["work"], "promote")
	assert.Contains(t, reloaded.APIPermissions["work"], WorkCreateReadyPermission)
}
