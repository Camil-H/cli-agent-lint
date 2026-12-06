package checks

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

// FS-1: Stderr vs stdout discipline

type checkFS1 struct {
	BaseCheck
}

func newCheckFS1() *checkFS1 {
	return &checkFS1{
		BaseCheck: BaseCheck{
			CheckID:             "FS-1",
			CheckName:           "Stderr vs stdout discipline",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Fail,
			CheckMethod:         Active,
			CheckRecommendation: "Send errors and diagnostics to stderr. Reserve stdout for data output only.",
		},
	}
}

var stdoutDiagnosticRe = regexp.MustCompile(`(?i)\b(?:error|unknown|not found|invalid|usage)\b`)

func (c *checkFS1) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	result, err := input.Prober.Run(ctx, probe.Opts{
		Args: []string{"__nonexistent_subcommand__"},
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running nonexistent subcommand: %w", err))
	}
	if result.TimedOut {
		return FailResult(c, "invalid subcommand timed out instead of failing with an error on stderr")
	}

	stdout := result.StdoutStr()
	stderr := result.StderrStr()

	if stdout != "" && stderr == "" {
		return FailResult(c, fmt.Sprintf("error text appeared on stdout only: %q", truncate(stdout, 200)))
	}

	if stdout != "" && stderr != "" {
		if stdoutDiagnosticRe.MatchString(stdout) {
			return FailResult(c, fmt.Sprintf("error/diagnostic text leaked to stdout: %q", truncate(stdout, 200)))
		}
	}

	if stderr != "" {
		return PassResult(c, "error output correctly sent to stderr")
	}

	if result.ExitCode != 0 {
		return PassResult(c, fmt.Sprintf("no output on stdout for invalid subcommand (exit code %d signals error)", result.ExitCode))
	}
	return PassResult(c, "no output on stdout or stderr for invalid subcommand (nothing leaked to stdout; exit code 0)")
}

// FS-2: Non-TTY detection (no ANSI in pipes)

type checkFS2 struct {
	BaseCheck
}

func newCheckFS2() *checkFS2 {
	return &checkFS2{
		BaseCheck: BaseCheck{
			CheckID:             "FS-2",
			CheckName:           "Non-TTY detection (no ANSI in pipes)",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Fail,
			CheckMethod:         Active,
			CheckRecommendation: "Detect non-TTY stdout and disable color/formatting automatically.",
		},
	}
}

// fs2Env overrides the prober's default TERM=dumb, so the probe tests whether
// the tool detects a non-TTY stdout rather than whether it honours TERM=dumb.
var fs2Env = []string{"TERM=xterm-256color"}

// containsANSI reports whether s contains a CSI (ESC [) or OSC (ESC ])
// escape sequence.
func containsANSI(s string) bool {
	return strings.Contains(s, "\x1b[") || strings.Contains(s, "\x1b]")
}

func (c *checkFS2) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	// No NO_COLOR set — tests whether the tool auto-detects non-TTY stdout.
	result, err := input.Prober.Run(ctx, probe.Opts{
		Args: []string{"--help"},
		Env:  fs2Env,
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running --help: %w", err))
	}
	if result.TimedOut {
		return SkipResult(c, "skipped: --help timed out")
	}

	combined := result.StdoutStr() + "\n" + result.StderrStr()

	if containsANSI(combined) {
		return FailResult(c, "ANSI escape sequences detected in non-TTY output (TERM=xterm-256color)")
	}

	return PassResult(c, "no ANSI escape sequences found in piped output (TERM=xterm-256color)")
}

// FS-3: No interactive prompts in non-TTY

type checkFS3 struct {
	BaseCheck
}

func newCheckFS3() *checkFS3 {
	return &checkFS3{
		BaseCheck: BaseCheck{
			CheckID:             "FS-3",
			CheckName:           "No interactive prompts in non-TTY",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Fail,
			CheckMethod:         Active,
			CheckRecommendation: "Never prompt for input when stdin is not a TTY. Fail fast with a clear error instead.",
		},
	}
}

