package checks

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

// PV-1: Timeout flag

type checkPV1 struct {
	BaseCheck
}

func newCheckPV1() *checkPV1 {
	return &checkPV1{
		BaseCheck: BaseCheck{
			CheckID:             "PV-1",
			CheckName:           "Timeout flag",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Add `--timeout` flag so agents can enforce time budgets.",
		},
	}
}

func (c *checkPV1) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if idx.HasFlag(timeoutFlagNames...) {
		return PassResult(c, "found --timeout or --request-timeout flag")
	}

	if _, ok := idx.HelpContains("--timeout"); ok {
		return PassResult(c, "found --timeout reference in help text")
	}

	return FailResult(c, "no --timeout or --request-timeout flag found")
}

// PV-2: Retry / rate-limit hints

type checkPV2 struct {
	BaseCheck
}

func newCheckPV2() *checkPV2 {
	return &checkPV2{
		BaseCheck: BaseCheck{
			CheckID:             "PV-2",
			CheckName:           "Retry / rate-limit hints",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Surface rate-limit and retry-after information in structured error output.",
		},
	}
}

var pv2RetryHelpRe = regexp.MustCompile(`\bretr(?:y|ies|ied|ying)\b|\brate[- ]limit|\bthrottl(?:e|ed|es|ing)\b|\bbackoff\b`)

// pv2NetworkHelpRe matches help text that describes network/API use. Bare
// http(s):// URLs are not evidence: most CLIs link to their docs or homepage.
var pv2NetworkHelpRe = regexp.MustCompile(`\b(?:api endpoints?|rest api|graphql|webhooks?|http requests?|` +
	`api requests?|api calls?|remote (?:server|api|host)|api server)\b`)

func hasNetworkIndicators(idx *discovery.CommandIndex) bool {
	if idx.HasFlag(networkIndicatorFlags...) {
		return true
	}
	return firstHelpMatch(idx, idx.All(), pv2NetworkHelpRe) != nil
}

func (c *checkPV2) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if idx.HasFlag(retryFlagNames...) {
		return PassResult(c, "found retry-related flag")
	}

	if cmd := firstHelpMatch(idx, idx.All(), pv2RetryHelpRe); cmd != nil {
		return PassResult(c, fmt.Sprintf("found retry/rate-limit reference in %q help text", strings.Join(cmd.FullPath, " ")))
	}

	if !hasNetworkIndicators(idx) {
		return SkipResult(c, "no network/API commands detected; retry not applicable")
	}

	return FailResult(c, "no retry or rate-limit flags or help text found")
}

// PV-3: Deterministic output

type checkPV3 struct {
	BaseCheck
}

func newCheckPV3() *checkPV3 {
	return &checkPV3{
		BaseCheck: BaseCheck{
			CheckID:             "PV-3",
			CheckName:           "Deterministic output",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Active,
			CheckRecommendation: "Ensure identical inputs produce identical outputs. Avoid injecting timestamps or random values unless requested.",
		},
	}
}

// pv3Probe is one invocation PV-3 can run twice and compare.
type pv3Probe struct {
	label string
	args  []string
	// fallback is the last-resort probe (--help); its result is used even
	// when it exits non-zero.
	fallback bool
}

// pv3MaxListProbes bounds how many list-like commands PV-3 tries.
const pv3MaxListProbes = 2

// pv3Probes returns the invocations to try, safest and most informative
// first: a `version` subcommand, the root --version flag, safe list-like
// commands without required flags, then --help.
func pv3Probes(idx *discovery.CommandIndex) []pv3Probe {
	var probes []pv3Probe
	if idx != nil && len(idx.All()) > 0 {
		root := idx.All()[0]
		for _, sub := range root.Subcommands {
			if strings.EqualFold(sub.Name, "version") && isProbeSafe(idx, sub) {
				probes = append(probes, pv3Probe{label: cmdLabel(sub), args: []string{sub.Name}})
				break
			}
		}
		if f := root.FindFlag("version"); f != nil && !takesValueFlag(f) {
			probes = append(probes, pv3Probe{label: root.Name + " --version", args: []string{"--version"}})
		}
		lists := 0
		for _, cmd := range idx.ListLike() {
			if lists >= pv3MaxListProbes {
				break
			}
			if len(cmd.FullPath) < 2 || len(cmd.Subcommands) > 0 || !isProbeSafe(idx, cmd) || hasRequiredFlag(cmd) {
				continue
			}
			args := make([]string, len(cmd.FullPath)-1)
			copy(args, cmd.FullPath[1:])
			probes = append(probes, pv3Probe{label: cmdLabel(cmd), args: args})
			lists++
		}
	}
	return append(probes, pv3Probe{label: "--help", args: []string{"--help"}, fallback: true})
}

