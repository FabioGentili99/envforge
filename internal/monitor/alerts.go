package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Alertmanager reads active alerts from the platform's Alertmanager (ADR-0032).
type Alertmanager struct {
	URL  string       // e.g. http://localhost:9093
	HTTP *http.Client // nil means a client with a 10s timeout
}

// Alert is an active alert.
type Alert struct {
	Name        string    `json:"name"`
	Severity    string    `json:"severity"` // critical, warning, info
	Env         string    `json:"env"`
	Node        string    `json:"node"`
	Summary     string    `json:"summary"`
	Description string    `json:"description"`
	Since       time.Time `json:"since"`
	// Suppressed is set when the alert is silenced or inhibited by another
	// alert (e.g. ScrapeTargetDown while its NodeDown fires).
	Suppressed bool              `json:"suppressed"`
	Labels     map[string]string `json:"labels"`
}

// severityRank orders alerts: critical first.
var severityRank = map[string]int{"critical": 0, "warning": 1, "info": 2}

// Alerts returns the active alerts, most severe and then oldest first.
// With env set, only that environment's alerts are returned.
func (a *Alertmanager) Alerts(ctx context.Context, env string) ([]Alert, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL+"/api/v2/alerts?active=true&silenced=true&inhibited=true", nil)
	if err != nil {
		return nil, err
	}
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("alertmanager is not reachable at %s: %w", a.URL, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alertmanager: HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}

	var raw []struct {
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
		StartsAt    time.Time         `json:"startsAt"`
		Status      struct {
			State string `json:"state"` // active, suppressed
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("alertmanager: %w", err)
	}
	var out []Alert
	for _, r := range raw {
		if env != "" && r.Labels["env"] != env {
			continue
		}
		out = append(out, Alert{
			Name:        r.Labels["alertname"],
			Severity:    r.Labels["severity"],
			Env:         r.Labels["env"],
			Node:        r.Labels["node"],
			Summary:     r.Annotations["summary"],
			Description: r.Annotations["description"],
			Since:       r.StartsAt,
			Suppressed:  r.Status.State == "suppressed",
			Labels:      r.Labels,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i].Severity), rank(out[j].Severity)
		if ri != rj {
			return ri < rj
		}
		return out[i].Since.Before(out[j].Since)
	})
	return out, nil
}

func rank(severity string) int {
	if r, ok := severityRank[severity]; ok {
		return r
	}
	return len(severityRank)
}

// CountByEnv counts the alerts that are not suppressed, per environment.
func CountByEnv(alerts []Alert) map[string]int {
	out := map[string]int{}
	for _, a := range alerts {
		if !a.Suppressed {
			out[a.Env]++
		}
	}
	return out
}
