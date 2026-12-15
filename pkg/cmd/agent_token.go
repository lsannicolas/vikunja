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

package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/initialize"
	"code.vikunja.io/api/pkg/log"
	"code.vikunja.io/api/pkg/models"

	"github.com/spf13/cobra"
)

var (
	agentTokenFlagUser        string
	agentTokenFlagTitle       string
	agentTokenFlagCreateReady bool
	agentTokenFlagPromote     bool
	agentTokenFlagClearLapse  bool
	agentTokenFlagCreate      bool
	agentTokenFlagExtendDays  int
	agentTokenFlagTTLDays     int
	agentTokenFlagJSONOut     string
	agentTokenFlagURL         string
)

func init() {
	agentTokenListCmd.Flags().StringVarP(&agentTokenFlagUser, "user", "u", "", "Owner username or numeric user ID.")
	_ = agentTokenListCmd.MarkFlagRequired("user")

	agentTokenSyncCmd.Flags().StringVarP(&agentTokenFlagUser, "user", "u", "", "Owner username or numeric user ID.")
	_ = agentTokenSyncCmd.MarkFlagRequired("user")
	agentTokenSyncCmd.Flags().StringVarP(&agentTokenFlagTitle, "title", "t", "", "Exact API token title to sync (or create with --create).")
	_ = agentTokenSyncCmd.MarkFlagRequired("title")
	agentTokenSyncCmd.Flags().BoolVar(&agentTokenFlagCreateReady, "create-ready", false, "Grant work.create_ready so agents may file Ready items directly.")
	agentTokenSyncCmd.Flags().BoolVar(&agentTokenFlagPromote, "promote", false, "Grant work.promote so agents may promote Inbox items to Ready.")
	agentTokenSyncCmd.Flags().BoolVar(&agentTokenFlagClearLapse, "clear-lapse", false, "Grant work.clear_lapse.")
	agentTokenSyncCmd.Flags().BoolVar(&agentTokenFlagCreate, "create", false, "Issue a new token if no token with --title exists.")
	agentTokenSyncCmd.Flags().IntVar(&agentTokenFlagExtendDays, "extend-days", 0, "Ensure the token expires at least N days from now (0 leaves expiry unchanged).")
	agentTokenSyncCmd.Flags().IntVar(&agentTokenFlagTTLDays, "ttl-days", 365, "Lifetime in days when issuing a new token with --create.")
	agentTokenSyncCmd.Flags().StringVar(&agentTokenFlagJSONOut, "json-out", "", "When --create issues a new token, write {\"url\",\"token\"} mode 0600 to this path instead of printing the secret.")
	agentTokenSyncCmd.Flags().StringVar(&agentTokenFlagURL, "url", "http://slate:3456/api/v1", "API base URL written into --json-out.")

	agentTokenCmd.AddCommand(agentTokenListCmd, agentTokenSyncCmd)
	rootCmd.AddCommand(agentTokenCmd)
}

var agentTokenCmd = &cobra.Command{
	Use:   "agent-token",
	Short: "Inspect and sync Slate agent API token permissions locally.",
}

var agentTokenListCmd = &cobra.Command{
	Use:   "list",
	Short: "List a user's API tokens (titles, expiries, permissions; never secrets).",
	PreRun: func(_ *cobra.Command, _ []string) {
		initialize.FullInit()
	},
	Run: func(_ *cobra.Command, _ []string) {
		s := db.NewSession()
		defer s.Close()

		owner := getUserFromArg(s, agentTokenFlagUser)
		tokens, err := models.ListUserAPITokens(s, owner.ID)
		if err != nil {
			log.Fatalf("Could not list API tokens: %s", err)
		}
		if len(tokens) == 0 {
			fmt.Printf("No API tokens found for %q.\n", owner.Username)
			return
		}
		for _, tok := range tokens {
			fmt.Printf("id=%d title=%q expires=%s %s\n", tok.ID, tok.Title, tok.ExpiresAt.UTC().Format("2006-01-02"), formatTokenPerms(tok.APIPermissions))
		}
	},
}

var agentTokenSyncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Sync an existing Slate agent API token's permissions in place (or create one with --create).",
	PreRun: func(_ *cobra.Command, _ []string) {
		initialize.FullInit()
	},
	Run: func(_ *cobra.Command, _ []string) {
		s := db.NewSession()
		defer s.Close()

		owner := getUserFromArg(s, agentTokenFlagUser)
		res, err := models.SyncAgentAPIToken(s, owner, models.AgentTokenSyncOptions{
			Title:              agentTokenFlagTitle,
			IncludeCreateReady: agentTokenFlagCreateReady,
			IncludePromote:     agentTokenFlagPromote,
			IncludeClearLapse:  agentTokenFlagClearLapse,
			CreateIfMissing:    agentTokenFlagCreate,
			ExtendDays:         agentTokenFlagExtendDays,
			TTLDays:            agentTokenFlagTTLDays,
		})
		if err != nil {
			_ = s.Rollback()
			log.Fatalf("Could not sync agent API token: %s", err)
		}
		if err := s.Commit(); err != nil {
			log.Fatalf("Could not commit agent API token sync: %s", err)
		}

		state := "unchanged"
		if res.Created {
			state = "created"
		} else if res.Updated {
			state = "updated"
		}
		fmt.Printf("agent token %q (id=%d) %s: expires=%s %s\n",
			res.Token.Title, res.Token.ID, state, res.Token.ExpiresAt.UTC().Format("2006-01-02"), formatTokenPerms(res.Token.APIPermissions))

		if res.Created {
			if agentTokenFlagJSONOut != "" {
				if err := writeAgentConfigJSON(agentTokenFlagJSONOut, agentTokenFlagURL, res.Token.Token); err != nil {
					log.Fatalf("Token was created (id=%d) but writing %s failed: %s", res.Token.ID, agentTokenFlagJSONOut, err)
				}
				fmt.Printf("wrote agent config to %s (mode 0600)\n", agentTokenFlagJSONOut)
			} else {
				fmt.Printf("token=%s\n", res.Token.Token)
			}
		}
	},
}

func formatTokenPerms(perms models.APIPermissions) string {
	groups := make([]string, 0, len(perms))
	for g := range perms {
		groups = append(groups, g)
	}
	slices.Sort(groups)
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		p := slices.Clone(perms[g])
		slices.Sort(p)
		parts = append(parts, fmt.Sprintf("%s=[%s]", g, strings.Join(p, ",")))
	}
	return strings.Join(parts, " ")
}

func writeAgentConfigJSON(dest, apiURL, token string) error {
	payload, err := json.MarshalIndent(map[string]string{
		"url":   apiURL,
		"token": token,
	}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-token-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dest)
}
