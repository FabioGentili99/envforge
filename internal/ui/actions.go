package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FabioGentili99/envforge/internal/experiment"
	"github.com/FabioGentili99/envforge/internal/platform"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/state"
)

// SpecInfo describes a valid spec.
type SpecInfo struct {
	Name  string `json:"name"`
	Nodes int    `json:"nodes"`
}

// ActionRequest is a change the page asks for (ADR-0045). The server turns it
// into envforge commands itself: the page never sends command lines.
type ActionRequest struct {
	Action string `json:"action"` // up, down, restart, chaos, heal, experiment

	Volumes bool `json:"volumes,omitempty"` // down: also delete named volumes

	Kind     string   `json:"kind,omitempty"`     // chaos: latency, loss, pause, kill, stress, partition, restart
	Node     string   `json:"node,omitempty"`     // chaos and heal (heal: empty means every fault)
	Value    string   `json:"value,omitempty"`    // latency: delay (200ms); loss: percent
	Duration string   `json:"duration,omitempty"` // chaos: how long ("" = default, "0" = until healed)
	Jitter   string   `json:"jitter,omitempty"`   // latency
	CPU      int      `json:"cpu,omitempty"`      // stress: busy workers
	Memory   string   `json:"memory,omitempty"`   // stress: e.g. 256Mi
	Neighbor bool     `json:"neighbor,omitempty"` // stress: beside the node, outside its limits
	Others   []string `json:"others,omitempty"`   // partition: the other side (empty: every other node)

	File string `json:"file,omitempty"` // experiment: one of the files listed by the spec endpoint
}

