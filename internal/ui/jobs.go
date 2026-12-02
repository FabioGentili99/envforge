package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Runner runs envforge commands in-process, as typed in a terminal, writing
// their output to out (ADR-0045). The CLI provides it, so the UI does exactly
// what the commands do.
type Runner interface {
	Run(ctx context.Context, args []string, out io.Writer) error
	// Validate checks spec content as `envforge validate` would, as if it were
	// saved at path (variables and relative paths resolve from there).
	Validate(path string, data []byte) (SpecInfo, error)
}

// Job is an action started from the UI: one or more commands run in order.
type Job struct {
	ID       string     `json:"id"`
	Env      string     `json:"env"`
	Title    string     `json:"title"`
	Commands []string   `json:"commands"` // as they would be typed
	Started  time.Time  `json:"started"`
	Ended    *time.Time `json:"ended,omitempty"`
	Running  bool       `json:"running"`
	Error    string     `json:"error,omitempty"`
}

// job is a Job while the server tracks it: its output and how to cancel it.
type job struct {
	mu     sync.Mutex
	info   Job
	out    []byte
	cancel context.CancelFunc
}

// Write collects the commands' output.
func (j *job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.out = append(j.out, p...)
	return len(p), nil
}

// output returns the output from offset on, and whether the job has ended.
func (j *job) output(offset int) ([]byte, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if offset > len(j.out) {
		offset = len(j.out)
	}
	return append([]byte(nil), j.out[offset:]...), !j.info.Running
}

func (j *job) snapshot() Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.info
}

// jobs keeps recent jobs in memory, and allows one running job per environment:
// two actions at once on the same environment (e.g. up during down) would race.
type jobs struct {
	mu   sync.Mutex
	seq  int
	all  map[string]*job
	base context.Context // jobs outlive the request that started them
}

const keepJobs = 50

// ErrBusy means the environment already has a running job.
type ErrBusy struct{ Job string }

func (e ErrBusy) Error() string {
	return fmt.Sprintf("another action is running on this environment (%s)", e.Job)
}

func (js *jobs) start(env, title string, runner Runner, commands [][]string) (*job, error) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.all == nil {
		js.all = map[string]*job{}
	}
	for _, j := range js.all {
		if i := j.snapshot(); i.Env == env && i.Running {
			return nil, ErrBusy{i.Title}
		}
	}
	js.seq++
	base := js.base
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	j := &job{info: Job{ID: fmt.Sprintf("%d", js.seq), Env: env, Title: title, Started: time.Now().UTC(), Running: true}, cancel: cancel}
	for _, c := range commands {
		j.info.Commands = append(j.info.Commands, "envforge "+strings.Join(c, " "))
	}
	js.all[j.info.ID] = j
	js.prune()
	go func() {
		defer cancel()
		var err error
		for i, args := range commands {
			if len(commands) > 1 {
				fmt.Fprintf(j, "$ %s\n", j.info.Commands[i])
			}
			if err = runner.Run(ctx, args, j); err != nil {
				fmt.Fprintf(j, "Error: %v\n", err)
				break
			}
		}
		if ctx.Err() != nil && err != nil {
			// Like Ctrl+C on the command: it cleaned up what it had started
			// (an experiment heals its faults, up rolls back).
			fmt.Fprintln(j, "✗ cancelled from the UI")
			err = errors.New("cancelled")
		}
		j.mu.Lock()
		now := time.Now().UTC()
		j.info.Ended, j.info.Running = &now, false
		if err != nil {
			j.info.Error = err.Error()
		}
		j.mu.Unlock()
	}()
	return j, nil
}

// prune drops the oldest finished jobs beyond keepJobs. Called with js.mu held.
func (js *jobs) prune() {
	if len(js.all) <= keepJobs {
		return
	}
	var done []Job
	for _, j := range js.all {
		if i := j.snapshot(); !i.Running {
			done = append(done, i)
		}
	}
	sort.Slice(done, func(a, b int) bool { return done[a].Started.Before(done[b].Started) })
	for _, i := range done[:max(0, len(js.all)-keepJobs)] {
		delete(js.all, i.ID)
	}
}

func (js *jobs) get(id string) *job {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.all[id]
}

// forEnv lists the environment's jobs, newest first.
func (js *jobs) forEnv(env string) []Job {
	js.mu.Lock()
	defer js.mu.Unlock()
	out := []Job{}
	for _, j := range js.all {
		if i := j.snapshot(); i.Env == env {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Started.After(out[b].Started) })
	return out
}
