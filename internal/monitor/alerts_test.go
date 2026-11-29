package monitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const alertsJSON = `[
 {"labels":{"alertname":"CPUThrottled","severity":"info","env":"etl","node":"kafka"},
  "annotations":{"summary":"throttled"},"startsAt":"2026-11-28T10:00:00Z","status":{"state":"active"}},
 {"labels":{"alertname":"ScrapeTargetDown","severity":"warning","env":"etl","node":"processor"},
  "annotations":{"summary":"scrape"},"startsAt":"2026-11-28T10:01:00Z","status":{"state":"suppressed"}},
 {"labels":{"alertname":"NodeDown","severity":"critical","env":"etl","node":"processor"},
  "annotations":{"summary":"down","description":"details"},"startsAt":"2026-11-28T10:02:00Z","status":{"state":"active"}},
 {"labels":{"alertname":"HostMemoryHigh","severity":"warning","host":"local"},
  "annotations":{"summary":"host"},"startsAt":"2026-11-28T09:00:00Z","status":{"state":"active"}}
]`

func TestAlerts(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		fmt.Fprint(w, alertsJSON)
	}))
	defer srv.Close()
	am := &Alertmanager{URL: srv.URL}

	all, err := am.Alerts(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if query != "active=true&silenced=true&inhibited=true" {
		t.Errorf("query = %q: suppressed alerts must be included", query)
	}
	var order []string
	for _, a := range all {
		order = append(order, a.Name)
	}
	want := []string{"NodeDown", "HostMemoryHigh", "ScrapeTargetDown", "CPUThrottled"} // severity, then oldest first
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	if !all[2].Suppressed || all[0].Description != "details" || all[0].Node != "processor" {
		t.Errorf("fields not mapped: %+v", all)
	}

	etl, _ := am.Alerts(context.Background(), "etl")
	if len(etl) != 3 {
		t.Errorf("env filter: %d alerts, want 3", len(etl))
	}
	counts := CountByEnv(all)
	if counts["etl"] != 2 || counts[""] != 1 {
		t.Errorf("CountByEnv = %v, want suppressed alerts left out", counts)
	}
}

func TestAlertsUnreachable(t *testing.T) {
	_, err := (&Alertmanager{URL: "http://127.0.0.1:1"}).Alerts(context.Background(), "")
	if err == nil {
		t.Error("want an error when Alertmanager is not reachable")
	}
}
