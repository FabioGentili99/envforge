// Package ui serves envforge's web UI (ADR-0044): a single-page app embedded
// in the binary, and a small JSON API with server-sent events for live
// updates. It only listens on localhost. Changes run envforge's own commands
// as background jobs (ADR-0045).
package ui

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/chaos"
	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/monitor"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/snapshot"
	"github.com/FabioGentili99/envforge/internal/state"
)

// dist holds the built single-page app (web/, `npm run build`).
//
//go:embed all:dist
var dist embed.FS

// Connector opens Docker clients for remote hosts.
type Connector func(ctx context.Context, hosts []string) (map[string]host.Docker, error)

// Server answers the UI's API calls.
type Server struct {
	Docker       host.Docker // local daemon
	Connect      Connector   // remote hosts, on demand
	State        *state.Store
	SnapshotsDir string
	Runner       Runner // runs envforge commands for actions; nil makes the UI read-only

	jobs   jobs
	mu     sync.Mutex
	remote map[string]host.Docker // cached connections
}

// Handler returns the HTTP handler: API under /api/, the app everywhere else.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/environments", s.environments)
	mux.HandleFunc("GET /api/environments/{env}", s.environment)
	mux.HandleFunc("GET /api/environments/{env}/events", s.events)
	mux.HandleFunc("GET /api/environments/{env}/logs", s.logs)
	if s.Runner != nil {
		mux.HandleFunc("POST /api/environments/{env}/actions", s.action)
		mux.HandleFunc("GET /api/environments/{env}/spec", s.getSpec)
		mux.HandleFunc("POST /api/environments/{env}/spec/check", s.checkSpec)
		mux.HandleFunc("PUT /api/environments/{env}/spec", s.saveSpec)
		mux.HandleFunc("GET /api/jobs/{id}/output", s.jobOutput)
		mux.HandleFunc("POST /api/jobs/{id}/cancel", s.cancelJob)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		httpStatus(w, http.StatusNotFound, errors.New("no such API (is the UI read-only? see envforge ui --help)"))
	})
	app, _ := fs.Sub(dist, "dist")
	mux.Handle("/", spa(app))
	return localOnly(mux)
}

// localOnly rejects requests whose Host isn't localhost: a web page elsewhere
// could otherwise reach this server through DNS rebinding.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		if h != "localhost" && h != "127.0.0.1" && h != "[::1]" && h != "::1" {
			http.Error(w, "envforge ui only answers on localhost", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// spa serves files, and index.html for client-side routes.
func spa(app fs.FS) http.Handler {
	files := http.FileServerFS(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(app, p); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(app, "index.html")
		if err != nil {
			http.Error(w, "the UI was not built into this binary (cd web && npm run build)", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

// ---- data ------------------------------------------------------------------

// EnvSummary is one row of the environment list.
type EnvSummary struct {
	Name    string   `json:"name"`
	Status  string   `json:"status"` // running, degraded, down, failed, starting
	Running int      `json:"running"`
	Nodes   int      `json:"nodes"`
	Remote  []string `json:"remote"` // remote hosts the environment uses
	// RemoteNodes counts the nodes on remote hosts (Running counts local ones only).
	RemoteNodes int       `json:"remoteNodes"`
	Alerts      int       `json:"alerts"`
	Spec        string    `json:"spec,omitempty"`
	Updated     time.Time `json:"updated"`
	System      bool      `json:"system"` // the platform or a host agent
}

// EnvDetail is everything the environment page shows.
type EnvDetail struct {
	Name      string          `json:"name"`
	Status    string          `json:"status"`
	Nodes     []NodeInfo      `json:"nodes"`
	Hosts     []string        `json:"hosts"`
	Alerts    []monitor.Alert `json:"alerts"`
	Faults    []chaos.Fault   `json:"faults"`
	Snapshots []SnapshotInfo  `json:"snapshots"`
	Links     []Link          `json:"links"`
	Platform  bool            `json:"platform"` // the monitoring platform is running
	History   []state.Event   `json:"history"`
	Errors    []string        `json:"errors,omitempty"` // partial failures (e.g. a host offline)
	// Actionable is set when the UI can change the environment (ADR-0045).
	Actionable bool               `json:"actionable"`
	Jobs       []Job              `json:"jobs"` // actions started from the UI, newest first
	Generated  time.Time          `json:"generated"`
	Record     *state.Environment `json:"record,omitempty"`
}

// NodeInfo is a node of the environment.
type NodeInfo struct {
	executor.NodeStatus
	Fault string `json:"fault,omitempty"` // active chaos fault on it
}

// SnapshotInfo is a snapshot of the environment.
type SnapshotInfo struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Size    int64     `json:"size"`
	Volumes int       `json:"volumes"`
	Paused  bool      `json:"paused"`
}

// Link points to another tool.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

func (s *Server) environments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recs, err := s.State.Environments()
	if err != nil {
		httpError(w, err)
		return
	}
	live, err := (&executor.Executor{Docker: s.Docker}).Overview(ctx)
	if err != nil {
		httpError(w, err)
		return
	}
	alerts := map[string]int{}
	qctx, cancel := quick(ctx)
	defer cancel()
	if all, err := s.alertmanager().Alerts(qctx, ""); err == nil {
		alerts = monitor.CountByEnv(all)
	}
	rows := map[string]*EnvSummary{}
	for _, rec := range recs {
		row := &EnvSummary{Name: rec.Name, Status: rec.Status, Spec: rec.SpecPath, Updated: rec.UpdatedAt}
		for _, n := range rec.Nodes {
			if _, h, ok := strings.Cut(n, "@"); ok {
				row.RemoteNodes++
				if !contains(row.Remote, h) {
					row.Remote = append(row.Remote, h)
				}
			}
		}
		row.Nodes = len(rec.Nodes)
		rows[rec.Name] = row
	}
	for name, l := range live {
		if len(l.Nodes) == 0 {
			continue // only volumes, networks or images left
		}
		row := rows[name]
		if row == nil {
			row = &EnvSummary{Name: name, Status: state.StatusUp}
			rows[name] = row
		}
		row.Running = l.Running()
		if row.Nodes < len(l.Nodes) {
			row.Nodes = len(l.Nodes)
		}
	}
	out := make([]EnvSummary, 0, len(rows))
	for name, row := range rows {
		isLive := live[name] != nil && len(live[name].Nodes) > 0 // kept volumes alone don't make it live
		switch {
		case !isLive && len(row.Remote) == 0 && row.Status == state.StatusUp:
			row.Status = "missing"
		case !isLive && len(row.Remote) == 0:
			// keep the recorded status (down, failed...)
		case row.Running < row.Nodes-row.RemoteNodes && isLive:
			row.Status = "degraded"
		case isLive:
			row.Status = "running"
		}
		row.Alerts = alerts[name]
		row.System = name == platform.Name || platform.IsAgentEnv(name)
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].System != out[j].System {
			return !out[i].System
		}
		return out[i].Name < out[j].Name
	})
	writeJSON(w, out)
}

func (s *Server) environment(w http.ResponseWriter, r *http.Request) {
	d, err := s.detail(r.Context(), r.PathValue("env"))
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, d)
}