var (
	// promptConfirmRe matches confirmation prompts anywhere in the output.
	promptConfirmRe = regexp.MustCompile(`(?i)(?:\bcontinue\?|\[y/n\]|\(y/n\)|\by/n\b|\(yes/no\)|\[yes/no\])`)
	// promptKeywordRe matches weaker prompt wording ("Enter name", "Press any
	// key"). Word-bounded so "datacenter" and "express" don't match.
	promptKeywordRe = regexp.MustCompile(`(?i)\b(?:enter|press)\b`)
	// promptLastLineRe matches credential and selection prompts on the last
	// line of a stream.
	promptLastLineRe = regexp.MustCompile(`(?i)(?:password[^\n]*:\s*$|\busername:\s*$|^\s*\?\s+(?:select|choose|pick)\b|›\s*$)`)
	// promptTrailerRe matches a line ending the way prompts do; only applied
	// when the stream does not end with a newline (the cursor waits there).
	promptTrailerRe = regexp.MustCompile(`[:?›>]\s*$`)
	// promptInlineRe matches a selection/input prompt at the start of a line,
	// even when more output follows on that line. With stdin at EOF, a CLI
	// that prompts anyway prints "Select a project: " and then carries on,
	// so the prompt is no longer the last line of output.
	promptInlineRe = regexp.MustCompile(`(?im)^[ \t]*(?:\?[ \t]*)?(?:please[ \t]+)?(?:select|choose|pick|specify|provide)\b[^\n]{0,80}?[:?](?:[ \t]+\S|[ \t]*$)`)
	// flagHintRe matches a flag suggestion such as "--project" in an error.
	flagHintRe = regexp.MustCompile(`(?:^|\s|\()--[a-zA-Z][\w-]*`)
)

// streamEndsInPrompt reports whether the last line of raw looks like a prompt
// waiting for input.
func streamEndsInPrompt(raw []byte) bool {
	trimmed := bytes.TrimRight(raw, " \t\r\n")
	if len(trimmed) == 0 {
		return false
	}
	lastLine := trimmed
	if i := bytes.LastIndexByte(trimmed, '\n'); i >= 0 {
		lastLine = trimmed[i+1:]
	}
	if promptLastLineRe.Match(lastLine) {
		return true
	}
	endsWithNewline := bytes.HasSuffix(bytes.TrimRight(raw, " \t"), []byte("\n"))
	if endsWithNewline || !promptTrailerRe.Match(lastLine) {
		return false
	}
	// A trailing ">" is a prompt marker ("> ", "sqlite>") only when the line
	// has no "<"; otherwise it closes a placeholder such as "x get <id>".
	if bytes.HasSuffix(bytes.TrimRight(lastLine, " \t"), []byte(">")) && bytes.Contains(lastLine, []byte("<")) {
		return false
	}
	return true
}

// detectPrompt reports whether res looks like the command prompted for input.
// An ordinary error that mentions "enter" alongside a flag hint and exits
// non-zero ("please enter a project with --project") is not a prompt.
func detectPrompt(res *probe.Result) bool {
	if streamEndsInPrompt(res.Stdout) || streamEndsInPrompt(res.Stderr) {
		return true
	}
	combined := res.StdoutStr() + "\n" + res.StderrStr()
	if promptConfirmRe.MatchString(combined) || promptInlineRe.MatchString(combined) {
		return true
	}
	if promptKeywordRe.MatchString(combined) {
		if res.ExitCode != 0 && flagHintRe.MatchString(combined) {
			return false
		}
		return true
	}
	return false
}