// ExperimentFile is an experiment found next to the spec.
type ExperimentFile struct {
	File        string `json:"file"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SpecFile is the spec of an environment, for the editor.
type SpecFile struct {
	Path        string           `json:"path"`
	Content     string           `json:"content"`
	Experiments []ExperimentFile `json:"experiments"`
}

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// guard rejects state-changing requests that don't come from the UI itself.
// A page on another site can send a POST to localhost (a form, or fetch in
// no-cors mode), but it can't add a custom header without a CORS preflight,
// which this server never approves.
func guard(w http.ResponseWriter, r *http.Request) bool {
	reject := func(why string) bool {
		http.Error(w, "refused: "+why, http.StatusForbidden)
		return false
	}
	if r.Header.Get("X-Envforge") != "1" {
		return reject("missing X-Envforge header")
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return reject("cross-site request")
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || !isLocalHost(u.Host) {
			return reject("cross-origin request")
		}
	}
	return true
}

func isLocalHost(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	switch strings.Trim(h, "[]") {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// actionable returns the environment's record if the UI may change it.
func (s *Server) actionable(env string) (state.Environment, error) {
	if env == platform.Name || platform.IsAgentEnv(env) {
		return state.Environment{}, fmt.Errorf("%q is managed with `envforge platform` and `envforge host`", env)
	}
	rec, ok, err := s.State.Get(env)
	if err != nil {
		return rec, err
	}
	if !ok || rec.SpecPath == "" {
		return rec, fmt.Errorf("unknown environment %q (start it once with envforge up)", env)
	}
	return rec, nil
}

func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	env := r.PathValue("env")
	rec, err := s.actionable(env)
	if err != nil {
		httpError(w, err)
		return
	}
	var req ActionRequest
	if err := decode(r, &req); err != nil {
		httpStatus(w, http.StatusBadRequest, fmt.Errorf("bad request: %w", err))
		return
	}
	title, cmds, err := s.commands(env, rec, req)
	if err != nil {
		httpStatus(w, http.StatusBadRequest, err)
		return
	}
	j, err := s.jobs.start(env, title, s.Runner, cmds)
	if err != nil {
		httpStatus(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, j.snapshot())
}

// commands turns a request into envforge commands, checking every value.
func (s *Server) commands(env string, rec state.Environment, req ActionRequest) (string, [][]string, error) {
	nodes := map[string]bool{}
	for _, n := range rec.Nodes {
		name, _, _ := strings.Cut(n, "@")
		nodes[name] = true
	}
	node := func(n string) error {
		if !nameRe.MatchString(n) || !nodes[n] {
			return fmt.Errorf("%q is not a node of %s", n, env)
		}
		return nil
	}
	up := []string{"up", "-f", rec.SpecPath}
	down := []string{"down", "--env", env}

	switch req.Action {
	case "up":
		return "up", [][]string{up}, nil
	case "down":
		if req.Volumes {
			return "down, deleting volumes", [][]string{append(down, "--volumes")}, nil
		}
		return "down", [][]string{down}, nil
	case "restart":
		return "restart (down, then up)", [][]string{down, up}, nil
	case "heal":
		args := []string{"chaos", "heal", "--env", env}
		if req.Node != "" {
			if err := node(req.Node); err != nil {
				return "", nil, err
			}
			return "heal " + req.Node, [][]string{append(args, "--", req.Node)}, nil
		}
		return "heal every fault", [][]string{args}, nil
	case "experiment":
		list, err := experiments(rec.SpecPath)
		if err != nil {
			return "", nil, err
		}
		for _, e := range list {
			if e.File == req.File {
				return "experiment " + e.Name, [][]string{{"experiment", "run", "--env", env, "--", filepath.Join(filepath.Dir(rec.SpecPath), e.File)}}, nil
			}
		}
		return "", nil, fmt.Errorf("unknown experiment %q", req.File)
	case "chaos":
		return chaosCommand(env, req, node)
	}
	return "", nil, fmt.Errorf("unknown action %q", req.Action)
}

func chaosCommand(env string, req ActionRequest, node func(string) error) (string, [][]string, error) {
	if err := node(req.Node); err != nil {
		return "", nil, err
	}
	args := []string{"chaos", req.Kind, "--env", env}
	if req.Duration != "" && req.Kind != "restart" {
		if d, err := time.ParseDuration(req.Duration); err != nil || d < 0 {
			return "", nil, fmt.Errorf("duration %q: use e.g. 30s, 5m, or 0 (until healed)", req.Duration)
		}
		args = append(args, "--duration", req.Duration)
	}
	pos := []string{req.Node}
	title := req.Kind + " " + req.Node
	switch req.Kind {
	case "pause", "kill", "restart":
	case "latency":
		if d, err := time.ParseDuration(req.Value); err != nil || d <= 0 {
			return "", nil, fmt.Errorf("delay %q: use e.g. 200ms", req.Value)
		}
		if req.Jitter != "" {
			if _, err := time.ParseDuration(req.Jitter); err != nil {
				return "", nil, fmt.Errorf("jitter %q: use e.g. 20ms", req.Jitter)
			}
			args = append(args, "--jitter", req.Jitter)
		}
		pos = append(pos, req.Value)
		title += " +" + req.Value
	case "loss":
		p, err := strconv.ParseFloat(strings.TrimSuffix(req.Value, "%"), 64)
		if err != nil || p <= 0 || p > 100 {
			return "", nil, fmt.Errorf("loss %q: use a percentage between 0 and 100", req.Value)
		}
		pos = append(pos, strconv.FormatFloat(p, 'f', -1, 64))
		title += fmt.Sprintf(" %g%%", p)
	case "stress":
		if req.CPU < 0 || req.CPU > 64 {
			return "", nil, fmt.Errorf("cpu workers %d: use 0 to 64", req.CPU)
		}
		if req.CPU > 0 {
			args = append(args, "--cpu", strconv.Itoa(req.CPU))
		}
		if req.Memory != "" {
			if _, err := spec.ParseMemory(req.Memory); err != nil {
				return "", nil, fmt.Errorf("memory %q: %w", req.Memory, err)
			}
			args = append(args, "--memory", req.Memory)
		}
		if req.Neighbor {
			args = append(args, "--neighbor")
		}
	case "partition":
		for _, o := range req.Others {
			if err := node(o); err != nil {
				return "", nil, err
			}
			if o == req.Node {
				return "", nil, fmt.Errorf("%s can't be on both sides", o)
			}
		}
		if len(req.Others) > 0 {
			pos = append(pos, strings.Join(req.Others, ","))
			title += " from " + strings.Join(req.Others, ",")
		}
	default:
		return "", nil, fmt.Errorf("unknown fault %q", req.Kind)
	}
	return title, [][]string{append(append(args, "--"), pos...)}, nil
}

// experiments lists the experiment files in the spec's experiments/ directory.
func experiments(specPath string) ([]ExperimentFile, error) {
	dir := filepath.Join(filepath.Dir(specPath), "experiments")
	var out []ExperimentFile
	for _, pattern := range []string{"*.yaml", "*.yml"} {
		files, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			e, err := experiment.Load(f)
			if err != nil {
				continue // not an experiment, or broken: `experiment validate` reports it
			}
			out = append(out, ExperimentFile{File: filepath.ToSlash(filepath.Join("experiments", filepath.Base(f))), Name: e.Name, Description: e.Description})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].File < out[b].File })
	return out, nil
}

func (s *Server) getSpec(w http.ResponseWriter, r *http.Request) {
	rec, err := s.actionable(r.PathValue("env"))
	if err != nil {
		httpError(w, err)
		return
	}
	data, err := os.ReadFile(rec.SpecPath)
	if err != nil {
		httpError(w, err)
		return
	}
	list, _ := experiments(rec.SpecPath)
	if list == nil {
		list = []ExperimentFile{}
	}
	writeJSON(w, SpecFile{Path: rec.SpecPath, Content: string(data), Experiments: list})
}

type specBody struct {
	Content string `json:"content"`
}

type checkResult struct {
	OK    bool      `json:"ok"`
	Info  *SpecInfo `json:"info,omitempty"`
	Error string    `json:"error,omitempty"`
}

// check validates edited content; it's a POST because the content is the input.
func (s *Server) checkSpec(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	env := r.PathValue("env")
	rec, err := s.actionable(env)
	if err != nil {
		httpError(w, err)
		return
	}
	var b specBody
	if err := decode(r, &b); err != nil {
		httpStatus(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, s.check(env, rec.SpecPath, b.Content))
}

func (s *Server) check(env, path, content string) checkResult {
	info, err := s.Runner.Validate(path, []byte(content))
	if err == nil && info.Name != env {
		err = fmt.Errorf("the name changed from %q to %q: that would be a new environment; copy the file and run envforge up on it instead", env, info.Name)
	}
	if err != nil {
		return checkResult{Error: strings.TrimPrefix(err.Error(), path+": ")}
	}
	return checkResult{OK: true, Info: &info}
}

// saveSpec writes edited content to the spec file, only if it is valid.
func (s *Server) saveSpec(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	env := r.PathValue("env")
	rec, err := s.actionable(env)
	if err != nil {
		httpError(w, err)
		return
	}
	var b specBody
	if err := decode(r, &b); err != nil {
		httpStatus(w, http.StatusBadRequest, err)
		return
	}
	if res := s.check(env, rec.SpecPath, b.Content); !res.OK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(res)
		return
	}
	if err := writeAtomic(rec.SpecPath, []byte(b.Content)); err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, map[string]bool{"saved": true})
}

// writeAtomic replaces a file without ever leaving it half-written.
func writeAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".envforge-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// jobOutput streams a job's output (SSE), then a "done" event with the job.
func (s *Server) jobOutput(w http.ResponseWriter, r *http.Request) {
	j := s.jobs.get(r.PathValue("id"))
	if j == nil {
		httpStatus(w, http.StatusNotFound, errors.New("unknown job"))
		return
	}
	flusher, ok := sseStart(w)
	if !ok {
		return
	}
	offset := 0
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		chunk, ended := j.output(offset)
		if len(chunk) > 0 {
			offset += len(chunk)
			fmt.Fprintf(w, "data: %s\n\n", jsonString(string(chunk)))
		}
		if ended {
			data, _ := json.Marshal(j.snapshot())
			fmt.Fprintf(w, "event: done\ndata: %s\n\n", data)
			flusher.Flush()
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !guard(w, r) {
		return
	}
	j := s.jobs.get(r.PathValue("id"))
	if j == nil {
		httpStatus(w, http.StatusNotFound, errors.New("unknown job"))
		return
	}
	j.cancel()
	writeJSON(w, j.snapshot())
}

func httpStatus(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
