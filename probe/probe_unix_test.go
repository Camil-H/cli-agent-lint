//go:build !windows

package probe

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "target.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestProber(t *testing.T, script string) *Prober {
	t.Helper()
	p, err := New(writeScript(t, script), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// A target that backgrounds a long-running child which inherits stdout/stderr
// must still time out promptly, with TimedOut set and no error.
func TestRun_TimeoutWithBackgroundChild(t *testing.T) {
	tests := []struct {
		name   string
		script string
	}{
		{"sleep and wait", "sleep 8 &\nwait\n"},
		{"sleep in foreground after child", "sleep 8 &\nsleep 8\n"},
		{"subshell child writing", "(while :; do echo tick; sleep 1; done) &\nwait\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestProber(t, tt.script)
			timeout := 500 * time.Millisecond

			start := time.Now()
			res, err := p.Run(context.Background(), Opts{Timeout: timeout})
			elapsed := time.Since(start)

			if err != nil {
				t.Fatalf("Run returned error: %v", err)
			}
			if !res.TimedOut {
				t.Errorf("TimedOut = false, want true")
			}
			if limit := timeout + waitDelay + 2*time.Second; elapsed > limit {
				t.Errorf("Run took %v, want < %v", elapsed, limit)
			}
		})
	}
}

// A target that exits on its own but leaves a background child holding the
// pipes must return after WaitDelay with its real exit code, not an error.
func TestRun_ExitWithBackgroundChildHoldingPipes(t *testing.T) {
	p := newTestProber(t, "echo hello\nsleep 8 &\nexit 3\n")

	start := time.Now()
	res, err := p.Run(context.Background(), Opts{Timeout: 5 * time.Second})
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if res.TimedOut {
		t.Errorf("TimedOut = true, want false")
	}
	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", res.ExitCode)
	}
	if got := res.StdoutStr(); got != "hello" {
		t.Errorf("Stdout = %q, want %q", got, "hello")
	}
	if limit := waitDelay + 2*time.Second; elapsed > limit {
		t.Errorf("Run took %v, want < %v", elapsed, limit)
	}
}

func TestRun_NormalExit(t *testing.T) {
	p := newTestProber(t, "echo out\necho err >&2\nexit 2\n")
	res, err := p.Run(context.Background(), Opts{})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if res.TimedOut || res.ExitCode != 2 || res.StdoutStr() != "out" || res.StderrStr() != "err" {
		t.Errorf("unexpected result: %+v", res)
	}
}

// killProcessGroup on a group that no longer exists must not error
// (ESRCH on Linux, EPERM on macOS).
func TestKillProcessGroup_GoneGroup(t *testing.T) {
	// Spawn and reap a process to get a PID whose group is certainly gone.
	proc, err := os.StartProcess("/bin/sh", []string{"sh", "-c", "exit 0"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proc.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := killProcessGroup(proc.Pid); err != nil {
		t.Errorf("killProcessGroup on gone group: %v", err)
	}
}