func (s *Server) detail(ctx context.Context, env string) (*EnvDetail, error) {
	d := &EnvDetail{Name: env, Generated: time.Now().UTC(), Nodes: []NodeInfo{}, Alerts: []monitor.Alert{},
		Faults: []chaos.Fault{}, Snapshots: []SnapshotInfo{}, Links: []Link{}, History: []state.Event{}}
	rec, ok, err := s.State.Get(env)
	if err != nil {
		return nil, err
	}
	var remoteHosts []string
	if ok {
		d.Record = &rec
		d.Status = rec.Status
		for _, n := range rec.Nodes {
			if _, h, ok := strings.Cut(n, "@"); ok && !contains(remoteHosts, h) {
				remoteHosts = append(remoteHosts, h)
			}
		}
	}
	remote := s.clients(ctx, remoteHosts, d)
	ex := &executor.Executor{Docker: s.Docker, Remote: remote}
	nodes, err := ex.Status(ctx, env)
	if err != nil {
		d.Errors = append(d.Errors, err.Error())
	}
	faults, err := (&chaos.Chaos{Docker: s.Docker, Remote: remote}).List(ctx, env)
	if err != nil {
		d.Errors = append(d.Errors, err.Error())
	}
	active := map[string]string{}
	for _, f := range faults {
		if f.Running {
			active[f.Target] = strings.TrimSpace(f.Kind + " " + f.Spec)
		}
		d.Faults = append(d.Faults, f)
	}
	hosts := map[string]bool{}
	running := 0
	for _, n := range nodes {
		d.Nodes = append(d.Nodes, NodeInfo{NodeStatus: n, Fault: active[n.Node]})
		hosts[n.Host] = true
		if n.State == "running" {
			running++
		}
	}
	for h := range hosts {
		d.Hosts = append(d.Hosts, h)
	}
	sort.Slice(d.Hosts, func(i, j int) bool {
		return d.Hosts[i] == "local" || (d.Hosts[j] != "local" && d.Hosts[i] < d.Hosts[j])
	})
	if s.Runner != nil {
		_, err := s.actionable(env)
		d.Actionable = err == nil
	}
	d.Jobs = s.jobs.forEnv(env)
	switch {
	case len(nodes) == 0 && d.Status == "":
		return nil, fmt.Errorf("unknown environment %q", env)
	case len(nodes) == 0:
		// recorded status (down, failed)
	case running == len(nodes):
		d.Status = "running"
	default:
		d.Status = "degraded"
	}

	qctx, cancel := quick(ctx)
	defer cancel()
	if alerts, err := s.alertmanager().Alerts(qctx, env); err == nil {
		d.Alerts = append(d.Alerts, alerts...)
		d.Platform = true
	}
	if !d.Platform {
		_, err := s.Docker.ContainerInspect(qctx, platform.Name+"-"+platform.Grafana, client.ContainerInspectOptions{})
		d.Platform = err == nil
	}
	if d.Platform {
		d.Links = append(d.Links,
			Link{"Environment overview", platform.DashboardURL(env)},
			Link{"Logs in Grafana", platform.GrafanaURL + "/d/envforge-env?var-env=" + env + "&viewPanel=logs"},
			Link{"Alerts", platform.AlertmanagerURL + "/#/alerts?filter=%7Benv%3D%22" + env + "%22%7D"},
		)
	}
	if list, err := snapshot.List(s.SnapshotsDir, env); err == nil {
		for _, sn := range list {
			d.Snapshots = append(d.Snapshots, SnapshotInfo{Name: sn.Name, Created: sn.Created, Size: sn.Size(), Volumes: len(sn.Volumes), Paused: len(sn.Paused) > 0})
		}
	}
	if events, err := s.State.Events(env, 15); err == nil {
		d.History = append(d.History, events...)
	}
	return d, nil
}

