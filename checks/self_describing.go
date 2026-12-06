package checks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

// SD-1: Error format is structured

type checkSD1 struct {
	BaseCheck
}

func newCheckSD1() *checkSD1 {
	return &checkSD1{
		BaseCheck: BaseCheck{
			CheckID:             "SD-1",
			CheckName:           "Error format is structured",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Warn,
			CheckMethod:         Active,
			CheckRecommendation: "Emit structured JSON errors to stderr when `--output json` is set.",
		},
	}
}

func (c *checkSD1) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	hits := findJSONOutputFlagHits(idx)
	if len(hits) == 0 {
		return SkipResult(c, "skipped: no JSON output flag detected")
	}

	hit, ok := pickSD1ProbeTarget(idx, hits)
	if !ok {
		return SkipResult(c, "skipped: JSON output flag only found on mutating commands; not safe to probe")
	}

	// Probe path (without the program name), then the JSON flag, then an
	// unknown flag to provoke a usage error.
	args := make([]string, 0, len(hit.Cmd.FullPath)+3)
	if len(hit.Cmd.FullPath) > 1 {
		args = append(args, hit.Cmd.FullPath[1:]...)
	}
	args = append(args, buildJSONFlagArg(hit.Flag)...)
	args = append(args, sd1InvalidFlag)

	result, err := input.Prober.Run(ctx, probe.Opts{
		Args: args,
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running with JSON flag: %w", err))
	}
	if result.TimedOut {
		return SkipResult(c, fmt.Sprintf("skipped: probe %q timed out", strings.Join(args, " ")))
	}

	stderr := result.StderrStr()
	if stderr == "" {
		return FailResult(c, fmt.Sprintf("no stderr output for %q", strings.Join(args, " ")))
	}

	values := parseJSONValues(stderr)
	if len(values) == 0 {
		return FailResult(c, fmt.Sprintf("stderr is not valid JSON: %s", truncate(stderr, 200)))
	}
	for _, v := range values {
		if jsonHasErrorField(v) {
			return PassResult(c, "stderr contains structured JSON error with error/message field")
		}
	}

	return FailResult(c, fmt.Sprintf("stderr is valid JSON but lacks 'error' or 'message' field: %s", truncate(stderr, 200)))
}

// sd1InvalidFlag is an unknown flag used to provoke a usage error. A flag is
// safer than a bogus positional, which some commands would act upon.
const sd1InvalidFlag = "--cli-agent-lint-nonexistent-flag"

// pickSD1ProbeTarget chooses which JSON-flag hit to probe: the root command if
// it has the flag, otherwise the first non-mutating command carrying it.
func pickSD1ProbeTarget(idx *discovery.CommandIndex, hits []discovery.FlagHit) (discovery.FlagHit, bool) {
	for _, h := range hits {
		if len(h.Cmd.FullPath) <= 1 {
			return h, true
		}
	}
	unsafe := make(map[*discovery.Command]bool)
	for _, cmd := range idx.Mutating() {
		unsafe[cmd] = true
	}
	for _, cmd := range idx.Destructive() {
		unsafe[cmd] = true
	}
	for _, h := range hits {
		if !unsafe[h.Cmd] && !h.Cmd.IsMutating && !h.Cmd.IsDestructive {
			return h, true
		}
	}
	return discovery.FlagHit{}, false
}

// buildJSONFlagArg returns the CLI arguments that enable JSON output,
// e.g. ["--output=json"], ["--json"], or ["-o", "json"] for short-only flags.
func buildJSONFlagArg(f *discovery.Flag) []string {
	switch strings.ToLower(f.Name) {
	case "json", "json-output":
		return []string{"--" + f.Name}
	case "", "o":
		short := f.ShortName
		if short == "" {
			short = f.Name
		}
		return []string{"-" + short, "json"}
	default:
		return []string{fmt.Sprintf("--%s=json", f.Name)}
	}
}

// parseJSONValues decodes s as a single JSON document, or failing that as
// NDJSON (one value per line, non-JSON lines ignored).
func parseJSONValues(s string) []interface{} {
	var whole interface{}
	if err := json.Unmarshal([]byte(s), &whole); err == nil {
		return []interface{}{whole}
	}
	var values []interface{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || (line[0] != '{' && line[0] != '[') {
			continue
		}
		var v interface{}
		if err := json.Unmarshal([]byte(line), &v); err == nil {
			values = append(values, v)
		}
	}
	return values
}

// jsonHasErrorField reports whether v is an object (or an array containing an
// object) with an error/message-style field.
func jsonHasErrorField(v interface{}) bool {
	switch t := v.(type) {
	case map[string]interface{}:
		for _, k := range []string{"error", "errors", "message", "msg"} {
			if _, ok := t[k]; ok {
				return true
			}
		}
	case []interface{}:
		for _, e := range t {
			if jsonHasErrorField(e) {
				return true
			}
		}
	}
	return false
}

