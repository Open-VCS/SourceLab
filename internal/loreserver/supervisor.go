package loreserver

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// State is the observable lifecycle state of the supervised Lore process.
type State string

const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateReady    State = "ready"
	StateStopping State = "stopping"
	StateFailed   State = "failed"
)

// ExitInfo records how the child process ended.
type ExitInfo struct {
	PID int
	At  time.Time
	Err error
}

// Status is a point-in-time snapshot intended for diagnostics and readiness
// aggregation. The zero value is never returned; use Supervisor.Status.
type Status struct {
	State      State
	Version    string
	PID        int
	StartedAt  time.Time
	ConfigPath string
	Ready      bool
	LastExit   *ExitInfo
	LastError  error
}

// ReadinessTarget describes the official endpoints a caller-supplied
// authenticated probe may use. SourceLab authentication is outer-package code,
// so this package exposes the seam rather than implementing the check.
type ReadinessTarget struct {
	GRPCAddress string
	QUICAddress string
	HealthURL   string
	Public      bool
	// GRPCUseTLS reports that the public gRPC listener presents TLS. Probes
	// must verify the certificate; they never skip verification.
	GRPCUseTLS bool
	// GRPCServerName is the name to validate. It is the advertised public host,
	// which the generated certificate includes alongside the loopback names.
	GRPCServerName string
	// GRPCRootCAFile is the trust anchor for the generated CA (or the
	// operator-supplied chain). Empty uses the system roots.
	GRPCRootCAFile string
}

// ReadinessProbe performs an authenticated readiness check against Lore.
// The unauthenticated HTTP health endpoint is necessary but not sufficient:
// implementations should prove the same path native clients use, with a
// SourceLab-issued token, still authorizes.
type ReadinessProbe interface {
	Ready(ctx context.Context, target ReadinessTarget) error
}

// ReadinessProbeFunc adapts a function to ReadinessProbe.
type ReadinessProbeFunc func(ctx context.Context, target ReadinessTarget) error

// Ready implements ReadinessProbe.
func (f ReadinessProbeFunc) Ready(ctx context.Context, target ReadinessTarget) error {
	return f(ctx, target)
}

// Supervisor owns exactly one stock loreserver child process at a time.
//
// Lifecycle contract for the application main:
//
//  1. Start (or NewFromEnv plus Start) before serving native Lore traffic.
//  2. Use GRPCAddress/QUICAddress for in-process clients and advertise the
//     configured public hostname to native clients.
//  3. On shutdown, call Stop before closing SourceLab authentication or the
//     database. Lore flushes its stores during that grace window and may still
//     verify tokens while it drains. Stop never closes those dependencies.
//  4. Any unexpected child exit closes Done and makes Ready fail immediately.
//     The caller must fail readiness closed rather than restarting silently.
type Supervisor struct {
	cfg Config

	mu           sync.Mutex
	cmd          *exec.Cmd
	done         chan struct{}
	state        State
	version      string
	startedAt    time.Time
	pid          int
	expectedStop bool
	exitErr      error
	lastExit     *ExitInfo
	runConfigDir string
	logs         logRing
}

// New validates cfg, applies defaults, and returns a stopped supervisor.
func New(cfg Config) (*Supervisor, error) {
	normalized, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	return &Supervisor{cfg: normalized, state: StateStopped}, nil
}

// NewFromEnv validates and returns a supervisor configured from the
// SourceLab environment.
func NewFromEnv() (*Supervisor, error) {
	return New(ConfigFromEnv())
}

// Config returns the normalized configuration.
func (s *Supervisor) Config() Config { return s.cfg }

// ShutdownTimeout is the coordinated grace budget Stop will use: the
// upstream connection drain, runtime shutdown, and a safety margin.
func (s *Supervisor) ShutdownTimeout() time.Duration { return s.cfg.StopGrace }

// Target returns the endpoints used by readiness probes and clients.
func (s *Supervisor) Target() ReadinessTarget {
	tlsActive := s.cfg.TLS.Enabled && s.cfg.TLS.CertFile != ""
	return ReadinessTarget{
		GRPCAddress:    s.cfg.GRPCAddress(),
		QUICAddress:    s.cfg.QUICAddress(),
		HealthURL:      s.cfg.HealthURL(),
		Public:         s.cfg.Public(),
		GRPCUseTLS:     tlsActive,
		GRPCServerName: s.cfg.TLS.ServerName,
		GRPCRootCAFile: s.cfg.TLS.RootCAFile,
	}
}