// events streams the environment's detail whenever it changes (SSE).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := sseStart(w)
	if !ok {
		return
	}
	env := r.PathValue("env")
	var last []byte
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		d, err := s.detail(r.Context(), env)
		var data []byte
		if err != nil {
			data, _ = json.Marshal(map[string]string{"error": err.Error()})
		} else {
			d.Generated = time.Time{} // don't count the timestamp as a change
			data, _ = json.Marshal(d)
		}
		if string(data) != string(last) {
			fmt.Fprintf(w, "data: %s\n\n", data)
			last = data
		} else {
			fmt.Fprint(w, ": keep-alive\n\n")
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

// logs streams log lines of the environment's nodes (SSE), from the last 200.
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	flusher, ok := sseStart(w)
	if !ok {
		return
	}
	env := r.PathValue("env")
	var nodes []string
	if n := r.URL.Query().Get("node"); n != "" {
		nodes = []string{n}
	}
	var remoteHosts []string
	if rec, ok, _ := s.State.Get(env); ok {
		for _, n := range rec.Nodes {
			if _, h, ok := strings.Cut(n, "@"); ok && !contains(remoteHosts, h) {
				remoteHosts = append(remoteHosts, h)
			}
		}
	}
	ex := &executor.Executor{Docker: s.Docker, Remote: s.clients(r.Context(), remoteHosts, nil)}
	out := &sseLines{w: w, f: flusher}
	err := ex.Logs(r.Context(), env, executor.LogsOptions{Nodes: nodes, Follow: true, Tail: "200"}, out)
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(w, "event: failure\ndata: %s\n\n", jsonString(err.Error()))
		flusher.Flush()
	}
}

// sseLines turns written log lines into SSE messages.
type sseLines struct {
	mu  sync.Mutex
	w   io.Writer
	f   http.Flusher
	buf []byte
}

func (s *sseLines) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
	for {
		i := strings.IndexByte(string(s.buf), '\n')
		if i < 0 {
			break
		}
		if _, err := fmt.Fprintf(s.w, "data: %s\n\n", jsonString(string(s.buf[:i]))); err != nil {
			return 0, err
		}
		s.buf = s.buf[i+1:]
	}
	s.f.Flush()
	return len(p), nil
}

// ---- helpers ---------------------------------------------------------------

func (s *Server) clients(ctx context.Context, hosts []string, d *EnvDetail) map[string]host.Docker {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.remote == nil {
		s.remote = map[string]host.Docker{}
	}
	var missing []string
	for _, h := range hosts {
		if _, ok := s.remote[h]; !ok {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 && s.Connect != nil {
		conns, err := s.Connect(ctx, missing)
		for h, c := range conns {
			s.remote[h] = c
		}
		if err != nil && d != nil {
			d.Errors = append(d.Errors, err.Error())
		}
	}
	out := map[string]host.Docker{}
	for _, h := range hosts {
		if c, ok := s.remote[h]; ok {
			out[h] = c
		}
	}
	return out
}

func (s *Server) alertmanager() *monitor.Alertmanager {
	return &monitor.Alertmanager{URL: platform.AlertmanagerURL}
}

// quick bounds calls to the platform, which may well not be running.
func quick(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 1500*time.Millisecond)
}

func sseStart(w http.ResponseWriter) (http.Flusher, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	f.Flush()
	return f, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if strings.HasPrefix(err.Error(), "unknown environment") {
		code = http.StatusNotFound
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
