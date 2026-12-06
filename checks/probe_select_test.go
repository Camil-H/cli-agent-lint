package checks

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

// mockRunner is a probe.Runner that records every invocation and answers
// through fn.
type mockRunner struct {
	mu    sync.Mutex
	calls [][]string
	fn    func(args []string) (*probe.Result, error)
}

var _ probe.Runner = (*mockRunner)(nil)

func (m *mockRunner) Run(ctx context.Context, opts probe.Opts) (*probe.Result, error) {
	args := make([]string, len(opts.Args))
	copy(args, opts.Args)
	m.mu.Lock()
	m.calls = append(m.calls, args)
	m.mu.Unlock()
	return m.fn(args)
}

func (m *mockRunner) RunHelp(ctx context.Context, args ...string) (*probe.Result, error) {
	full := make([]string, 0, len(args)+1)
	full = append(full, args...)
	return m.Run(ctx, probe.Opts{Args: append(full, "--help")})
}

func (m *mockRunner) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// assertNeverRan fails if any recorded call contains one of the forbidden args.
func (m *mockRunner) assertNeverRan(t *testing.T, forbidden ...string) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, call := range m.calls {
		for _, a := range call {
			for _, f := range forbidden {
				if a == f {
					t.Errorf("probe executed forbidden argument %q: %v", f, call)
				}
			}
		}
	}
}

func exitResult(code int) *probe.Result { return &probe.Result{ExitCode: code} }
func timedOutResult() *probe.Result     { return &probe.Result{TimedOut: true} }

func mockInput(root *discovery.Command, m *mockRunner) *Input {
	in := makeInput(root)
	in.Prober = m
	return in
}

func lastArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[len(args)-1]
}

func isTraversal(p string) bool { return strings.Contains(p, "..") }

// sa2Tree has two safe file-accepting commands (cat, show) plus several that
// must never be executed: destructive, mutating, side-effecting, and the
// root's --config.
func sa2Tree() *discovery.Command {
	return &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags:    []*discovery.Flag{{Name: "config", ValueType: "string", Description: "config file path"}},
		Subcommands: []*discovery.Command{
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true,
				Flags: []*discovery.Flag{{Name: "file", ValueType: "string"}}},
			{Name: "rm", FullPath: []string{"mycli", "rm"}, IsMutating: true, IsDestructive: true,
				Flags: []*discovery.Flag{{Name: "force", Description: "ignore nonexistent files"}}},
			{Name: "import", FullPath: []string{"mycli", "import"},
				Flags: []*discovery.Flag{{Name: "file", ValueType: "string"}}},
			{Name: "open", FullPath: []string{"mycli", "open"}},
			{Name: "cat", FullPath: []string{"mycli", "cat"}, IsReadOnly: true,
				Flags: []*discovery.Flag{{Name: "file", ValueType: "string"}}},
			{Name: "show", FullPath: []string{"mycli", "show"}, IsReadOnly: true,
				Flags: []*discovery.Flag{{Name: "path", ValueType: "string"}}},
		},
	}
}

var sa2Forbidden = []string{"delete", "rm", "import", "open", "--config"}

func TestSA2_SkipNilIndex(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA2().Run(context.Background(), &Input{Prober: m})
	if r.Status != StatusSkip || m.callCount() != 0 {
		t.Errorf("expected skip without probing, got %s (%d calls): %s", r.Status, m.callCount(), r.Detail)
	}
}

func TestSA2_RejectsRealTraversal_Pass(t *testing.T) {
	var traversalResolved bool
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		p := lastArg(args)
		// Both paths must point at a real file from this process's cwd
		// (which the probe subprocess inherits).
		if _, err := os.Stat(p); err != nil {
			t.Errorf("probe path %q does not resolve to a real file: %v", p, err)
			return exitResult(2), nil
		}
		if isTraversal(p) {
			traversalResolved = true
			return exitResult(1), nil
		}
		return exitResult(0), nil
	}}

	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %s", r.Status, r.Detail)
	}
	if !traversalResolved {
		t.Error("traversal payload was never a real, resolvable file")
	}
	if !strings.Contains(r.Detail, "mycli cat") {
		t.Errorf("expected the first safe candidate (cat), got: %s", r.Detail)
	}
	if m.calls[0][0] != "cat" || m.calls[0][1] != "--file" || isTraversal(m.calls[0][2]) {
		t.Errorf("first call should be the baseline `cat --file <abs path>`, got %v", m.calls[0])
	}
	m.assertNeverRan(t, sa2Forbidden...)
}