// GRPCAddress returns the local gRPC dial address.
func (s *Supervisor) GRPCAddress() string { return s.cfg.GRPCAddress() }

// QUICAddress returns the local QUIC dial address.
func (s *Supervisor) QUICAddress() string { return s.cfg.QUICAddress() }

// TLSConfigured reports whether the configuration requests TLS on the public
// listeners. It is valid before Start, so callers can choose the advertised
// remote scheme while building routes.
func (s *Supervisor) TLSConfigured() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.TLS.Enabled
}

// TLSEnabled reports whether the running child actually presents TLS.
func (s *Supervisor) TLSEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.TLS.Enabled && s.cfg.TLS.CertFile != ""
}

// GeneratedTLSRootCA returns the generated CA certificate path, or "" when the
// certificate was supplied by the operator or TLS is off. The Lore CLI child
// must trust this CA for SourceLab's in-process repository operations.
func (s *Supervisor) GeneratedTLSRootCA() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.TLS.Generated {
		return ""
	}
	return s.cfg.TLS.RootCAFile
}

// Start launches the stock child, waits for readiness, and reports failure
// closed. It never rewrites or patches the Lore binary.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	switch s.state {
	case StateStarting, StateReady, StateStopping:
		s.mu.Unlock()
		return ErrAlreadyRunning
	}
	done := make(chan struct{})
	s.done = done
	s.state = StateStarting
	s.version = ""
	s.startedAt = time.Now().UTC()
	s.expectedStop = false
	s.exitErr = nil
	s.lastExit = nil
	s.runConfigDir = ""
	s.mu.Unlock()

	fail := func(err error) error {
		s.mu.Lock()
		if s.state == StateStarting {
			s.state = StateFailed
		}
		s.exitErr = err
		if done != nil {
			close(done)
			done = nil
		}
		dir := s.runConfigDir
		s.runConfigDir = ""
		s.mu.Unlock()
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return err
	}

	binary, err := resolveBinary(s.cfg.Binary)
	if err != nil {
		return fail(err)
	}
	version, err := detectVersion(ctx, binary, s.cfg.ExpectedVersion)
	if err != nil {
		return fail(err)
	}

	if err := checkManagedStoreTarget(s.cfg); err != nil {
		return fail(err)
	}
	configDir, err := prepareDirectories(s.cfg)
	if err != nil {
		return fail(err)
	}
	s.mu.Lock()
	s.runConfigDir = configDir
	s.mu.Unlock()
	preparedTLS, err := ensureTransportCertificates(s.cfg)
	if err != nil {
		return fail(err)
	}
	s.mu.Lock()
	s.cfg.TLS = preparedTLS
	prepared := s.cfg
	onTransportTLS := s.cfg.OnTransportTLS
	s.mu.Unlock()
	if onTransportTLS != nil && preparedTLS.RootCAFile != "" {
		onTransportTLS(preparedTLS.RootCAFile, preparedTLS.Generated)
	}
	if preparedTLS.Fingerprint != "" {
		s.logf("transport TLS certificate %s sha256=%s", preparedTLS.CertFile, preparedTLS.Fingerprint)
	}
	if err := writeConfig(configDir, prepared); err != nil {
		return fail(err)
	}

	cmd := exec.Command(binary, "--config", configDir, "--env", s.cfg.Environment)
	cmd.Dir = s.cfg.DataRoot
	cmd.Env = append(managedEnvironment(os.Environ()), s.cfg.AuthEnvironment...)
	configureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(fmt.Errorf("loreserver: stdout pipe: %w", err))
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fail(fmt.Errorf("loreserver: stderr pipe: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return fail(fmt.Errorf("loreserver: start %s: %w", binary, err))
	}

	s.mu.Lock()
	s.cmd = cmd
	s.pid = cmd.Process.Pid
	s.version = version
	s.mu.Unlock()

	var readers sync.WaitGroup
	readers.Add(2)
	go s.consume(&readers, stdout)
	go s.consume(&readers, stderr)
	go s.waitForExit(cmd, done, &readers)

	waitCtx, cancel := context.WithTimeout(ctx, s.cfg.StartTimeout)
	defer cancel()
	if err := s.WaitReady(waitCtx); err != nil {
		_ = s.Stop(context.Background())
		s.mu.Lock()
		s.state = StateFailed
		s.exitErr = fmt.Errorf("loreserver: startup readiness: %w", err)
		s.mu.Unlock()
		return s.exitErr
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateStarting || s.cmd != cmd {
		if s.exitErr != nil {
			return s.exitErr
		}
		return fmt.Errorf("loreserver: exited during startup")
	}
	s.state = StateReady
	return nil
}

// Stop asks Lore to drain and flush, waits once for the single wait goroutine,
// and force-kills only if the coordinated grace budget is exceeded. Call it
// before closing authentication or the database; Lore may need both while it
// drains. A context deadline shorter than ShutdownTimeout shortens the drain.
func (s *Supervisor) Stop(ctx context.Context) error {
	s.mu.Lock()
	cmd := s.cmd
	done := s.done
	dir := s.runConfigDir
	if cmd == nil || done == nil {
		if s.state != StateFailed {
			s.state = StateStopped
		}
		s.runConfigDir = ""
		s.mu.Unlock()
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return nil
	}
	s.expectedStop = true
	s.state = StateStopping
	s.mu.Unlock()

	if err := terminateProcess(cmd.Process, false); err != nil && !errors.Is(err, os.ErrProcessDone) {
		s.logf("graceful signal failed: %v", err)
	}

	timer := time.NewTimer(s.cfg.StopGrace)
	defer timer.Stop()
	var stopErr error
	select {
	case <-done:
	case <-ctx.Done():
		_ = terminateProcess(cmd.Process, true)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			stopErr = fmt.Errorf("%w: child did not exit after SIGKILL", ErrShutdownTimeout)
		}
		if stopErr == nil {
			stopErr = ctx.Err()
		}
	case <-timer.C:
		_ = terminateProcess(cmd.Process, true)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			stopErr = fmt.Errorf("%w: child did not exit after SIGKILL", ErrShutdownTimeout)
		}
		if stopErr == nil {
			stopErr = ErrShutdownTimeout
		}
	}

	s.mu.Lock()
	if s.state == StateStopping {
		s.state = StateStopped
	}
	s.exitErr = nil
	dir = s.runConfigDir
	s.runConfigDir = ""
	s.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	return stopErr
}

