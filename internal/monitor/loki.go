package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Loki reads log history from the platform's Loki (ADR-0029).
type Loki struct {
	URL  string       // e.g. http://localhost:3100
	HTTP *http.Client // nil means a client with a 30s timeout
}

// LogQuery selects log lines of one environment.
type LogQuery struct {
	Env   string
	Nodes []string  // empty means all nodes
	Start time.Time // oldest line to return
	End   time.Time // newest line to return (zero means now)
	Limit int       // maximum number of lines: the newest ones are kept
}

// LogLine is one log line of a node.
type LogLine struct {
	Time   time.Time
	Node   string
	Stream string // stdout or stderr
	Line   string
}

// Selector returns the LogQL stream selector of a query, e.g.
// {env="etl", node=~"kafka|processor"}.
func (q LogQuery) Selector() string {
	sel := "env=" + strconv.Quote(q.Env)
	if len(q.Nodes) > 0 {
		alts := make([]string, len(q.Nodes))
		for i, n := range q.Nodes {
			alts[i] = regexp.QuoteMeta(n)
		}
		sel += ", node=~" + strconv.Quote(strings.Join(alts, "|"))
	}
	return "{" + sel + "}"
}

// Query returns the newest Limit lines matching q, oldest first.
func (l *Loki) Query(ctx context.Context, q LogQuery) ([]LogLine, error) {
	end := q.End
	if end.IsZero() {
		end = time.Now()
	}
	params := url.Values{
		"query":     {q.Selector()},
		"start":     {strconv.FormatInt(q.Start.UnixNano(), 10)},
		"end":       {strconv.FormatInt(end.UnixNano(), 10)},
		"limit":     {strconv.Itoa(q.Limit)},
		"direction": {"backward"}, // newest first, so Limit keeps the most recent lines
	}
	var resp struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Stream map[string]string `json:"stream"`
				Values [][2]string       `json:"values"` // [unix nanoseconds, line]
			} `json:"result"`
		} `json:"data"`
	}
	if err := l.get(ctx, "/loki/api/v1/query_range", params, &resp); err != nil {
		return nil, err
	}

	var lines []LogLine
	for _, r := range resp.Data.Result {
		for _, v := range r.Values {
			ns, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("loki: bad timestamp %q", v[0])
			}
			lines = append(lines, LogLine{Time: time.Unix(0, ns), Node: r.Stream["node"], Stream: r.Stream["stream"], Line: v[1]})
		}
	}
	// Streams come back separately: merge them into one timeline.
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Time.Before(lines[j].Time) })
	return lines, nil
}

// Ready reports whether Loki answers and is ready to serve queries.
func (l *Loki) Ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.URL+"/ready", nil)
	if err != nil {
		return err
	}
	res, err := l.client().Do(req)
	if err != nil {
		return fmt.Errorf("loki is not reachable at %s: %w", l.URL, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("loki at %s is not ready (HTTP %d)", l.URL, res.StatusCode)
	}
	return nil
}

func (l *Loki) get(ctx context.Context, path string, params url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.URL+path+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := l.client().Do(req)
	if err != nil {
		return fmt.Errorf("loki is not reachable at %s: %w", l.URL, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("loki: HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.Unmarshal(body, out)
}

func (l *Loki) client() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}
