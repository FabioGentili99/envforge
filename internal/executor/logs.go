package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/FabioGentili99/envforge/internal/labels"
)

// ErrNotRunning is returned when an environment has no containers.
var ErrNotRunning = errors.New("not running")

// LogsOptions selects which logs to show.
type LogsOptions struct {
	Nodes  []string // empty means all nodes
	Follow bool     // stream new lines until ctx is cancelled
	Tail   string   // number of lines from the end, or "all"
}

// Logs writes the logs of an environment's nodes to w. With several nodes,
// each line is prefixed with the node name. When following, nodes are
// streamed concurrently. Otherwise they are printed one after another.
func (e *Executor) Logs(ctx context.Context, env string, opts LogsOptions, w io.Writer) error {
	ctrs, err := e.nodes(ctx, env)
	if err != nil {
		return err
	}
	if len(ctrs) == 0 {
		return fmt.Errorf("environment %q is %w", env, ErrNotRunning)
	}
	targets, err := selectNodes(ctrs, opts.Nodes)
	if err != nil {
		return err
	}

	width := 0
	for _, c := range targets {
		width = max(width, len(c.Labels[labels.Node]))
	}
	var mu sync.Mutex // one line at a time on w

	stream := func(ctx context.Context, c container.Summary) error {
		node := c.Labels[labels.Node]
		rc, err := e.forID(c.ID).ContainerLogs(ctx, c.ID, client.ContainerLogsOptions{
			ShowStdout: true, ShowStderr: true, Follow: opts.Follow, Tail: opts.Tail,
		})
		if err != nil {
			return fmt.Errorf("logs of %s: %w", node, err)
		}
		defer rc.Close()

		lw := &lineWriter{mu: &mu, out: w}
		if len(targets) > 1 {
			lw.prefix = fmt.Sprintf("%-*s | ", width, node)
		}
		// Containers without a TTY multiplex stdout and stderr into one stream.
		_, err = stdcopy.StdCopy(lw, lw, rc)
		lw.flush()
		if err != nil && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			return fmt.Errorf("logs of %s: %w", node, err)
		}
		return nil
	}

	if !opts.Follow {
		for _, c := range targets {
			if err := stream(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}
	g, gctx := errgroup.WithContext(ctx)
	for _, c := range targets {
		g.Go(func() error { return stream(gctx, c) })
	}
	return g.Wait()
}

// failureLogLines is how many log lines a start failure shows.
const failureLogLines = 15

// lastLogs returns the last log lines of a container, formatted to append to
// an error. A failed up rolls back and removes the container, so this is the
// user's only chance to see why it failed. Returns "" if there are no logs.
func (e *Executor) lastLogs(ctx context.Context, id string) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	rc, err := e.forID(id).ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(failureLogLines),
	})
	if err != nil {
		return ""
	}
	defer rc.Close()
	var buf bytes.Buffer
	if _, err := stdcopy.StdCopy(&buf, &buf, rc); err != nil && buf.Len() == 0 {
		return ""
	}
	text := strings.TrimRight(buf.String(), "\r\n")
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = "    " + strings.TrimSuffix(l, "\r")
	}
	return "\n  last log lines:\n" + strings.Join(lines, "\n")
}

// selectNodes filters containers by node name, sorted by name.
func selectNodes(ctrs []container.Summary, nodes []string) ([]container.Summary, error) {
	var out []container.Summary
	var known []string
	for _, c := range ctrs {
		name := c.Labels[labels.Node]
		known = append(known, name)
		if len(nodes) == 0 || slices.Contains(nodes, name) {
			out = append(out, c)
		}
	}
	for _, n := range nodes {
		if !slices.Contains(known, n) {
			sort.Strings(known)
			return nil, fmt.Errorf("unknown node %q (nodes: %s)", n, strings.Join(known, ", "))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Labels[labels.Node] < out[j].Labels[labels.Node] })
	return out, nil
}

// lineWriter buffers partial writes and emits complete, prefixed lines,
// so lines from concurrent nodes never interleave mid-line.
type lineWriter struct {
	mu     *sync.Mutex
	out    io.Writer
	prefix string
	buf    []byte
}

func (l *lineWriter) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		l.emit(l.buf[:i])
		l.buf = l.buf[i+1:]
	}
}

func (l *lineWriter) flush() {
	if len(l.buf) > 0 {
		l.emit(l.buf)
		l.buf = nil
	}
}

func (l *lineWriter) emit(line []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.out, "%s%s\n", l.prefix, bytes.TrimSuffix(line, []byte("\r")))
}