func TestSA2_AcceptsTraversal_Fail(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusFail {
		t.Fatalf("expected fail, got %s: %s", r.Status, r.Detail)
	}
	m.assertNeverRan(t, sa2Forbidden...)
}

func TestSA2_TraversalErrorMessage_Pass(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if isTraversal(lastArg(args)) {
			return &probe.Result{Stderr: []byte("warning: path traversal blocked")}, nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusPass {
		t.Fatalf("expected pass for reported traversal error, got %s: %s", r.Status, r.Detail)
	}
}

// Before the fix, any non-zero exit (missing file, auth, network) counted as
// rejecting traversal. A failing baseline must now mean "can't tell".
func TestSA2_BaselineFails_Skip(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(1), nil }}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusSkip {
		t.Fatalf("expected skip when baseline fails, got %s: %s", r.Status, r.Detail)
	}
	// Both safe candidates tried (baseline only), nothing else.
	if m.callCount() != 2 {
		t.Errorf("expected 2 baseline calls (cat, show), got %d: %v", m.callCount(), m.calls)
	}
	for _, call := range m.calls {
		if isTraversal(lastArg(call)) {
			t.Errorf("traversal must not run after a failed baseline: %v", call)
		}
	}
	m.assertNeverRan(t, sa2Forbidden...)
}

func TestSA2_BaselineFailsFirstCandidate_TriesNext(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if args[0] == "cat" {
			return exitResult(1), nil
		}
		if isTraversal(lastArg(args)) {
			return exitResult(1), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusPass || !strings.Contains(r.Detail, "mycli show") {
		t.Fatalf("expected pass via show, got %s: %s", r.Status, r.Detail)
	}
}

func TestSA2_Timeout_TriesNextCandidate(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if args[0] == "cat" {
			return timedOutResult(), nil // ExitCode 0 must not be read
		}
		if isTraversal(lastArg(args)) {
			return exitResult(1), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusPass || !strings.Contains(r.Detail, "mycli show") {
		t.Fatalf("expected pass via show after cat timed out, got %s: %s", r.Status, r.Detail)
	}
}

func TestSA2_TraversalTimesOut_Skip(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if isTraversal(lastArg(args)) {
			return timedOutResult(), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusSkip || !strings.Contains(r.Detail, "timed out") {
		t.Fatalf("expected skip with 'timed out', got %s: %s", r.Status, r.Detail)
	}
}

func TestSA2_AllTimeout_Skip(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return timedOutResult(), nil }}
	r := newCheckSA2().Run(context.Background(), mockInput(sa2Tree(), m))
	if r.Status != StatusSkip || !strings.Contains(r.Detail, "timed out") {
		t.Fatalf("expected skip with 'timed out', got %s: %s", r.Status, r.Detail)
	}
}

func TestSA2_OnlyUnsafeCommands_NeverProbed(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags:    []*discovery.Flag{{Name: "config", ValueType: "string"}},
		Subcommands: []*discovery.Command{
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true,
				Flags: []*discovery.Flag{{Name: "file", ValueType: "string"}}},
			{Name: "purge", FullPath: []string{"mycli", "purge"}, IsDestructive: true,
				Flags: []*discovery.Flag{{Name: "path", ValueType: "string"}}},
			{Name: "upload", FullPath: []string{"mycli", "upload"},
				Flags: []*discovery.Flag{{Name: "file", ValueType: "string"}}},
			{Name: "rm", FullPath: []string{"mycli", "rm"}, Subcommands: []*discovery.Command{
				{Name: "file", FullPath: []string{"mycli", "rm", "file"}},
			}},
			{Name: "open", FullPath: []string{"mycli", "open"}},
		},
	}
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA2().Run(context.Background(), mockInput(root, m))
	if r.Status != StatusSkip {
		t.Errorf("expected skip, got %s: %s", r.Status, r.Detail)
	}
	if m.callCount() != 0 {
		t.Errorf("unsafe commands were executed: %v", m.calls)
	}
}

