package checks

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Camil-H/cli-agent-lint/discovery"
)

// TE-1: JSON output support

type checkTE1 struct {
	BaseCheck
}

func newCheckTE1() *checkTE1 {
	return &checkTE1{
		BaseCheck: BaseCheck{
			CheckID:             "TE-1",
			CheckName:           "JSON output support",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Fail,
			CheckMethod:         Passive,
			CheckRecommendation: "Add `--output json` flag to all commands that produce output.",
		},
	}
}

var (
	// jsonWordRe matches "json" as a format name, not as a file extension
	// ("out.json") or part of a path.
	jsonWordRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_./\\-])json(?:l|-lines)?(?:$|[^a-z0-9_/\\-])`)
	// formatContextRe matches words that indicate a description is listing
	// output formats rather than describing a destination file.
	formatContextRe = regexp.MustCompile(`(?i)\b(?:formats?|text|yaml|yml|table|csv|plain|wide|tsv|human)\b`)
	// pathValueTypeRe matches value placeholders that name a file or directory.
	pathValueTypeRe = regexp.MustCompile(`(?i)^(?:file|filename|path|dir|directory|dest|destination)$`)
)

// flagDisplay renders a flag as it would be typed: --name, or -s for
// short-only flags.
func flagDisplay(f *discovery.Flag) string {
	if f.Name != "" {
		return "--" + f.Name
	}
	if f.ShortName != "" {
		return "-" + f.ShortName
	}
	return "(unnamed flag)"
}

// isFormatFlag reports whether f is a flag whose value selects an output
// format (--output, --format, --output-format, or a short-only -o).
func isFormatFlag(f *discovery.Flag) bool {
	name := strings.ToLower(f.Name)
	if name == "" || name == "o" {
		return strings.EqualFold(f.ShortName, "o") || name == "o"
	}
	for _, n := range formatFlagLongNames {
		if name == n {
			return true
		}
	}
	return false
}

// flagSupportsJSON reports whether f is an output flag that offers JSON.
func flagSupportsJSON(f *discovery.Flag) bool {
	name := strings.ToLower(f.Name)
	if name == "json" || name == "json-output" {
		return true
	}
	if !isFormatFlag(f) {
		return false
	}
	for _, v := range f.EnumValues {
		if strings.EqualFold(v, "json") {
			return true
		}
	}
	if pathValueTypeRe.MatchString(f.ValueType) {
		return false
	}
	desc := f.Description
	if !jsonWordRe.MatchString(desc) {
		return false
	}
	// "json" must appear as one of several format choices, or the flag must
	// be explicitly about formats.
	return strings.Contains(name, "format") || formatContextRe.MatchString(desc)
}

// findJSONOutputFlagHits returns every (command, flag) pair offering JSON output.
func findJSONOutputFlagHits(idx *discovery.CommandIndex) []discovery.FlagHit {
	var hits []discovery.FlagHit
	for _, hit := range idx.FindFlagAll(jsonOutputFlagNames...) {
		if flagSupportsJSON(hit.Flag) {
			hits = append(hits, hit)
		}
	}
	return hits
}

func findJSONOutputFlag(idx *discovery.CommandIndex) (*discovery.Flag, *discovery.Command) {
	hits := findJSONOutputFlagHits(idx)
	if len(hits) == 0 {
		return nil, nil
	}
	return hits[0].Flag, hits[0].Cmd
}

func (c *checkTE1) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	flag, cmd := findJSONOutputFlag(idx)
	if flag != nil {
		detail := fmt.Sprintf("found flag %s on command %q", flagDisplay(flag), strings.Join(cmd.FullPath, " "))
		return PassResult(c, detail)
	}

	return FailResult(c, "no --output/--format/--output-format/--json/-o flag with JSON support found in any command")
}

// TE-2: Stdin/pipe input support

type checkTE2 struct {
	BaseCheck
}

func newCheckTE2() *checkTE2 {
	return &checkTE2{
		BaseCheck: BaseCheck{
			CheckID:             "TE-2",
			CheckName:           "Stdin/pipe input support",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Support reading input from stdin or --from-file to enable composable pipelines between tools.",
		},
	}
}

func hasDataInputCommands(idx *discovery.CommandIndex) bool {
	if len(idx.Mutating()) > 0 {
		return true
	}
	return idx.HasFlag(dataInputFlagNames...)
}

func (c *checkTE2) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if idx.HasFlag(stdinFlagNames...) {
		return PassResult(c, "found stdin-related flag (e.g. --from-file, --input, --stdin)")
	}

	for _, cmd := range idx.All() {
		if stdinHelpRe.MatchString(cmd.RawHelp) {
			return PassResult(c, fmt.Sprintf("found stdin/pipe reference in %q help text", strings.Join(cmd.FullPath, " ")))
		}
	}

	if !hasDataInputCommands(idx) {
		return SkipResult(c, "no data-input commands detected; stdin not applicable")
	}

	return FailResult(c, "no stdin/pipe input support detected")
}

// TE-3: --no-color flag

type checkTE3 struct {
	BaseCheck
}

func newCheckTE3() *checkTE3 {
	return &checkTE3{
		BaseCheck: BaseCheck{
			CheckID:             "TE-3",
			CheckName:           "--no-color flag",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Support `--no-color` flag and/or the `NO_COLOR` env var (see https://no-color.org).",
		},
	}
}

var (
	noColorHelpRe = regexp.MustCompile(`(?i)(?:--no-colou?r\b|\[no-\]colou?r\b|--no-ansi\b|\bNO_COLOU?R\b|--colou?r[= ]never\b)`)
	// colorControlDescRe matches a --color flag description that offers a way
	// to turn colour off (as opposed to a domain flag like --color=red).
	colorControlDescRe = regexp.MustCompile(`(?i)\b(?:never|auto|always|disabled?|disables|off)\b`)
)

var (
	noColorFlagNames    = []string{"no-color", "no-colour", "no-ansi", "monochrome"}
	colorToggleFlagName = []string{"color", "colour", "ansi"}
)

func findNoColorFlag(idx *discovery.CommandIndex) (*discovery.Flag, bool) {
	if hits := idx.FindFlagAll(noColorFlagNames...); len(hits) > 0 {
		return hits[0].Flag, true
	}
	for _, hit := range idx.FindFlagAll(colorToggleFlagName...) {
		f := hit.Flag
		if f.Name == "" {
			continue
		}
		if f.Negatable || len(f.EnumValues) > 0 || colorControlDescRe.MatchString(f.Description) {
			return f, true
		}
	}
	return nil, false
}

func (c *checkTE3) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if f, ok := findNoColorFlag(idx); ok {
		name := flagDisplay(f)
		if f.Negatable {
			name = "--[no-]" + f.Name
		}
		return PassResult(c, fmt.Sprintf("found color-control flag %s", name))
	}

	for _, cmd := range idx.All() {
		if m := noColorHelpRe.FindString(cmd.RawHelp); m != "" {
			return PassResult(c, fmt.Sprintf("found color-control reference %q in %q help text", m, strings.Join(cmd.FullPath, " ")))
		}
	}

	return FailResult(c, "no --no-color flag or NO_COLOR support detected")
}

// TE-4: --quiet / --silent flag

type checkTE4 struct {
	BaseCheck
}

func newCheckTE4() *checkTE4 {
	return &checkTE4{
		BaseCheck: BaseCheck{
			CheckID:             "TE-4",
			CheckName:           "--quiet / --silent flag",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Add `--quiet` flag to suppress informational output, leaving only essential data.",
		},
	}
}

var (
	quietHelpRe = regexp.MustCompile(`(?i)--(?:quiet|silent)\b`)
	quietDescRe = regexp.MustCompile(`(?i)\b(?:quiet|quietly|silent|silently|silence|suppress(?:es)?)\b`)
)

// isQuietFlag reports whether f is a quiet/silent flag. A short -q only counts
// when its long name or description says it means quiet (not e.g. --query).
func isQuietFlag(f *discovery.Flag) bool {
	name := strings.ToLower(f.Name)
	if name == "quiet" || name == "silent" {
		return true
	}
	if strings.EqualFold(f.ShortName, "q") {
		return quietDescRe.MatchString(f.Description)
	}
	return false
}

func (c *checkTE4) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	for _, hit := range idx.FindFlagAll("quiet", "silent", "q") {
		if isQuietFlag(hit.Flag) {
			return PassResult(c, fmt.Sprintf("found quiet flag %s on command %q", flagDisplay(hit.Flag), strings.Join(hit.Cmd.FullPath, " ")))
		}
	}

	for _, cmd := range idx.All() {
		if quietHelpRe.MatchString(cmd.RawHelp) {
			return PassResult(c, fmt.Sprintf("found quiet/silent reference in %q help text", strings.Join(cmd.FullPath, " ")))
		}
	}

	return FailResult(c, "no --quiet or --silent flag detected")
}

// TE-5: Pagination support

type checkTE5 struct {
	BaseCheck
}

func newCheckTE5() *checkTE5 {
	return &checkTE5{
		BaseCheck: BaseCheck{
			CheckID:             "TE-5",
			CheckName:           "Pagination support",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Support `--page-all` or NDJSON streaming for list commands to avoid silent truncation.",
		},
	}
}

func (c *checkTE5) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	listCmds := idx.ListLike()
	if len(listCmds) == 0 {
		return SkipResult(c, "no list-like commands found; pagination not applicable")
	}

	var listCommands []string
	var missing []string
	for _, cmd := range listCmds {
		fullPath := strings.Join(cmd.FullPath, " ")
		listCommands = append(listCommands, fullPath)
		if !idx.CmdHasFlag(cmd, paginationFlagNames...) {
			missing = append(missing, fullPath)
		}
	}

	if len(missing) == 0 {
		return PassResult(c, fmt.Sprintf("all %d list-like command(s) have pagination flags", len(listCommands)))
	}

	return FailResult(c, fmt.Sprintf("list-like commands missing pagination flags: %s", strings.Join(missing, ", ")))
}

// TE-6: Field masks / response filtering

type checkTE6 struct {
	BaseCheck
}

func newCheckTE6() *checkTE6 {
	return &checkTE6{
		BaseCheck: BaseCheck{
			CheckID:             "TE-6",
			CheckName:           "Field masks / response filtering",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Info,
			CheckMethod:         Passive,
			CheckRecommendation: "Support field masks or response filtering to limit output size and protect agent context windows.",
		},
	}
}

func (c *checkTE6) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if idx.HasFlag(filterFlagNames...) {
		return PassResult(c, "found field-filtering flag (e.g. --fields, --jq, --filter)")
	}

	prefixed := make([]string, len(filterFlagNames))
	for i, name := range filterFlagNames {
		prefixed[i] = "--" + name
	}
	if _, ok := idx.HelpContainsAny(prefixed...); ok {
		return PassResult(c, "found field-filtering reference in help text")
	}

	if len(idx.ListLike()) == 0 {
		return SkipResult(c, "no data-listing commands detected; field filtering not applicable")
	}

	return FailResult(c, "no field-mask or response-filtering flags found")
}

// TE-7: Help output size

const (
	helpSizeWarnBytes = 40 * 1024  // 40 KB
	helpSizeFailBytes = 100 * 1024 // 100 KB
)

type checkTE7 struct {
	BaseCheck
}

func newCheckTE7() *checkTE7 {
	return &checkTE7{
		BaseCheck: BaseCheck{
			CheckID:             "TE-7",
			CheckName:           "Help output size",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Fail,
			CheckMethod:         Passive,
			CheckRecommendation: "Keep `--help` output concise. Large help text fills agent context windows and degrades performance.",
		},
	}
}

func (c *checkTE7) Run(ctx context.Context, input *Input) *Result {
	if input.Tree == nil || input.Tree.Root == nil {
		return SkipResult(c, "no command tree available")
	}

	size := len(input.Tree.Root.RawHelp)
	detail := fmt.Sprintf("root --help output is %s", formatBytes(size))

	if size >= helpSizeFailBytes {
		return FailResult(c, fmt.Sprintf("%s (limit: %s)", detail, formatBytes(helpSizeFailBytes)))
	}
	if size >= helpSizeWarnBytes {
		return PassResult(c, fmt.Sprintf("%s; large; consider trimming below %s", detail, formatBytes(helpSizeWarnBytes)))
	}
	return PassResult(c, detail)
}

func formatBytes(n int) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

// TE-8: Concise output mode

type checkTE8 struct {
	BaseCheck
}

func newCheckTE8() *checkTE8 {
	return &checkTE8{
		BaseCheck: BaseCheck{
			CheckID:             "TE-8",
			CheckName:           "Concise output mode",
			CheckCategory:       CatTokenEfficiency,
			CheckSeverity:       Warn,
			CheckMethod:         Passive,
			CheckRecommendation: "Add a `--brief` or `--concise` flag that returns essential data without decorative formatting or verbose detail.",
		},
	}
}

var conciseFlagNames = []string{"brief", "concise", "short", "summary", "compact", "terse"}

// conciseDescRe matches an output flag description that offers a concise mode.
var conciseDescRe = regexp.MustCompile(`(?i)\b(?:brief|concise|short|compact|terse)\b`)

func (c *checkTE8) Run(ctx context.Context, input *Input) *Result {
	idx := input.GetIndex()
	if idx == nil {
		return SkipResult(c, "no command tree available")
	}

	if idx.HasFlag(conciseFlagNames...) {
		return PassResult(c, "found concise output flag (e.g. --brief, --concise, --short)")
	}

	// Check for format enum values like --output=short or --format=brief
	for _, hit := range idx.FindFlagAll(jsonOutputFlagNames...) {
		for _, v := range hit.Flag.EnumValues {
			lower := strings.ToLower(v)
			for _, name := range conciseFlagNames {
				if lower == name {
					return PassResult(c, fmt.Sprintf("found concise format value %q on %s flag", v, flagDisplay(hit.Flag)))
				}
			}
		}
	}

	// Check output-format flag descriptions, e.g. "Output format: json|brief".
	for _, hit := range idx.FindFlagAll(jsonOutputFlagNames...) {
		if !isFormatFlag(hit.Flag) {
			continue
		}
		if m := conciseDescRe.FindString(hit.Flag.Description); m != "" {
			return PassResult(c, fmt.Sprintf("found concise format %q in %s flag description", m, flagDisplay(hit.Flag)))
		}
	}

	// No data-producing commands means concise mode isn't applicable
	if len(idx.ListLike()) == 0 && len(idx.Mutating()) == 0 {
		return SkipResult(c, "no data-producing commands detected; concise mode not applicable")
	}

	return FailResult(c, "no --brief, --concise, or --short flag found")
}