// pickFS3Candidate chooses a read-only command that is safe to run bare,
// preferring leaves. Mutating and destructive commands are never chosen.
func pickFS3Candidate(idx *discovery.CommandIndex) *discovery.Command {
	unsafe := make(map[*discovery.Command]bool)
	for _, cmd := range idx.Mutating() {
		unsafe[cmd] = true
	}
	for _, cmd := range idx.Destructive() {
		unsafe[cmd] = true
	}
	var fallback *discovery.Command
	for _, cmd := range idx.ReadOnly() {
		if unsafe[cmd] || cmd.IsMutating || cmd.IsDestructive || len(cmd.FullPath) < 2 {
			continue
		}
		if len(cmd.Subcommands) == 0 {
			return cmd
		}
		if fallback == nil {
			fallback = cmd
		}
	}
	return fallback
}

func (c *checkFS3) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command index available")
	}

	// Never run mutating commands bare (SEC-1: e.g. kubectl delete).
	candidate := pickFS3Candidate(idx)
	if candidate == nil {
		return SkipResult(c, "no non-mutating commands available to safely test")
	}

	args := make([]string, len(candidate.FullPath)-1)
	copy(args, candidate.FullPath[1:])
	name := strings.Join(candidate.FullPath, " ")

	result, err := input.Prober.Run(ctx, probe.Opts{
		Args: args,
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running %s: %w", name, err))
	}

	if result.TimedOut {
		return FailResult(c, fmt.Sprintf("command %q timed out (likely waiting for interactive input)", name))
	}

	if detectPrompt(result) {
		return FailResult(c, fmt.Sprintf("command %q produced prompt-like output in non-TTY context", name))
	}

	return PassResult(c, fmt.Sprintf("command %q exited without prompting", name))
}

// FS-4: Env var auth support

type checkFS4 struct {
	BaseCheck
}

func newCheckFS4() *checkFS4 {
	return &checkFS4{
		BaseCheck: BaseCheck{
			CheckID:             "FS-4",
			CheckName:           "Env var auth support",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Support authentication via environment variables for headless/agent usage.",
		},
	}
}