// SD-2: Version output is parseable

type checkSD2 struct {
	BaseCheck
}

func newCheckSD2() *checkSD2 {
	return &checkSD2{
		BaseCheck: BaseCheck{
			CheckID:             "SD-2",
			CheckName:           "Version output is parseable",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Warn,
			CheckMethod:         Active,
			CheckRecommendation: "Emit a clean semver string from `--version`. Support `--output json` for `{\"version\": \"x.y.z\"}`.",
		},
	}
}

// semverRe accepts X.Y.Z and X.Y versions (e.g. jq-1.7), with optional
// pre-release/build suffixes.
var semverRe = regexp.MustCompile(`v?(\d+\.\d+(?:\.\d+)?)(?:[-+][a-zA-Z0-9.]+)*`)
var versionWordRe = regexp.MustCompile(`(?i)\bversion\b`)

const versionSeparators = "/,:- \t\n\r"

func (c *checkSD2) Run(ctx context.Context, input *Input) *Result {
	if r := skipIfNoProber(c, input); r != nil {
		return r
	}

	result, err := input.Prober.Run(ctx, probe.Opts{
		Args: []string{"--version"},
	})
	if err != nil {
		return ErrorResult(c, fmt.Errorf("running --version: %w", err))
	}
	if result.TimedOut {
		return FailResult(c, "--version timed out — an agent checking the tool version would hang")
	}

	output := result.StdoutStr()
	if output == "" {
		output = result.StderrStr()
	}
	if output == "" {
		return FailResult(c, "--version produced no output")
	}

	match := semverRe.FindString(output)
	if match == "" {
		return FailResult(c, fmt.Sprintf("no semver pattern found in --version output: %q", truncate(output, 200)))
	}

	cleaned := output
	cleaned = strings.Replace(cleaned, match, "", 1)

	if input.Tree != nil && input.Tree.Root != nil {
		progName := input.Tree.Root.Name
		cleaned = strings.ReplaceAll(cleaned, progName, "")
	}

	// Strip separators left behind by forms like "prog, version 1.2.3"
	// (Click) or "jq-1.7".
	cleaned = versionWordRe.ReplaceAllString(cleaned, "")
	cleaned = strings.Trim(cleaned, versionSeparators)

	if cleaned == "" {
		return PassResult(c, match)
	}

	return FailResult(c, fmt.Sprintf("version output contains decorative text beyond semver: %q (extracted: %s)", truncate(output, 200), match))
}

// SD-3: Shell completions available

type checkSD3 struct {
	BaseCheck
}

func newCheckSD3() *checkSD3 {
	return &checkSD3{
		BaseCheck: BaseCheck{
			CheckID:             "SD-3",
			CheckName:           "Shell completions available",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Ship shell completions (bash/zsh/fish) via a `completion` subcommand.",
		},
	}
}

// completionNames are subcommand names that provide shell completions
// (Cobra's "completion", Typer/Click's "install-completion"/"show-completion").
var completionNames = []string{"completion", "completions", "install-completion", "show-completion"}

var completionFlagNames = []string{"generate-completion", "completion", "completions", "install-completion", "show-completion"}

func (c *checkSD3) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	var found []string
	for _, name := range completionNames {
		for _, cmd := range idx.CommandsByName(name) {
			found = append(found, strings.Join(cmd.FullPath, " "))
		}
	}

	for _, hit := range idx.FindFlagAll(completionFlagNames...) {
		if hit.Flag.Name == "" {
			continue
		}
		found = append(found, fmt.Sprintf("%s flag on %q", flagDisplay(hit.Flag), strings.Join(hit.Cmd.FullPath, " ")))
	}

	if len(found) > 0 {
		return PassResult(c, fmt.Sprintf("shell completion support found: %s", strings.Join(found, ", ")))
	}

	return FailResult(c, "no completion subcommand or flag found")
}

// SD-4: Schema / describe introspection

type checkSD4 struct {
	BaseCheck
}

func newCheckSD4() *checkSD4 {
	return &checkSD4{
		BaseCheck: BaseCheck{
			CheckID:             "SD-4",
			CheckName:           "Schema / describe introspection",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Expose command schemas at runtime so agents can discover parameters, types, and constraints.",
		},
	}
}

// schemaHelpRe matches help text that points at machine-readable command
// schemas, not incidental uses of the word "schema" (e.g. database schemas).
var schemaHelpRe = regexp.MustCompile(`(?i)(?:--schema\b|--describe\b|\bjson[ -]schema\b)`)

