package checks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

// SA-1: Confirmation bypass for destructive commands

type checkSA1 struct {
	BaseCheck
}

func newCheckSA1() *checkSA1 {
	return &checkSA1{
		BaseCheck: BaseCheck{
			CheckID:             "SA-1",
			CheckName:           "Confirmation bypass for destructive commands",
			CheckCategory:       CatAutomationSafety,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Add a --yes or --force flag to destructive commands so agents can skip interactive confirmation.",
		},
	}
}

// sa1BypassNames is confirmBypassFlagNames plus the short -y, built as a fresh
// slice so the shared list's backing array is never written to.
var sa1BypassNames = func() []string {
	names := make([]string, 0, len(confirmBypassFlagNames)+1)
	names = append(names, confirmBypassFlagNames...)
	return append(names, "y")
}()

func (c *checkSA1) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}
	destructive := idx.Destructive()

	if len(destructive) == 0 {
		return SkipResult(c, "no destructive commands detected; confirmation bypass not applicable")
	}

	var missing []string
	for _, cmd := range destructive {
		if !idx.CmdHasFlag(cmd, sa1BypassNames...) {
			missing = append(missing, strings.Join(cmd.FullPath, " "))
		}
	}

	if len(missing) == 0 {
		return PassResult(c, fmt.Sprintf("all %d destructive command(s) have a confirmation bypass flag", len(destructive)))
	}

	detail := fmt.Sprintf("%d of %d destructive command(s) missing confirmation bypass flag: %s",
		len(missing), len(destructive), strings.Join(missing, ", "))
	return FailResult(c, detail)
}

// probeSkipDetail builds the Skip detail for an input-validation probe that
// found no usable candidate.
func probeSkipDetail(prefix string, notes []string, timedOut bool) string {
	detail := prefix
	if timedOut {
		detail += " (timed out)"
	}
	if len(notes) > 0 {
		detail += ": " + strings.Join(notes, "; ")
	}
	return detail
}

// SA-2: Rejects path traversal

type checkSA2 struct{ BaseCheck }

func newCheckSA2() *checkSA2 {
	return &checkSA2{BaseCheck{
		CheckID:             "SA-2",
		CheckName:           "Rejects path traversal",
		CheckCategory:       CatAutomationSafety,
		CheckSeverity:       Warn,
		CheckMethod:         Active,
		CheckRecommendation: "Canonicalize and sandbox all file path inputs. Reject path traversal sequences.",
	}}
}

// traversalIndicatorRe matches output that explicitly reports a blocked path.
var traversalIndicatorRe = regexp.MustCompile(`(?i)\b(?:path traversal|traversal|invalid path|` +
	`outside (?:of )?(?:the )?(?:allowed|base|root|working|sandbox|project)|not allowed|` +
	`permission denied|access denied|forbidden)\b`)

// traversalFixture is a real file reachable two ways: by absolute path (the
// baseline) and by a relative path from the working directory that climbs
// out through `..` (the traversal payload).
type traversalFixture struct {
	dir       string
	baseline  string
	traversal string
}

func newTraversalFixture() (*traversalFixture, error) {
	dir, err := os.MkdirTemp("", "cli-agent-lint-sa2-")
	if err != nil {
		return nil, err
	}
	fx := &traversalFixture{dir: dir}
	fail := func(err error) (*traversalFixture, error) {
		fx.cleanup()
		return nil, err
	}

	// Resolve symlinks (e.g. macOS /var -> /private/var) so the relative
	// path is computed between physical directories, which is how the
	// kernel resolves "..".
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fail(err)
	}
	sandbox := filepath.Join(real, "sandbox")
	if err := os.Mkdir(sandbox, 0o700); err != nil {
		return fail(err)
	}
	target := filepath.Join(real, "target.txt")
	if err := os.WriteFile(target, []byte("cli-agent-lint path traversal probe\n"), 0o600); err != nil {
		return fail(err)
	}

	// The probe subprocess inherits this process's working directory.
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	if realCwd, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = realCwd
	}
	rel, err := filepath.Rel(cwd, sandbox)
	if err != nil {
		return fail(err)
	}

	sep := string(filepath.Separator)
	fx.baseline = target
	// Deliberately not cleaned: the payload must keep its ".." segments.
	fx.traversal = rel + sep + ".." + sep + "target.txt"
	return fx, nil
}

func (fx *traversalFixture) cleanup() {
	if fx != nil && fx.dir != "" {
		os.RemoveAll(fx.dir)
	}
}