// Done is closed when the current child exits, for any reason. It is nil when
// Start has not yet been called.
func (s *Supervisor) Done() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

// Err returns the failure that ended the current run unexpectedly. A normal
// Stop clears it.
func (s *Supervisor) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitErr
}

// Status snapshots lifecycle state and diagnostics.
func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		State:      s.state,
		Version:    s.version,
		PID:        s.pid,
		StartedAt:  s.startedAt,
		ConfigPath: s.runConfigDir,
		Ready:      s.state == StateReady,
		LastExit:   s.lastExit,
		LastError:  s.exitErr,
	}
}

// Ready verifies the official unauthenticated health endpoint and then, when
// configured, the authenticated probe. It fails immediately after an
// unexpected exit even if the socket has not been reaped yet.
func (s *Supervisor) Ready(ctx context.Context) error {
	s.mu.Lock()
	state := s.state
	cmd := s.cmd
	done := s.done
	exitErr := s.exitErr
	s.mu.Unlock()

	if cmd == nil || done == nil {
		return ErrNotRunning
	}
	select {
	case <-done:
		if exitErr != nil {
			return fmt.Errorf("loreserver: child exited: %w", exitErr)
		}
		return fmt.Errorf("loreserver: child exited")
	default:
	}
	if state != StateStarting && state != StateReady {
		return fmt.Errorf("loreserver: not ready (state %s)", state)
	}
	if err := probeHealth(ctx, s.cfg.HealthURL()); err != nil {
		return err
	}
	if s.cfg.ReadinessProbe == nil {
		if s.cfg.Public() {
			return fmt.Errorf("%w: authenticated readiness probe is required for public endpoints", ErrPublicAuthRequired)
		}
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, s.cfg.ProbeTimeout)
	defer cancel()
	if err := s.cfg.ReadinessProbe.Ready(probeCtx, s.Target()); err != nil {
		return fmt.Errorf("loreserver: authenticated readiness: %w", err)
	}
	return nil
}

