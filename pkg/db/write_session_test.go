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

package db

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
	"xorm.io/xorm/names"
)

type writeSessionTestRow struct {
	ID    int64 `xorm:"autoincr not null unique pk"`
	Saves int64
}

// The shared-cache engine of the other tests locks whole tables, so this needs a database file as the server has it.
func useSqliteFile(t *testing.T) {
	config.InitDefaultConfig()
	engine, err := xorm.NewEngine("sqlite3", filepath.Join(t.TempDir(), "vikunja.db")+"?_busy_timeout=5000&_journal_mode=WAL")
	require.NoError(t, err)
	engine.SetMapper(names.GonicMapper{})
	engine.AddHook(writeInvalidationHook{})
	previous := x
	x = engine
	t.Cleanup(func() {
		x = previous
		_ = engine.Close()
	})
	require.NoError(t, engine.Sync(&writeSessionTestRow{}))
	_, err = engine.Insert(&writeSessionTestRow{})
	require.NoError(t, err)
}

func readThenWrite(s *xorm.Session) error {
	defer s.Close()
	row := &writeSessionTestRow{}
	if _, err := s.ID(1).Get(row); err != nil {
		return err
	}
	// Room for another writer to commit between the read and the write.
	time.Sleep(2 * time.Millisecond)
	row.Saves++
	if _, err := s.ID(1).Cols("saves").Update(row); err != nil {
		return err
	}
	return s.Commit()
}

func TestNewWriteSession(t *testing.T) {
	t.Run("parallel saves all go through and none is lost", func(t *testing.T) {
		useSqliteFile(t)
		const saves = 40
		errs := make([]error, saves)
		var wg sync.WaitGroup
		for i := range saves {
			wg.Go(func() { errs[i] = readThenWrite(NewWriteSession()) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		AssertExists(t, "write_session_test_row", map[string]interface{}{"id": 1, "saves": saves}, false)
	})

	t.Run("reads do not wait for a save", func(t *testing.T) {
		useSqliteFile(t)
		save := NewWriteSession()
		defer save.Close()

		for name, open := range map[string]func() *xorm.Session{
			"read session": NewReadSession,
			"transaction":  NewSession,
		} {
			start := time.Now()
			s := open()
			has, err := s.ID(1).Get(&writeSessionTestRow{})
			s.Close()
			require.NoError(t, err, name)
			assert.True(t, has, name)
			assert.Less(t, time.Since(start), time.Second, name)
		}
	})

	t.Run("the lock does not switch off the memo", func(t *testing.T) {
		useSqliteFile(t)
		s := NewWriteSession()
		defer s.Close()
		fetches := 0
		for range 2 {
			_, err := Remember(s, "key", func() (int, error) {
				fetches++
				return 1, nil
			})
			require.NoError(t, err)
		}
		assert.Equal(t, 1, fetches)
	})
}