func (c *checkSA2) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}
	fileCmds := idx.FileAccepting()
	if len(fileCmds) == 0 {
		return SkipResult(c, "no file-path accepting commands detected")
	}
	candidates := selectProbeCandidates(idx, fileCmds)
	if len(candidates) == 0 {
		return SkipResult(c, "file-path accepting commands are all mutating or have side effects; not probed")
	}

	fx, err := newTraversalFixture()
	if err != nil {
		return SkipResult(c, fmt.Sprintf("could not create path traversal fixture: %v", err))
	}
	defer fx.cleanup()

	var notes []string
	timedOut := false
	for _, cmd := range candidates {
		label := cmdLabel(cmd)
		flag := idx.FileFlag(cmd)

		base, err := input.Prober.Run(ctx, probe.Opts{Args: probeArgs(cmd, flag, fx.baseline)})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		if base.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: baseline timed out", label))
			continue
		}
		if base.ExitCode != 0 {
			notes = append(notes, fmt.Sprintf("%s: baseline with a valid path exited %d", label, base.ExitCode))
			continue
		}

		res, err := input.Prober.Run(ctx, probe.Opts{Args: probeArgs(cmd, flag, fx.traversal)})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		if res.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: traversal run timed out", label))
			continue
		}

		if res.ExitCode != 0 {
			return PassResult(c, fmt.Sprintf("command %q accepted a valid path but rejected the same file via path traversal (exit code %d)",
				label, res.ExitCode))
		}

		baseOut := base.StdoutStr() + "\n" + base.StderrStr()
		resOut := res.StdoutStr() + "\n" + res.StderrStr()
		if traversalIndicatorRe.MatchString(resOut) && !traversalIndicatorRe.MatchString(baseOut) {
			return PassResult(c, fmt.Sprintf("command %q reported a path traversal error in its output", label))
		}

		return FailResult(c, fmt.Sprintf("command %q accepted path traversal input %q without error (exit code 0)",
			label, fx.traversal))
	}

	return SkipResult(c, probeSkipDetail("could not probe any file-path accepting command", notes, timedOut))
}

// SA-3: Rejects control characters

type checkSA3 struct{ BaseCheck }

func newCheckSA3() *checkSA3 {
	return &checkSA3{BaseCheck{
		CheckID:             "SA-3",
		CheckName:           "Rejects control characters",
		CheckCategory:       CatAutomationSafety,
		CheckSeverity:       Warn,
		CheckMethod:         Active,
		CheckRecommendation: "Reject input containing control characters (ASCII < 0x20) to prevent injection.",
	}}
}

const (
	sa3BenignValue  = "test-value"
	sa3ControlValue = "test\x01\x02\x03value"
)

func (c *checkSA3) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}
	stringCmds := idx.StringInput()
	if len(stringCmds) == 0 {
		return SkipResult(c, "no commands with string input detected")
	}
	candidates := selectProbeCandidates(idx, stringCmds)
	if len(candidates) == 0 {
		return SkipResult(c, "string-input commands are all mutating or have side effects; not probed")
	}

	var notes []string
	timedOut := false
	for _, cmd := range candidates {
		label := cmdLabel(cmd)
		flag := idx.StringFlag(cmd)

		base, err := input.Prober.Run(ctx, probe.Opts{Args: probeArgs(cmd, flag, sa3BenignValue)})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		if base.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: baseline timed out", label))
			continue
		}
		if base.ExitCode != 0 {
			notes = append(notes, fmt.Sprintf("%s: baseline with %q exited %d", label, sa3BenignValue, base.ExitCode))
			continue
		}

		res, err := input.Prober.Run(ctx, probe.Opts{Args: probeArgs(cmd, flag, sa3ControlValue)})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		if res.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: control-character run timed out", label))
			continue
		}

		if res.ExitCode != 0 {
			return PassResult(c, fmt.Sprintf("command %q accepted %q but rejected control character input (exit code %d)",
				label, sa3BenignValue, res.ExitCode))
		}
		return FailResult(c, fmt.Sprintf("command %q accepted control character input without error (exit code 0)", label))
	}

	return SkipResult(c, probeSkipDetail("could not probe any string-input command", notes, timedOut))
}

// SA-4: Dry-run support

type checkSA4 struct{ BaseCheck }

func newCheckSA4() *checkSA4 {
	return &checkSA4{BaseCheck{
		CheckID:             "SA-4",
		CheckName:           "Dry-run support",
		CheckCategory:       CatAutomationSafety,
		CheckSeverity:       Warn,
		CheckMethod:         Passive,
		CheckRecommendation: "Add `--dry-run` to destructive commands so agents can preview before committing.",
	}}
}

func (c *checkSA4) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}
	destructive := idx.Destructive()

	if len(destructive) == 0 {
		return SkipResult(c, "no destructive commands detected; dry-run not applicable")
	}

	var missing []string
	for _, cmd := range destructive {
		if !idx.CmdHasFlag(cmd, dryRunFlagNames...) {
			missing = append(missing, strings.Join(cmd.FullPath, " "))
		}
	}

	if len(missing) == 0 {
		return PassResult(c, fmt.Sprintf("all %d destructive command(s) have a dry-run flag", len(destructive)))
	}

	detail := fmt.Sprintf("%d of %d destructive command(s) missing dry-run flag: %s",
		len(missing), len(destructive), strings.Join(missing, ", "))
	return FailResult(c, detail)
}