// WaitReady polls Ready until it succeeds, the child exits, or ctx ends.
func (s *Supervisor) WaitReady(ctx context.Context) error {
	done := s.Done()
	var last error
	for {
		if err := s.Ready(ctx); err == nil {
			return nil
		} else {
			last = err
		}
		timer := time.NewTimer(s.cfg.RefreshInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("loreserver: readiness timeout: %w (last probe: %v)", ctx.Err(), last)
		case <-done:
			timer.Stop()
			if err := s.Err(); err != nil {
				return fmt.Errorf("loreserver: exited before ready: %w", err)
			}
			return fmt.Errorf("loreserver: exited before ready")
		case <-timer.C:
		}
	}
}

func (s *Supervisor) waitForExit(cmd *exec.Cmd, done chan struct{}, readers *sync.WaitGroup) {
	err := cmd.Wait()
	readers.Wait()
	now := time.Now().UTC()

	s.mu.Lock()
	if s.cmd == cmd {
		s.cmd = nil
		s.pid = 0
	}
	exit := &ExitInfo{PID: cmd.Process.Pid, At: now, Err: err}
	s.lastExit = exit
	expected := s.expectedStop
	if expected {
		if s.state == StateStopping {
			s.state = StateStopped
		}
		s.exitErr = nil
	} else {
		if err == nil {
			err = errors.New("exited with status 0")
		}
		s.state = StateFailed
		s.exitErr = fmt.Errorf("loreserver: unexpected child termination: %w", err)
	}
	close(done)
	s.mu.Unlock()

	if !expected {
		s.logf("unexpected child termination: %v", err)
	}
}

func (s *Supervisor) consume(readers *sync.WaitGroup, r io.Reader) {
	defer readers.Done()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		s.forward(scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		s.record("log stream error: " + err.Error())
	}
}

// forward passes one child log line through unless it is the known upstream
// ObservableGauge diagnostic and no OTLP exporter is configured. Every other
// line is written unchanged and in order; RUST_LOG filtering is still applied
// by the child, and SourceLab never overrides or duplicates it.
func (s *Supervisor) forward(line string) {
	if !s.cfg.OTLP.Configured() && isLoreTelemetryDiagnostic(line) {
		return
	}
	s.record(line)
}

func (s *Supervisor) record(line string) {
	s.mu.Lock()
	s.logs.add(line)
	writer := s.cfg.LogWriter
	prefix := s.cfg.LogPrefix
	s.mu.Unlock()
	if writer != nil {
		_, _ = io.WriteString(writer, prefix+line+"\n")
	}
}

func (s *Supervisor) logf(format string, args ...any) {
	s.record(fmt.Sprintf(format, args...))
}

func managedEnvironment(environment []string) []string {
	managed := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		// Keep operator logging/runtime hints, but never let inherited Lore
		// overrides silently replace the generated fail-closed configuration.
		if strings.HasPrefix(name, "LORE__") || strings.HasPrefix(name, "AWS_ENDPOINT_URL") ||
			name == "LORE_CONFIG_PATH" ||
			name == "LORE_ENV" ||
			name == "LORE_UDS_SOCKET" {
			continue
		}
		managed = append(managed, entry)
	}
	return managed
}

func resolveBinary(binary string) (string, error) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", fmt.Errorf("loreserver: resolve binary %q: %w", binary, err)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("loreserver: resolve binary path: %w", err)
	}
	return absolute, nil
}

func detectVersion(ctx context.Context, binary, expected string) (string, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(checkCtx, binary, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("loreserver: read version: %w", err)
	}
	version, err := parseVersion(string(out))
	if err != nil {
		return "", err
	}
	if expected != "" && version != expected {
		return "", fmt.Errorf("loreserver: version %s found, expected %s", version, expected)
	}
	return version, nil
}

func parseVersion(output string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(output))
	if len(fields) < 2 || fields[0] != "loreserver" {
		return "", fmt.Errorf("loreserver: unexpected --version output %q", strings.TrimSpace(output))
	}
	return fields[1], nil
}

func probeHealth(ctx context.Context, endpoint string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("loreserver: health request: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("loreserver: health check: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64*1024))
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("loreserver: health check returned %s", response.Status)
	}
	return nil
}