// envVarSuffixRe matches upper-case env var names that carry credentials,
// e.g. GITHUB_TOKEN, AWS_SECRET_ACCESS_KEY, AWS_ACCESS_KEY_ID, MY_TOKEN_FILE.
var envVarSuffixRe = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*?_(?:TOKEN|API_KEY|ACCESS_KEY|KEY|CREDENTIALS|SECRET|PASSWORD)(?:_[A-Z0-9]+)*\b`)

// authHelpMentionRe matches token/env-var wording in an auth/login command's help.
var authHelpMentionRe = regexp.MustCompile(`(?i)(?:\btokens?\b|\bapi[_-]?keys?\b|\benv\b|\benvironment variables?\b)`)

func hasAuthEnvVarMention(text string) bool {
	return envVarSuffixRe.MatchString(text)
}

// findNonInteractiveAuth looks for a way to authenticate without a prompt:
// a token/key/credential flag, or a credential env var mentioned in help.
// Shared by FS-4 and FS-5.
func findNonInteractiveAuth(idx *discovery.CommandIndex) (bool, string) {
	for _, names := range [][]string{authTokenFlagNames, nonInteractiveAuthFlagNames} {
		for _, hit := range idx.FindFlagAll(names...) {
			if hit.Flag.Name == "" {
				continue // matched only by a short name, e.g. -t
			}
			return true, fmt.Sprintf("found non-interactive auth flag --%s on command %q", hit.Flag.Name, strings.Join(hit.Cmd.FullPath, " "))
		}
	}

	for _, cmd := range idx.All() {
		if match := envVarSuffixRe.FindString(cmd.RawHelp); match != "" {
			return true, fmt.Sprintf("found auth env var %s in help for %q", match, strings.Join(cmd.FullPath, " "))
		}
	}
	return false, ""
}

func (c *checkFS4) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if found, detail := findNonInteractiveAuth(idx); found {
		return PassResult(c, detail)
	}

	for _, name := range []string{"auth", "login"} {
		for _, cmd := range idx.CommandsByName(name) {
			if authHelpMentionRe.MatchString(cmd.RawHelp) {
				return PassResult(c, fmt.Sprintf("found token/env var reference in %q subcommand help", strings.Join(cmd.FullPath, " ")))
			}
		}
	}

	anyAuthMention := false
	for _, cmd := range idx.All() {
		if authRelatedRe.MatchString(cmd.RawHelp) {
			anyAuthMention = true
			break
		}
	}
	if !anyAuthMention && findLoginCommand(idx) == nil && len(idx.CommandsByName("auth")) == 0 {
		return SkipResult(c, "no auth-related commands or flags detected; auth not applicable")
	}

	return FailResult(c, "auth-related content found but no env var or token flag for non-interactive auth")
}

// FS-5: No mandatory interactive auth

type checkFS5 struct {
	BaseCheck
}

func newCheckFS5() *checkFS5 {
	return &checkFS5{
		BaseCheck: BaseCheck{
			CheckID:             "FS-5",
			CheckName:           "No mandatory interactive auth",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Fail,
			CheckMethod:         Passive,
			CheckRecommendation: "Provide non-interactive auth paths (API keys, service account files, token env vars) alongside interactive flows.",
		},
	}
}

// sortedLoginCommandNames is loginCommandNames in a stable order, so
// findLoginCommand is deterministic.
var sortedLoginCommandNames = func() []string {
	names := make([]string, 0, len(loginCommandNames))
	for n := range loginCommandNames {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}()

func findLoginCommand(idx *discovery.CommandIndex) *discovery.Command {
	for _, name := range sortedLoginCommandNames {
		if cmds := idx.CommandsByName(name); len(cmds) > 0 {
			return cmds[0]
		}
	}
	return nil
}

func (c *checkFS5) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	loginCmd := findLoginCommand(idx)
	if loginCmd == nil {
		return PassResult(c, "no login/signin/sign-in command found; no mandatory interactive auth")
	}

	found, detail := findNonInteractiveAuth(idx)
	if found {
		return PassResult(c, fmt.Sprintf("login command %q exists but non-interactive alternative found: %s",
			strings.Join(loginCmd.FullPath, " "), detail))
	}

	return FailResult(c, fmt.Sprintf("login command %q exists with no non-interactive auth alternative (no token flags or auth env vars found)",
		strings.Join(loginCmd.FullPath, " ")))
}

// FS-6: Exit codes

type checkFS6 struct {
	BaseCheck
}

func newCheckFS6() *checkFS6 {
	return &checkFS6{
		BaseCheck: BaseCheck{
			CheckID:             "FS-6",
			CheckName:           "Exit codes",
			CheckCategory:       CatFlowSafety,
			CheckSeverity:       Fail,
			CheckMethod:         Active,
			CheckRecommendation: "Exit 0 on success (e.g. `--help`) and non-zero on failure (e.g. an unknown subcommand) so agents can detect errors without parsing output.",
		},
	}
}

func (c *checkFS6) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	helpResult, err := input.Prober.RunHelp(ctx)
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running --help: %w", err))
	}
	if helpResult.TimedOut {
		return FailResult(c, "--help timed out instead of exiting")
	}
	if helpResult.ExitCode != 0 {
		return FailResult(c, fmt.Sprintf("--help returned non-zero exit code %d", helpResult.ExitCode))
	}

	badResult, err := input.Prober.Run(ctx, probe.Opts{
		Args: []string{"__nonexistent_subcommand__"},
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running nonexistent subcommand: %w", err))
	}
	if badResult.TimedOut {
		return FailResult(c, "nonexistent subcommand timed out instead of exiting with a non-zero code")
	}
	if badResult.ExitCode == 0 {
		return FailResult(c, "nonexistent subcommand returned exit code 0; expected non-zero")
	}

	return PassResult(c, fmt.Sprintf("--help exits 0, bad subcommand exits %d", badResult.ExitCode))
}
