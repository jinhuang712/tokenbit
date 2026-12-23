// Package sample writes the logs of a developer who does not exist, in the
// formats of the real tools. Pictures of the app and tries of a build read
// them, so that nobody's own usage is needed.
package sample

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// account is the only one of the developer.
const account = "sample"

// How far back the logs go, in days: a try now and then, and then twelve
// weeks of steady work.
const (
	firstDay  = 300
	steadyDay = 84
)

const (
	seed       = 20260101
	minute     = time.Minute
	weekLength = 7 * 24 * time.Hour
	fiveHours  = 5 * time.Hour
)

// Home is a home folder with the logs of every tool.
type Home struct {
	Path string
	Now  time.Time
	dice *dice
	root *os.Root
	err  error // the first one, which ends the writing

	windows []meter.Sample
}

// Write fills the folder path with logs up to now. The same moment gives the
// same logs.
func Write(ctx context.Context, path string, now time.Time) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	h := &Home{Path: path, Now: now.Truncate(time.Second), dice: &dice{seed}, root: root}
	h.claude()
	h.codex()
	h.gemini()
	h.openCode(ctx)
	h.settings()
	h.early()
	return errors.Join(h.err, root.Close())
}

// session is one sitting with a tool: replies to one model, a while apart.
type session struct {
	name    string
	model   string
	project string
	replies []reply
}

type reply struct {
	at                     time.Time
	fresh, cached, written int64 // of the input
	output                 int64
	took                   time.Duration // to write the output
}

func (r reply) tokens() codex.Tokens {
	input := r.fresh + r.cached + r.written
	return codex.Tokens{Input: input, Cached: r.cached, Written: r.written, Output: r.output, Total: input + r.output}
}

// withoutWrites makes sessions of a tool that does not tell what it wrote to
// the cache.
func withoutWrites(sessions []session) []session {
	for _, one := range sessions {
		for i, r := range one.replies {
			one.replies[i].fresh, one.replies[i].written = r.fresh+r.written, 0
		}
	}
	return sessions
}

// habit is how somebody uses a tool.
type habit struct {
	tool    string
	models  []modelHabit
	busy    func(day time.Time, ago int) float64 // sittings on a day
	context float64                              // tokens that a request carries
}

type modelHabit struct {
	name   string
	share  float64
	speed  float64 // tokens per second
	from   int     // the first day, in days ago; zero for all of them
	until  int     // the last one
	output float64
}

var projects = []string{"garden", "atlas", "paper-boat", "lighthouse"}

// sittings draws the sessions of a habit in the steady weeks, oldest first.
func (h *Home) sittings(use habit) []session { return h.between(use, steadyDay, 0) }

// between draws those from one day to another, both in days ago.
func (h *Home) between(use habit, first, last int) []session {
	var out []session
	for ago := first; ago >= last; ago-- {
		day := time.Date(h.Now.Year(), h.Now.Month(), h.Now.Day()-ago, 0, 0, 0, 0, h.Now.Location())
		count := use.busy(day, ago)
		n := int(count)
		if h.dice.part() < count-float64(n) {
			n++
		}
		for i := range n {
			if one, ok := h.sitting(use, day, ago); ok {
				one.name = fmt.Sprintf("sample-%s-%03d-%d", use.tool, firstDay-ago, i)
				out = append(out, one)
			}
		}
	}
	return out
}

func (h *Home) sitting(use habit, day time.Time, ago int) (session, bool) {
	model, ok := h.pick(use.models, ago)
	if !ok {
		return session{}, false
	}
	one := session{model: model.name, project: projects[h.dice.below(len(projects))]}
	at := day.Add(time.Duration((9 + 10*h.dice.part()) * float64(time.Hour)))
	carried := use.context * (.25 + .3*h.dice.part())
	for range 30 + h.dice.below(110) {
		at = at.Add(time.Duration((20 + 100*h.dice.wait()) * float64(time.Second)))
		if at.After(h.Now) {
			break
		}
		output := model.output * (.3 + h.dice.wait())
		written := 400 + 2600*h.dice.part()
		speed := model.speed * (1 + .12*h.dice.sway()) * (1 + .06*math.Sin(float64(ago)/4))
		one.replies = append(one.replies, reply{
			at: at, fresh: int64(3 + h.dice.below(40)), cached: int64(carried), written: int64(written), output: int64(output) + 40,
			took: time.Duration((output + 40) / max(speed, 8) * float64(time.Second)),
		})
		carried = min(carried+written+output, use.context)
	}
	return one, len(one.replies) > 0
}

func (h *Home) pick(models []modelHabit, ago int) (modelHabit, bool) {
	var sum float64
	var open []modelHabit
	for _, m := range models {
		if (m.from == 0 || ago <= m.from) && ago >= m.until {
			open = append(open, m)
			sum += m.share
		}
	}
	at := h.dice.part() * sum
	for _, m := range open {
		if at -= m.share; at <= 0 {
			return m, true
		}
	}
	return modelHabit{}, false
}

// workdays is a habit of the week, with weeks that are busier than others.
func workdays(most float64) func(time.Time, int) float64 {
	return func(day time.Time, ago int) float64 {
		wave := .7 + .3*math.Sin(float64(ago)/5)
		if day.Weekday() == time.Saturday {
			return most * wave * .25
		}
		if day.Weekday() == time.Sunday {
			return most * wave * .12
		}
		return most * wave
	}
}

// seldom is the habit of somebody who only tries a tool: a few days of the
// week, more of them as time goes on, and weeks without any.
func seldom(day time.Time, ago int) float64 {
	pause := math.Sin(float64(ago)/9) < -.35
	if pause || day.Weekday() == time.Sunday {
		return 0
	}
	return .2 + .7*float64(firstDay-ago)/(firstDay-steadyDay)
}

// ---- files ----

func (h *Home) write(file string, data []byte) {
	if h.err != nil {
		return
	}
	h.err = errors.Join(h.root.MkdirAll(filepath.Dir(file), 0o700), h.root.WriteFile(file, data, 0o600))
}

type lines struct {
	home *Home
	data []byte
}

func (l *lines) add(value map[string]any) {
	data, err := json.Marshal(value)
	if err != nil {
		l.home.err = errors.Join(l.home.err, err)
		return
	}
	l.data = append(append(l.data, data...), '\n')
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