func takesValueFlag(f *discovery.Flag) bool {
	vt := strings.ToLower(strings.TrimSpace(f.ValueType))
	return vt != "" && vt != "bool" && vt != "boolean"
}

func hasRequiredFlag(cmd *discovery.Command) bool {
	for _, f := range cmd.Flags {
		if f.Required {
			return true
		}
	}
	return false
}

func (c *checkPV3) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	var notes []string
	timedOut := false
	for _, p := range pv3Probes(input.GetIndex()) {
		first, err := input.Prober.Run(ctx, probe.Opts{Args: p.args})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", p.label, err))
			continue
		}
		if first.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: timed out", p.label))
			continue
		}
		if first.ExitCode != 0 && !p.fallback {
			notes = append(notes, fmt.Sprintf("%s: exited %d", p.label, first.ExitCode))
			continue
		}

		second, err := input.Prober.Run(ctx, probe.Opts{Args: p.args})
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", p.label, err))
			continue
		}
		if second.TimedOut {
			timedOut = true
			notes = append(notes, fmt.Sprintf("%s: timed out", p.label))
			continue
		}

		var diffs []string
		if !bytes.Equal(first.Stdout, second.Stdout) {
			diffs = append(diffs, "stdout")
		}
		if !bytes.Equal(first.Stderr, second.Stderr) {
			diffs = append(diffs, "stderr")
		}
		if first.ExitCode != second.ExitCode {
			diffs = append(diffs, fmt.Sprintf("exit code (%d vs %d)", first.ExitCode, second.ExitCode))
		}
		if len(diffs) > 0 {
			return FailResult(c, fmt.Sprintf("two consecutive `%s` invocations produced different %s",
				p.label, strings.Join(diffs, ", ")))
		}
		return PassResult(c, fmt.Sprintf("`%s` output (stdout, stderr, exit code) is deterministic across two runs", p.label))
	}

	return SkipResult(c, probeSkipDetail("could not run any determinism probe", notes, timedOut))
}

// PV-4: Distinct exit codes for error classes

type checkPV4 struct {
	BaseCheck
}

func newCheckPV4() *checkPV4 {
	return &checkPV4{
		BaseCheck: BaseCheck{
			CheckID:             "PV-4",
			CheckName:           "Distinct exit codes for error classes",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Document and use distinct exit codes (e.g., 1=error, 2=usage, 4=auth) so agents can classify failures without parsing stderr.",
		},
	}
}

// exitCodeSectionRe matches a section header such as "EXIT CODES", "Exit
// status:" or an indented "  Exit Codes:" on a line of its own.
var exitCodeSectionRe = regexp.MustCompile(`(?im)^[ \t]*(?:exit[ _-]?(?:status(?:es)?|codes?|values?)|return[ _-]?codes?)[ \t]*:?[ \t]*$`)

// exitMentionRe finds mentions of exit/return codes; numbers documented
// shortly after a mention count as documented exit codes.
var exitMentionRe = regexp.MustCompile(`(?i)\b(?:exit(?:s|ed|ing)?|return(?:s)? code|status code)\b`)
var exitNumberRe = regexp.MustCompile(`\b\d{1,3}\b`)

// exitMentionWindow is how far after an exit mention numbers are collected.
const exitMentionWindow = 80

// documentedExitCodes returns the distinct exit codes (0-255) mentioned near
// "exit"/"return code" in help.
func documentedExitCodes(help string) map[int]bool {
	codes := make(map[int]bool)
	for _, loc := range exitMentionRe.FindAllStringIndex(help, -1) {
		end := loc[1] + exitMentionWindow
		if end > len(help) {
			end = len(help)
		}
		for _, s := range exitNumberRe.FindAllString(help[loc[1]:end], -1) {
			if n, err := strconv.Atoi(s); err == nil && n <= 255 {
				codes[n] = true
			}
		}
	}
	return codes
}

func (c *checkPV4) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	for _, cmd := range idx.All() {
		if exitCodeSectionRe.MatchString(cmd.RawHelp) {
			return PassResult(c, fmt.Sprintf("found exit code documentation section in %q help text", strings.Join(cmd.FullPath, " ")))
		}
	}

	for _, cmd := range idx.All() {
		if codes := documentedExitCodes(cmd.RawHelp); len(codes) >= 2 {
			return PassResult(c, fmt.Sprintf("found %d distinct documented exit codes in %q help text",
				len(codes), strings.Join(cmd.FullPath, " ")))
		}
	}

	return FailResult(c, "no exit code section or distinct exit codes documented in help text")
}

// PV-5: Reports actual effects in output

type checkPV5 struct {
	BaseCheck
}

