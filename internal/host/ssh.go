package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// Connection is a Docker client for a remote host, with the ssh target that worked.
type Connection struct {
	*client.Client
	Target string // e.g. "pi@192.168.1.60"
	// Address is the network address of that target (e.g. "192.168.1.60" or
	// "raspberrypi.local"): where the host's published ports can be reached.
	Address string
}

// SSHArgs returns the ssh command line that runs `docker system dial-stdio` on
// the target: the same mechanism the Docker CLI uses for ssh:// hosts. The
// remote end needs only sshd and the docker CLI, no envforge agent (ADR-0008).
func SSHArgs(t Target, identityFile string) []string {
	return append(sshOptions(t, identityFile), "-T", t.User+"@"+t.Address, "--", "docker", "system", "dial-stdio")
}

// sshOptions are the options shared by every ssh invocation of envforge.
func sshOptions(t Target, identityFile string) []string {
	args := []string{
		"-o", "BatchMode=yes", // never prompt: fail instead
		"-o", "ConnectTimeout=5",
		"-o", "StrictHostKeyChecking=accept-new", // trust a new host on first use, refuse a changed key
		"-o", "ServerAliveInterval=15",
	}
	if t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(t.Port))
	}
	if identityFile != "" {
		args = append(args, "-i", identityFile)
	}
	return args
}

// ConnectRemote returns a Docker client for the host, trying its ssh targets
// in order and keeping the first one whose Docker daemon answers.
func ConnectRemote(ctx context.Context, h Host) (*Connection, error) {
	if _, err := exec.LookPath("ssh"); err != nil {
		return nil, errors.New("the ssh client is not installed (on Windows: Settings > Optional features > OpenSSH Client)")
	}
	var errs []error
	for _, raw := range h.SSH {
		t, err := ParseTarget(raw)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// A dead address costs seconds in ssh (Windows retries refused connections, and the
		// Docker client pings twice), so probe the port once before going through ssh.
		if err := probe(ctx, t); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", raw, err))
			continue
		}
		args := SSHArgs(t, h.IdentityFile)
		c, err := client.New(
			client.WithHost("http://docker.envforge"), // not used for dialing; must be a valid URL
			client.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) { return dialSSH(ctx, args) }),
			client.WithAPIVersionNegotiation(),
		)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", raw, err))
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err = c.Ping(pctx, client.PingOptions{})
		cancel()
		if err != nil {
			_ = c.Close()
			errs = append(errs, fmt.Errorf("%s: %w", raw, err))
			continue
		}
		return &Connection{Client: c, Target: raw, Address: t.Address}, nil
	}
	return nil, fmt.Errorf("host %s is not reachable: %w", h.Name, errors.Join(errs...))
}

// probe checks that the target's ssh port accepts TCP connections. Addresses
// that don't resolve are left to ssh: they may be aliases from ~/.ssh/config.
func probe(ctx context.Context, t Target) error {
	port := t.Port
	if port == 0 {
		port = 22
	}
	if _, err := net.DefaultResolver.LookupHost(ctx, t.Address); err != nil {
		return nil
	}
	d := net.Dialer{Timeout: 2 * time.Second} // plenty on a LAN, also over Wi-Fi
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(t.Address, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("port %d not reachable: %w", port, err)
	}
	return conn.Close()
}

// dialSSH starts ssh and uses its stdin/stdout as the connection to the remote Docker API.
func dialSSH(_ context.Context, args []string) (net.Conn, error) {
	cmd := exec.Command("ssh", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &tailBuffer{max: 4096}
	cmd.Stderr = stderr
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ssh: %w", err)
	}
	return &cmdConn{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr}, nil
}

// cmdConn is a net.Conn over a subprocess's stdin and stdout.
type cmdConn struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *tailBuffer
	once   sync.Once
}

func (c *cmdConn) Read(p []byte) (int, error) {
	n, err := c.stdout.Read(p)
	if err == io.EOF && n == 0 {
		if msg := strings.TrimSpace(c.stderr.String()); msg != "" {
			return 0, fmt.Errorf("ssh: %s", lastLine(msg))
		}
	}
	return n, err
}

func (c *cmdConn) Write(p []byte) (int, error) { return c.stdin.Write(p) }

func (c *cmdConn) Close() error {
	c.once.Do(func() {
		_ = c.stdin.Close()
		done := make(chan struct{})
		go func() { _ = c.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = c.cmd.Process.Kill()
			<-done
		}
	})
	return nil
}

func (c *cmdConn) LocalAddr() net.Addr              { return dummyAddr{} }
func (c *cmdConn) RemoteAddr() net.Addr             { return dummyAddr{} }
func (c *cmdConn) SetDeadline(time.Time) error      { return nil }
func (c *cmdConn) SetReadDeadline(time.Time) error  { return nil }
func (c *cmdConn) SetWriteDeadline(time.Time) error { return nil }

type dummyAddr struct{}

func (dummyAddr) Network() string { return "ssh" }
func (dummyAddr) String() string  { return "ssh" }

// tailBuffer keeps the last max bytes written (ssh's error messages).
type tailBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if over := b.buf.Len() - b.max; over > 0 {
		b.buf.Next(over)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// ExecArgs returns ssh arguments that run a command on the target, with a
// terminal when tty is set (for interactive `envforge exec`).
func ExecArgs(t Target, identityFile string, tty bool, remoteCmd []string) []string {
	args := sshOptions(t, identityFile)
	if tty {
		args = append(args, "-t")
	} else {
		args = append(args, "-T")
	}
	// ssh joins the remote command into one string that the remote shell parses
	// again: quote every argument, or spaces and $VARS would be split and expanded.
	quoted := make([]string, len(remoteCmd))
	for i, a := range remoteCmd {
		quoted[i] = shellQuote(a)
	}
	return append(args, t.User+"@"+t.Address, "--", strings.Join(quoted, " "))
}

// shellQuote quotes s for a POSIX shell: 'it'\''s' for it's.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:@,+") == "" {
		return s // nothing the shell would interpret
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
