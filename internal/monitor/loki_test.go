package monitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSelector(t *testing.T) {
	tests := []struct {
		q    LogQuery
		want string
	}{
		{LogQuery{Env: "etl"}, `{env="etl"}`},
		{LogQuery{Env: "etl", Nodes: []string{"kafka", "source.orders"}}, `{env="etl", node=~"kafka|source\\.orders"}`},
	}
	for _, tt := range tests {
		if got := tt.q.Selector(); got != tt.want {
			t.Errorf("Selector() = %s, want %s", got, tt.want)
		}
	}
}

func TestQueryMergesStreamsInTimeOrder(t *testing.T) {
	var gotQuery, gotDirection string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/loki/api/v1/query_range" {
			http.NotFound(w, r)
			return
		}
		gotQuery, gotDirection = r.URL.Query().Get("query"), r.URL.Query().Get("direction")
		// Two streams, each newest first (direction=backward), interleaved in time.
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"streams","result":[
			{"stream":{"env":"etl","node":"kafka","stream":"stdout"},"values":[["3000000000","k2"],["1000000000","k1"]]},
			{"stream":{"env":"etl","node":"processor","stream":"stderr"},"values":[["2000000000","p1"]]}]}}`)
	}))
	defer srv.Close()

	lines, err := (&Loki{URL: srv.URL}).Query(context.Background(), LogQuery{Env: "etl", Start: time.Unix(0, 0), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != `{env="etl"}` || gotDirection != "backward" {
		t.Errorf("query=%q direction=%q", gotQuery, gotDirection)
	}
	var got []string
	for _, l := range lines {
		got = append(got, l.Node+":"+l.Line)
	}
	if strings.Join(got, ",") != "kafka:k1,processor:p1,kafka:k2" {
		t.Errorf("lines = %v, want one timeline oldest first", got)
	}
	if lines[1].Stream != "stderr" || !lines[0].Time.Equal(time.Unix(1, 0)) {
		t.Errorf("line metadata = %+v", lines[1])
	}
}

func TestQueryReportsHTTPErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "parse error at line 1", http.StatusBadRequest)
	}))
	defer srv.Close()
	_, err := (&Loki{URL: srv.URL}).Query(context.Background(), LogQuery{Env: "x", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "HTTP 400: parse error") {
		t.Errorf("err = %v", err)
	}
	if err := (&Loki{URL: srv.URL}).Ready(context.Background()); err == nil {
		t.Error("Ready must fail on a non-200 answer")
	}
}
