package monitor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func promServer(body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }))
}

func TestPrometheusValue(t *testing.T) {
	tests := []struct {
		name, body string
		want       float64
		wantErr    string
	}{
		{"vector", `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1,"12.5"]}]}}`, 12.5, ""},
		{"scalar", `{"status":"success","data":{"resultType":"scalar","result":[1,"3"]}}`, 3, ""},
		{"empty", `{"status":"success","data":{"resultType":"vector","result":[]}}`, 0, "no data"},
		{"many", `{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"1"]},{"value":[1,"2"]}]}}`, 0, "aggregate"},
		{"error", `{"status":"error","error":"parse error at char 5"}`, 0, "parse error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := promServer(tt.body)
			defer srv.Close()
			got, err := (&Prometheus{URL: srv.URL}).Value(context.Background(), "q")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Value = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
	srv := promServer(`{"status":"success","data":{"resultType":"vector","result":[]}}`)
	defer srv.Close()
	if _, err := (&Prometheus{URL: srv.URL}).Value(context.Background(), "q"); !errors.Is(err, ErrNoData) {
		t.Errorf("empty result must be ErrNoData, got %v", err)
	}
}