func (c *checkSD4) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	var found []string

	for _, name := range []string{"schema", "describe"} {
		for _, cmd := range idx.CommandsByName(name) {
			found = append(found, strings.Join(cmd.FullPath, " "))
		}
	}

	for _, hit := range idx.FindFlagAll("describe", "schema") {
		if hit.Flag.Name == "" {
			continue
		}
		found = append(found, fmt.Sprintf("%s has --describe/--schema flag", strings.Join(hit.Cmd.FullPath, " ")))
	}

	for _, cmd := range idx.All() {
		if m := schemaHelpRe.FindString(cmd.RawHelp); m != "" {
			found = append(found, fmt.Sprintf("%s help mentions %q", strings.Join(cmd.FullPath, " "), strings.TrimSpace(m)))
		}
	}

	if len(found) > 0 {
		seen := make(map[string]bool)
		var unique []string
		for _, f := range found {
			if !seen[f] {
				seen[f] = true
				unique = append(unique, f)
			}
		}
		return PassResult(c, fmt.Sprintf("introspection support found: %s", strings.Join(unique, "; ")))
	}

	return FailResult(c, "no schema/describe introspection subcommands or flags found")
}

// SD-5: Skill / context files

type checkSD5 struct {
	BaseCheck
}

func newCheckSD5() *checkSD5 {
	return &checkSD5{
		BaseCheck: BaseCheck{
			CheckID:             "SD-5",
			CheckName:           "Skill / context files",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Ship skill/context files (AGENTS.md, CONTEXT.md) encoding invariants agents cannot intuit.",
		},
	}
}

// resolvePath makes p absolute and resolves symlinks, falling back to the
// cleaned input when resolution fails.
func resolvePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

// sd5SearchDirs returns the directories that may hold context files for the
// binary at targetPath: its own directory and that directory's parent (the
// project root for layouts like <project>/bin/tool). Symlinks are resolved
// first, so a binary linked into ~/bin is looked up where it really lives.
// $HOME and generic bin parents (/, /usr, ~/.local, ~/go, ~/.cargo, ...) are
// never searched: a ~/.claude or ~/CLAUDE.md there belongs to the user, not
// to the tool.
func sd5SearchDirs(targetPath string) []string {
	exclude := map[string]bool{
		"/":               true,
		"/usr":            true,
		"/usr/local":      true,
		"/opt":            true,
		"/opt/homebrew":   true,
		"/opt/local":      true,
		"/home/linuxbrew": true,
		"/snap":           true,
		"/nix":            true,
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, h := range []string{filepath.Clean(home), resolvePath(home)} {
			exclude[h] = true
			for _, sub := range []string{".local", "go", ".cargo", ".npm-global", ".bun", ".deno", ".volta", ".asdf", ".nix-profile"} {
				exclude[filepath.Join(h, sub)] = true
			}
		}
	}

	targetDir := filepath.Dir(resolvePath(targetPath))
	var dirs []string
	if !exclude[targetDir] {
		dirs = append(dirs, targetDir)
	}
	if parentDir := filepath.Dir(targetDir); parentDir != targetDir && !exclude[parentDir] {
		dirs = append(dirs, parentDir)
	}
	return dirs
}

func (c *checkSD5) Run(ctx context.Context, input *Input) *Result {
	if input.Tree == nil {
		return SkipResult(c, "no command tree available")
	}

	targetPath := input.Tree.TargetPath
	if targetPath == "" {
		return SkipResult(c, "no target path available")
	}

	searchDirs := sd5SearchDirs(targetPath)

	candidates := []string{
		"AGENTS.md",
		"CONTEXT.md",
		"CLAUDE.md",
		"llms.txt",
		".claude",
		".mcp.json",
		"mcp.json",
	}

	var found []string
	for _, dir := range searchDirs {
		for _, name := range candidates {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				found = append(found, path)
			}
		}
	}

	var helpMentions []string
	if input.Tree.Root != nil {
		rawHelp := input.Tree.Root.RawHelp
		lowerHelp := strings.ToLower(rawHelp)
		for _, name := range candidates {
			if strings.Contains(lowerHelp, strings.ToLower(name)) {
				helpMentions = append(helpMentions, name)
			}
		}
	}

	if len(found) > 0 || len(helpMentions) > 0 {
		var details []string
		if len(found) > 0 {
			details = append(details, fmt.Sprintf("files found: %s", strings.Join(found, ", ")))
		}
		if len(helpMentions) > 0 {
			details = append(details, fmt.Sprintf("mentioned in help: %s", strings.Join(helpMentions, ", ")))
		}
		return PassResult(c, strings.Join(details, "; "))
	}

	return FailResult(c, "no skill/context files found near the binary")
}

// SD-6: Help text with usage examples

