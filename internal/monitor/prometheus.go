package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoData means a query returned no series (e.g. the metric doesn't exist yet).
var ErrNoData = errors.New("no data")

// Prometheus runs instant queries against the platform's Prometheus.
type Prometheus struct {
	URL  string       // e.g. http://localhost:9090
	HTTP *http.Client // nil means a client with a 10s timeout
}

// Value runs an instant query that must return a single number: a scalar or a
// vector with exactly one series. Aggregate with sum/max/avg otherwise.
func (p *Prometheus) Value(ctx context.Context, query string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL+"/api/v1/query?"+url.Values{"query": {query}}.Encode(), nil)
	if err != nil {
		return 0, err
	}
	client := p.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("prometheus is not reachable at %s: %w", p.URL, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return 0, err
	}
	var r struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			ResultType string          `json:"resultType"`
			Result     json.RawMessage `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return 0, fmt.Errorf("prometheus: HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	if r.Status != "success" {
		return 0, fmt.Errorf("prometheus: %s", r.Error)
	}

	var sample [2]any // [timestamp, "value"]
	switch r.Data.ResultType {
	case "scalar":
		if err := json.Unmarshal(r.Data.Result, &sample); err != nil {
			return 0, err
		}
	case "vector":
		var vec []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		}
		if err := json.Unmarshal(r.Data.Result, &vec); err != nil {
			return 0, err
		}
		switch len(vec) {
		case 0:
			return 0, ErrNoData
		case 1:
			sample = vec[0].Value
		default:
			return 0, fmt.Errorf("query returned %d series, want one: aggregate it, e.g. sum(...) or max(...)", len(vec))
		}
	default:
		return 0, fmt.Errorf("query returned a %s, want a single number", r.Data.ResultType)
	}
	s, ok := sample[1].(string)
	if !ok {
		return 0, errors.New("prometheus: unexpected sample format")
	}
	return strconv.ParseFloat(s, 64) // handles "NaN" and "+Inf" too
}