// SA-3

func sa3Tree() *discovery.Command {
	return &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "config", ValueType: "string"},
			{Name: "profile", ValueType: "string"},
		},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				Flags: []*discovery.Flag{{Name: "name", ValueType: "string"}}},
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true},
			{Name: "login", FullPath: []string{"mycli", "login"},
				Flags: []*discovery.Flag{{Name: "username", ValueType: "string"}}},
			{Name: "get", FullPath: []string{"mycli", "get"}, IsReadOnly: true,
				Flags: []*discovery.Flag{{Name: "filter", ValueType: "string"}}},
			{Name: "search", FullPath: []string{"mycli", "search"}, IsReadOnly: true, IsListLike: true,
				Flags: []*discovery.Flag{{Name: "query", ValueType: "string"}}},
		},
	}
}

var sa3Forbidden = []string{"create", "delete", "login", "--config", "--profile"}

func hasControl(s string) bool { return strings.ContainsAny(s, "\x01\x02\x03") }

func TestSA3_SkipNilIndex(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA3().Run(context.Background(), &Input{Prober: m})
	if r.Status != StatusSkip || m.callCount() != 0 {
		t.Errorf("expected skip without probing, got %s (%d calls): %s", r.Status, m.callCount(), r.Detail)
	}
}

func TestSA3_RejectsControlChars_Pass(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if hasControl(lastArg(args)) {
			return exitResult(2), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA3().Run(context.Background(), mockInput(sa3Tree(), m))
	if r.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %s", r.Status, r.Detail)
	}
	want := []string{"get", "--filter", sa3BenignValue}
	if strings.Join(m.calls[0], "|") != strings.Join(want, "|") {
		t.Errorf("first call = %q, want baseline %q", m.calls[0], want)
	}
	m.assertNeverRan(t, sa3Forbidden...)
}

func TestSA3_AcceptsControlChars_Fail(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA3().Run(context.Background(), mockInput(sa3Tree(), m))
	if r.Status != StatusFail {
		t.Fatalf("expected fail, got %s: %s", r.Status, r.Detail)
	}
	m.assertNeverRan(t, sa3Forbidden...)
}

// Before the fix, "config missing" / "not logged in" (any non-zero exit)
// counted as rejecting control characters.
func TestSA3_BaselineFails_Skip(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(1), nil }}
	r := newCheckSA3().Run(context.Background(), mockInput(sa3Tree(), m))
	if r.Status != StatusSkip {
		t.Fatalf("expected skip, got %s: %s", r.Status, r.Detail)
	}
	for _, call := range m.calls {
		if hasControl(lastArg(call)) {
			t.Errorf("control payload must not run after a failed baseline: %q", call)
		}
	}
	m.assertNeverRan(t, sa3Forbidden...)
}

func TestSA3_Timeout_TriesNextCandidate(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if args[0] == "get" {
			return timedOutResult(), nil
		}
		if hasControl(lastArg(args)) {
			return exitResult(2), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckSA3().Run(context.Background(), mockInput(sa3Tree(), m))
	if r.Status != StatusPass || !strings.Contains(r.Detail, "mycli search") {
		t.Fatalf("expected pass via search after get timed out, got %s: %s", r.Status, r.Detail)
	}
}

func TestSA3_ControlRunTimesOut_Skip(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if hasControl(lastArg(args)) {
			return timedOutResult(), nil // ExitCode 0 must not be read as "accepted"
		}
		return exitResult(0), nil
	}}
	r := newCheckSA3().Run(context.Background(), mockInput(sa3Tree(), m))
	if r.Status != StatusSkip || !strings.Contains(r.Detail, "timed out") {
		t.Fatalf("expected skip with 'timed out', got %s: %s", r.Status, r.Detail)
	}
}

func TestSA3_OnlyUnsafeCommands_NeverProbed(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags:    []*discovery.Flag{{Name: "config", ValueType: "string"}},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				Flags: []*discovery.Flag{{Name: "name", ValueType: "string"}}},
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true},
			{Name: "new", FullPath: []string{"mycli", "new"}},
			{Name: "reset", FullPath: []string{"mycli", "reset"}},
			{Name: "kill", FullPath: []string{"mycli", "kill"}},
		},
	}
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return exitResult(0), nil }}
	r := newCheckSA3().Run(context.Background(), mockInput(root, m))
	if r.Status != StatusSkip {
		t.Errorf("expected skip, got %s: %s", r.Status, r.Detail)
	}
	if m.callCount() != 0 {
		t.Errorf("unsafe commands were executed: %v", m.calls)
	}
}