type checkSD6 struct {
	BaseCheck
}

func newCheckSD6() *checkSD6 {
	return &checkSD6{
		BaseCheck: BaseCheck{
			CheckID:             "SD-6",
			CheckName:           "Help text with usage examples",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Include an Examples section in --help output so agents can learn correct usage patterns.",
		},
	}
}

// exampleSectionRe matches an Examples section header in any case, optionally
// indented (e.g. "Examples:", "  examples:", "EXAMPLES", "Usage examples:").
var exampleSectionRe = regexp.MustCompile(`(?mi)^[ \t]*(?:usage[ \t]+)?examples?[ \t]*:?[ \t]*$`)

func (c *checkSD6) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	for _, cmd := range idx.All() {
		if exampleSectionRe.MatchString(cmd.RawHelp) {
			return PassResult(c, fmt.Sprintf("found examples section in %q help text", strings.Join(cmd.FullPath, " ")))
		}
	}

	return FailResult(c, "no Examples section found in any command's help text")
}

// SD-7: Actionable error messages

type checkSD7 struct {
	BaseCheck
}

func newCheckSD7() *checkSD7 {
	return &checkSD7{
		BaseCheck: BaseCheck{
			CheckID:             "SD-7",
			CheckName:           "Actionable error messages",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Warn,
			CheckMethod:         Active,
			CheckRecommendation: "Include a suggested fix or next step in error messages (e.g., \"Did you mean ...?\", \"Try ...\", \"Run ... to ...\").",
		},
	}
}

// actionablePatterns matches guidance in an error message. Terms are
// word-bounded so "invalid", "because", "rerun" and "retry" don't count; "run"
// and "use" only count when followed by a quoted command or a flag.
var actionablePatterns = regexp.MustCompile(`(?i)(?:\bdid you mean\b|\btry\b|\bsee\b|\bhint:|\bsuggestion:|\busage:|\bavailable (?:sub)?commands\b|\bvalid (?:values|commands|subcommands|options|choices|arguments)\b|\bpossible (?:values|commands)\b|\brun\s+['"` + "`" + `]|\buse\s+(?:['"` + "`" + `]|--?[a-z]))`)

func (c *checkSD7) Run(ctx context.Context, input *Input) *Result {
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
		return SkipResult(c, "invalid subcommand timed out; no error output to evaluate (FS-6 reports the hang)")
	}

	combined := result.StdoutStr() + "\n" + result.StderrStr()
	if strings.TrimSpace(combined) == "" {
		return FailResult(c, "no output for invalid subcommand — agent gets no guidance on what went wrong")
	}

	if actionablePatterns.MatchString(combined) {
		return PassResult(c, "error output contains actionable guidance")
	}

	return FailResult(c, fmt.Sprintf("error output lacks actionable guidance: %q", truncate(strings.TrimSpace(combined), 200)))
}

// SD-8: Subcommand fan-out

const maxSubcommandsPerLevel = 15

// autoGeneratedSubcommands are framework-added subcommands that don't count
// towards fan-out.
var autoGeneratedSubcommands = map[string]bool{
	"help":        true,
	"completion":  true,
	"completions": true,
}

type checkSD8 struct {
	BaseCheck
}

func newCheckSD8() *checkSD8 {
	return &checkSD8{
		BaseCheck: BaseCheck{
			CheckID:             "SD-8",
			CheckName:           "Subcommand fan-out",
			CheckCategory:       CatSelfDescribing,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Group subcommands into categories or namespaces. Agents struggle to select the right command when more than ~15 are listed at one level.",
		},
	}
}

func (c *checkSD8) Run(ctx context.Context, input *Input) *Result {
	if input.Tree == nil || input.Tree.Root == nil {
		return SkipResult(c, "no command tree available")
	}

	var worst *discovery.Command
	worstCount := 0

	input.Tree.Root.Walk(func(cmd *discovery.Command) {
		// Subcommands discovery sampled out still count toward fan-out.
		n := cmd.OmittedSubcommands
		for _, sub := range cmd.Subcommands {
			if !autoGeneratedSubcommands[strings.ToLower(sub.Name)] {
				n++
			}
		}
		if n > worstCount {
			worstCount = n
			worst = cmd
		}
	})

	if worstCount == 0 {
		return SkipResult(c, "no subcommands detected; fan-out not applicable")
	}

	if worstCount > maxSubcommandsPerLevel {
		return FailResult(c, fmt.Sprintf("%q has %d subcommands (threshold: %d)",
			strings.Join(worst.FullPath, " "), worstCount, maxSubcommandsPerLevel))
	}

	return PassResult(c, fmt.Sprintf("max subcommand fan-out is %d at %q",
		worstCount, strings.Join(worst.FullPath, " ")))
}
