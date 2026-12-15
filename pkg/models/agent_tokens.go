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
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/utils"

	"xorm.io/xorm"
)

// AgentTokenSyncOptions configures SyncAgentAPIToken for local CLI / deploy-hook automation.
type AgentTokenSyncOptions struct {
	Title              string
	IncludeCreateReady bool
	IncludePromote     bool
	IncludeClearLapse  bool
	CreateIfMissing    bool
	ExtendDays         int
	TTLDays            int
	Now                time.Time
}

// AgentTokenSyncResult reports what SyncAgentAPIToken did. Token.Token is only populated when Created is true.
type AgentTokenSyncResult struct {
	Token   *APIToken
	Created bool
	Updated bool
}

// ListUserAPITokens lists a user's API tokens (metadata and permissions only; never secrets).
func ListUserAPITokens(s *xorm.Session, ownerID int64) ([]*APIToken, error) {
	tokens := []*APIToken{}
	if err := s.Where("owner_id = ?", ownerID).OrderBy("id ASC").Find(&tokens); err != nil {
		return nil, err
	}
	return tokens, nil
}

// SyncAgentAPIToken updates an existing agent API token's permissions in place (preserving its secret),
// or issues a new token when CreateIfMissing is set. It fails closed if multiple tokens share the same title.
func SyncAgentAPIToken(s *xorm.Session, owner *user.User, opts AgentTokenSyncOptions) (*AgentTokenSyncResult, error) {
	if owner == nil || owner.ID <= 0 {
		return nil, errors.New("owner user is required")
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		return nil, errors.New("token title is required")
	}
	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	desired := AgentTokenPermissions(opts.IncludeCreateReady, opts.IncludePromote, opts.IncludeClearLapse)

	existing := []*APIToken{}
	if err := s.Where("owner_id = ? AND title = ?", owner.ID, title).OrderBy("id ASC").Find(&existing); err != nil {
		return nil, err
	}
	if len(existing) > 1 {
		return nil, fmt.Errorf("found %d API tokens titled %q for user %q; remove duplicates before syncing", len(existing), title, owner.Username)
	}

	if len(existing) == 1 {
		tok := existing[0]
		changed := false
		if !apiPermissionsEqual(tok.APIPermissions, desired) {
			tok.APIPermissions = desired
			changed = true
		}
		if opts.ExtendDays > 0 {
			minExpiry := now.AddDate(0, 0, opts.ExtendDays)
			if tok.ExpiresAt.Before(minExpiry) {
				tok.ExpiresAt = minExpiry
				changed = true
			}
		}
		if changed {
			if _, err := s.ID(tok.ID).Cols("permissions", "expires_at").Update(tok); err != nil {
				return nil, err
			}
		}
		return &AgentTokenSyncResult{Token: tok, Created: false, Updated: changed}, nil
	}

	if !opts.CreateIfMissing {
		return nil, fmt.Errorf("no API token titled %q for user %q (pass --create to issue one)", title, owner.Username)
	}

	ttlDays := opts.TTLDays
	if ttlDays <= 0 {
		ttlDays = 365
	}
	raw, err := utils.CryptoRandomBytes(20)
	if err != nil {
		return nil, err
	}
	cleartext := APITokenPrefix + hex.EncodeToString(raw)
	tok := &APIToken{
		Title:          title,
		Token:          cleartext,
		TokenSha256:    HashAPIToken(cleartext),
		APIPermissions: desired,
		ExpiresAt:      now.AddDate(0, 0, ttlDays),
		OwnerID:        owner.ID,
	}
	if _, err := s.Nullable("token_salt", "token_hash", "token_last_eight").Insert(tok); err != nil {
		return nil, err
	}
	return &AgentTokenSyncResult{Token: tok, Created: true, Updated: false}, nil
}

func apiPermissionsEqual(a, b APIPermissions) bool {
	if len(a) != len(b) {
		return false
	}
	for group, aPerms := range a {
		bPerms, ok := b[group]
		if !ok {
			return false
		}
		aSorted := slices.Clone(aPerms)
		bSorted := slices.Clone(bPerms)
		slices.Sort(aSorted)
		slices.Sort(bSorted)
		if !slices.Equal(slices.Compact(aSorted), slices.Compact(bSorted)) {
			return false
		}
	}
	return true
}