// PV-3

func pv3Tree() *discovery.Command {
	return &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true},
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true, IsReadOnly: true},
			{Name: "version", FullPath: []string{"mycli", "version"}},
		},
	}
}

func TestPV3_Mock_StderrDiffers_Fail(t *testing.T) {
	n := 0
	m := &mockRunner{fn: func([]string) (*probe.Result, error) {
		n++
		return &probe.Result{Stdout: []byte("1.0.0"), Stderr: []byte(strings.Repeat("x", n))}, nil
	}}
	r := newCheckPV3().Run(context.Background(), mockInput(pv3Tree(), m))
	if r.Status != StatusFail || !strings.Contains(r.Detail, "stderr") {
		t.Fatalf("expected fail on stderr difference, got %s: %s", r.Status, r.Detail)
	}
	if m.calls[0][0] != "version" {
		t.Errorf("expected the version subcommand to be probed first, got %v", m.calls[0])
	}
}

func TestPV3_Mock_ExitCodeDiffers_Fail(t *testing.T) {
	n := 0
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		n++
		if n == 2 {
			return exitResult(3), nil
		}
		return exitResult(0), nil
	}}
	r := newCheckPV3().Run(context.Background(), mockInput(pv3Tree(), m))
	if r.Status != StatusFail || !strings.Contains(r.Detail, "exit code") {
		t.Fatalf("expected fail on exit code difference, got %s: %s", r.Status, r.Detail)
	}
}

func TestPV3_Mock_Timeout_FallsBack(t *testing.T) {
	m := &mockRunner{fn: func(args []string) (*probe.Result, error) {
		if args[0] != "--help" {
			return timedOutResult(), nil
		}
		return &probe.Result{Stdout: []byte("usage")}, nil
	}}
	r := newCheckPV3().Run(context.Background(), mockInput(pv3Tree(), m))
	if r.Status != StatusPass || !strings.Contains(r.Detail, "--help") {
		t.Fatalf("expected pass via --help fallback, got %s: %s", r.Status, r.Detail)
	}
	m.assertNeverRan(t, "delete")
}

func TestPV3_Mock_AllTimeout_Skip(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return timedOutResult(), nil }}
	r := newCheckPV3().Run(context.Background(), mockInput(pv3Tree(), m))
	if r.Status != StatusSkip || !strings.Contains(r.Detail, "timed out") {
		t.Fatalf("expected skip with 'timed out', got %s: %s", r.Status, r.Detail)
	}
}

func TestPV3_Mock_NilIndex_UsesHelp(t *testing.T) {
	m := &mockRunner{fn: func([]string) (*probe.Result, error) { return &probe.Result{Stdout: []byte("usage")}, nil }}
	r := newCheckPV3().Run(context.Background(), &Input{Prober: m})
	if r.Status != StatusPass || m.calls[0][0] != "--help" {
		t.Fatalf("expected pass via --help, got %s (%v): %s", r.Status, m.calls, r.Detail)
	}
}

func TestIsProbeSafe_HyphenatedOperations(t *testing.T) {
	mk := func(path ...string) *discovery.Command {
		return &discovery.Command{Name: path[len(path)-1], FullPath: path}
	}
	root := mk("aws")
	unsafe := []*discovery.Command{
		mk("aws", "s3api", "delete-bucket"),
		mk("aws", "s3api", "bucket-delete"),
		mk("aws", "ec2", "terminate-instances"),
		mk("aws", "iam", "create-user"),
	}
	safe := mk("aws", "s3api", "list-objects")
	root.Subcommands = append(unsafe, safe)
	idx := discovery.NewIndex(root)
	for _, c := range unsafe {
		if isProbeSafe(idx, c) {
			t.Errorf("%v must not be probed", c.FullPath)
		}
	}
	if !isProbeSafe(idx, safe) {
		t.Errorf("%v should be safe to probe", safe.FullPath)
	}
}