func newCheckPV5() *checkPV5 {
	return &checkPV5{
		BaseCheck: BaseCheck{
			CheckID:             "PV-5",
			CheckName:           "Reports actual effects",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Mutating commands should report what actually happened (e.g., \"created 3 items, skipped 1 duplicate\") so agents can verify their work.",
		},
	}
}

// effectReportRe matches help text that documents reporting of effects.
// Generic verbs ("created", "deleted", "applied") only count when they
// follow a reporting verb or a count; whole words only, so "account" and
// "arrows" don't match.
var effectReportRe = regexp.MustCompile(`\b(?:skipped|unchanged|affected)\b|` +
	`\b(?:count|number) of (?:\w+ ){0,2}?(?:created|updated|deleted|removed|modified|changed|added|affected|skipped|items|resources|records|rows|objects|files)\b|` +
	`\b(?:report|reports|print|prints|output|outputs|show|shows|display|displays|summari[sz]es?)\b[^.\n]{0,40}?\b(?:created|updated|deleted|removed|modified|changed|added|applied|counts?|summary|results?)\b|` +
	`\bsummary of (?:the )?(?:changes|results|operations|effects)\b`)

func (c *checkPV5) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	mutating := idx.Mutating()
	if len(mutating) == 0 {
		return SkipResult(c, "no mutating commands detected; effect reporting not applicable")
	}

	for _, cmd := range mutating {
		if m := effectReportRe.FindString(idx.LowerHelp(cmd)); m != "" {
			return PassResult(c, fmt.Sprintf("found effect-reporting text %q in %q help text",
				truncate(m, 60), strings.Join(cmd.FullPath, " ")))
		}
	}

	return FailResult(c, "mutating commands found but no effect-reporting terms in their help text")
}

// PV-6: Async / long-running operation support

type checkPV6 struct {
	BaseCheck
}

func newCheckPV6() *checkPV6 {
	return &checkPV6{
		BaseCheck: BaseCheck{
			CheckID:             "PV-6",
			CheckName:           "Long-running operation support",
			CheckCategory:       CatPredictability,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Add `--wait`, `--async`, or `--poll-interval` flags for long-running operations so agents can manage time budgets instead of hanging.",
		},
	}
}

var longRunningCommandNames = regexp.MustCompile(`^(deploy|build|sync|migrate|import|export|apply|provision|install|upgrade|backup|restore|publish|push)$`)
var asyncFlagNames = []string{"wait", "async", "no-wait", "poll-interval", "watch", "detach", "background", "timeout-wait"}
var asyncHelpRe = regexp.MustCompile(`--(?:wait|async|no-wait|poll-interval|detach)\b|\blong-running\b|\bin the background\b|\basynchronous(?:ly)?\b`)
var monitorCommandNames = []string{"status", "wait", "watch"}

// parentPath returns the path of cmd's parent joined by spaces.
func parentPath(cmd *discovery.Command) string {
	if len(cmd.FullPath) < 2 {
		return ""
	}
	return strings.Join(cmd.FullPath[:len(cmd.FullPath)-1], " ")
}

// asyncSupport describes how cmd supports async operation, or "" if it doesn't.
// Only the command's own flags/help and status/wait/watch commands next to it
// (same parent) or under it count; an unrelated `auth status` doesn't.
func asyncSupport(idx *discovery.CommandIndex, cmd *discovery.Command) string {
	if idx.CmdHasFlag(cmd, asyncFlagNames...) {
		return "async/wait flag"
	}
	if asyncHelpRe.MatchString(idx.LowerHelp(cmd)) {
		return "async/wait reference in help text"
	}
	self := strings.Join(cmd.FullPath, " ")
	parent := parentPath(cmd)
	for _, name := range monitorCommandNames {
		for _, mon := range idx.CommandsByName(name) {
			if mp := parentPath(mon); mp == parent || mp == self {
				return fmt.Sprintf("%q command", strings.Join(mon.FullPath, " "))
			}
		}
	}
	return ""
}

func (c *checkPV6) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	var longRunning []*discovery.Command
	for _, cmd := range idx.All() {
		if len(cmd.FullPath) > 1 && longRunningCommandNames.MatchString(strings.ToLower(cmd.Name)) {
			longRunning = append(longRunning, cmd)
		}
	}

	if len(longRunning) == 0 {
		return SkipResult(c, "no long-running commands detected")
	}

	var missing, supported []string
	for _, cmd := range longRunning {
		label := strings.Join(cmd.FullPath, " ")
		if how := asyncSupport(idx, cmd); how != "" {
			supported = append(supported, fmt.Sprintf("%s (%s)", label, how))
		} else {
			missing = append(missing, label)
		}
	}

	if len(missing) == 0 {
		return PassResult(c, fmt.Sprintf("all long-running commands support async/wait: %s", strings.Join(supported, ", ")))
	}
	return FailResult(c, fmt.Sprintf("long-running commands without async/wait support: %s", strings.Join(missing, ", ")))
}