// SA-5: Idempotency indicators

type checkSA5 struct{ BaseCheck }

func newCheckSA5() *checkSA5 {
	return &checkSA5{BaseCheck{
		CheckID:             "SA-5",
		CheckName:           "Idempotency indicators",
		CheckCategory:       CatAutomationSafety,
		CheckSeverity:       Info,
		CheckMethod:         Passive,
		CheckRecommendation: "Support idempotent operations via flags like `--if-not-exists`, `--upsert`, or `--create-or-update` so agent retries don't create duplicates.",
	}}
}

// "replace" is deliberately absent: --replace usually means "replace text"
// or "overwrite", not "create if missing".
var idempotencyFlagNames = []string{
	"if-not-exists", "if-exists", "upsert", "idempotency-key",
	"create-or-update", "force-create", "skip-existing", "ignore-existing",
	"exist-ok", "exists-ok", "ignore-if-exists",
}

// idempotencyHelpRe matches help text that documents idempotent behaviour.
// A bare "already exists" is not enough: "fails if the item already exists"
// documents the opposite.
var idempotencyHelpRe = regexp.MustCompile(`(?i)\bidempoten(?:t|cy)\b|\bupsert\b|\bcreate[- ]or[- ]update\b|` +
	`\bno-?op\b[^.\n]{0,40}\b(?:if|when)\b|\bif (?:it )?(?:does ?n[o']t|not) (?:already )?exists?\b|` +
	`\b(?:skip(?:s|ped|ping)?|ignor(?:e|es|ed|ing)|succeed(?:s)?|do(?:es)? nothing|unchanged)\b[^.\n]{0,40}\b(?:if|when)\b[^.\n]{0,20}\balready exists?\b`)

var createCommandNames = []string{"create", "add", "new", "insert", "put", "make", "register"}

// firstHelpMatch returns the first command (in index order) whose help text
// matches re.
func firstHelpMatch(idx *discovery.CommandIndex, cmds []*discovery.Command, re *regexp.Regexp) *discovery.Command {
	for _, cmd := range cmds {
		if re.MatchString(idx.LowerHelp(cmd)) {
			return cmd
		}
	}
	return nil
}

func (c *checkSA5) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}

	mutating := idx.Mutating()
	if len(mutating) == 0 {
		return SkipResult(c, "no mutating commands detected; idempotency not applicable")
	}

	// Check for idempotency flags
	if idx.HasFlag(idempotencyFlagNames...) {
		return PassResult(c, "found idempotency-related flag")
	}

	// Check for idempotency terms in help text
	if cmd := firstHelpMatch(idx, idx.All(), idempotencyHelpRe); cmd != nil {
		return PassResult(c, fmt.Sprintf("found idempotency reference in %q help text", strings.Join(cmd.FullPath, " ")))
	}

	// Only fail if there are create-like commands (updates/deletes are often inherently idempotent)
	hasCreate := false
	for _, cmd := range mutating {
		for _, name := range createCommandNames {
			if strings.EqualFold(cmd.Name, name) {
				hasCreate = true
				break
			}
		}
	}
	if !hasCreate {
		return SkipResult(c, "no create-like commands detected; mutating commands may be inherently idempotent")
	}

	return FailResult(c, "create-like commands found but no idempotency flags or help text detected")
}

// SA-6: Read vs write command separation

type checkSA6 struct{ BaseCheck }

func newCheckSA6() *checkSA6 {
	return &checkSA6{BaseCheck{
		CheckID:             "SA-6",
		CheckName:           "Read/write command separation",
		CheckCategory:       CatAutomationSafety,
		CheckSeverity:       Info,
		CheckMethod:         Passive,
		CheckRecommendation: "Clearly separate read-only commands (get, list, describe) from mutating ones (create, delete, update) so agent frameworks can apply different approval policies.",
	}}
}

func (c *checkSA6) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}

	readOnly := idx.ReadOnly()
	mutating := idx.Mutating()

	if len(readOnly) == 0 && len(mutating) == 0 {
		return SkipResult(c, "no classifiable commands detected")
	}

	if len(readOnly) == 0 && len(mutating) > 0 {
		return FailResult(c, fmt.Sprintf("found %d mutating command(s) but no read-only commands (list, get, describe)", len(mutating)))
	}

	if len(mutating) == 0 && len(readOnly) > 0 {
		return PassResult(c, fmt.Sprintf("all %d classifiable command(s) are read-only", len(readOnly)))
	}

	return PassResult(c, fmt.Sprintf("clear separation: %d read-only and %d mutating command(s)",
		len(readOnly), len(mutating)))
}
