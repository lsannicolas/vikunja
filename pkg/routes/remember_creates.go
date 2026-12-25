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

package routes

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	"code.vikunja.io/api/pkg/modules/auth"

	"github.com/labstack/echo/v5"
)

// createIDHeader carries an id the client picked for a create. It sends the same id when it tries again after no
// answer came (frontend/src/client/createIds.ts).
const createIDHeader = "Idempotency-Key"

const (
	createAnswersKept = 15 * time.Minute
	// What a page makes with one tap is a few kilobytes, a hundred tasks at once some hundred. Past these limits a create
	// is made as if it had no id.
	createBytesKept   = 1 << 20
	createBytesMost   = 64 << 20 // all answers together
	createAnswersMost = 1000
)

// The creates a person repeats after a lost answer. No other answer is kept: some hold a secret that is shown once, such as
// a new token or an invite link.
var rememberedCreates = regexp.MustCompile(`/(labels|projects|tasks|comments|buckets|filters|teams|views|duplicate|relations|time-entries|projects/[0-9]+/tasks/bulk)/?$`)

type createAnswer struct {
	done     chan struct{} // closed once the request that makes the thing has ended
	finished time.Time     // zero until then
	header   http.Header   // nil when nothing was made
	body     bytes.Buffer
}

// createRecorder copies an answer that says something was made.
type createRecorder struct {
	http.ResponseWriter
	answer *createAnswer
}

func (r *createRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *createRecorder) WriteHeader(status int) {
	if status == http.StatusCreated {
		r.answer.header = r.Header().Clone()
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *createRecorder) Write(b []byte) (int, error) {
	if r.answer.header != nil {
		r.answer.body.Write(b)
	}
	return r.ResponseWriter.Write(b)
}

// rememberCreates gives a create that is sent again the answer of the first one instead of making a second thing.
// It only knows a request by the same person, with the same id, path and body.
func rememberCreates() echo.MiddlewareFunc {
	var mu sync.Mutex
	answers := map[[sha256.Size]byte]*createAnswer{}
	bytesKept := 0

	// The answer to give, or a new one to fill in.
	find := func(key [sha256.Size]byte) (answer *createAnswer, known bool) {
		mu.Lock()
		defer mu.Unlock()
		for k, a := range answers {
			if !a.finished.IsZero() && time.Since(a.finished) > createAnswersKept {
				bytesKept -= a.body.Len()
				delete(answers, k)
			}
		}
		if answer, known = answers[key]; !known {
			answer = &createAnswer{done: make(chan struct{})}
			if len(answers) < createAnswersMost {
				answers[key] = answer
			}
		}
		return answer, known
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			req := c.Request()
			id := req.Header.Get(createIDHeader)
			if req.Method != http.MethodPost || id == "" || !auth.HasAuthInContext(c) ||
				req.ContentLength > createBytesKept || !rememberedCreates.MatchString(req.URL.Path) {
				return next(c)
			}
			person, err := auth.GetAuthFromClaims(c)
			if err != nil {
				return err
			}
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return err
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			if len(body) > createBytesKept { // its length was not said up front
				return next(c)
			}
			// The type tells a person from a link share with the same number.
			key := sha256.Sum256(fmt.Appendf(nil, "%T %d %q %q %q", person, person.GetID(), id, req.URL.RequestURI(), body))

			answer, known := find(key)
			for known {
				select {
				case <-answer.done:
				case <-req.Context().Done():
					return req.Context().Err()
				}
				if answer.header != nil {
					header := c.Response().Header()
					for name, values := range answer.header {
						if len(header.Values(name)) == 0 {
							header[name] = values
						}
					}
					c.Response().WriteHeader(http.StatusCreated)
					_, err := c.Response().Write(answer.body.Bytes())
					return err
				}
				answer, known = find(key) // that one failed, so this one is the first now
			}

			defer func() {
				mu.Lock()
				defer mu.Unlock()
				if answers[key] == answer {
					size := answer.body.Len()
					if answer.header == nil || size > createBytesKept || bytesKept+size > createBytesMost {
						delete(answers, key)
					} else {
						bytesKept += size
					}
				}
				answer.finished = time.Now()
				close(answer.done)
			}()
			original := c.Response()
			c.SetResponse(&createRecorder{ResponseWriter: original, answer: answer})
			defer c.SetResponse(original)
			return next(c)
		}
	}
}
