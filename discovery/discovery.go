package discovery

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/Camil-H/cli-agent-lint/probe"
)

// Maximum parallel --help invocations during subcommand discovery.
const defaultDiscoveryConcurrency = 8

type Flag struct {
	Name        string
	ShortName   string
	Description string
	ValueType   string   // e.g. "string", "bool", "int"
	EnumValues  []string // e.g. ["json", "text"]
	Required    bool
	// Negatable is true when help shows the flag as --[no-]name, meaning both
	// --name and --no-name are accepted. Name holds the positive form.
	Negatable bool
}

type Command struct {
	Name           string
	FullPath       []string // e.g. ["git", "remote", "add"]
	Description    string
	RawHelp        string
	Flags          []*Flag
	InheritedFlags []*Flag
	Subcommands    []*Command
	IsMutating     bool
	IsDestructive  bool
	IsListLike     bool
	IsReadOnly     bool
}

// HasFlag returns true if the command has a flag matching any of the given
// names (long without --, or short without -).
func (c *Command) HasFlag(names ...string) bool {
	return c.FindFlag(names...) != nil
}

func (c *Command) FindFlag(names ...string) *Flag {
	for _, f := range c.Flags {
		for _, n := range names {
			if f.Name == n || f.ShortName == n {
				return f
			}
		}
	}
	for _, f := range c.InheritedFlags {
		for _, n := range names {
			if f.Name == n || f.ShortName == n {
				return f
			}
		}
	}
	return nil
}

// Walk calls fn for this command and all descendants depth-first.
func (c *Command) Walk(fn func(*Command)) {
	fn(c)
	for _, sub := range c.Subcommands {
		sub.Walk(fn)
	}
}

type CommandTree struct {
	Root            *Command
	TargetPath      string
	DiscoveryErrors []error
}

type DiscoverOpts struct {
	MaxDepth    int      // default 5
	MaxCommands int      // max total subcommands to discover; 0 defaults to 1000
	Subcommands []string // only discover these top-level subcommands
}

// Discover builds a CommandTree by recursively running --help on the target.
// defaultMaxCommands is the maximum number of subcommands to discover.
const defaultMaxCommands = 1000

func Discover(ctx context.Context, p *probe.Prober, opts DiscoverOpts) (*CommandTree, error) {
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = 5
	}
	if opts.MaxCommands <= 0 {
		opts.MaxCommands = defaultMaxCommands
	}

	tree := &CommandTree{
		TargetPath: p.TargetPath(),
	}

	result, err := p.RunHelp(ctx)
	if err != nil {
		return nil, fmt.Errorf("running --help on target: %w", err)
	}

	helpText := helpTextOf(result)

	rootName := filepath.Base(p.TargetPath())
	root := ParseHelpOutput(helpText, rootName)
	root.FullPath = []string{rootName}
	root.RawHelp = helpText

	if len(opts.Subcommands) > 0 {
		filtered := make([]*Command, 0, len(opts.Subcommands))
		for _, sub := range root.Subcommands {
			for _, name := range opts.Subcommands {
				if sub.Name == name {
					filtered = append(filtered, sub)
					break
				}
			}
		}
		root.Subcommands = filtered
	}

	tree.Root = root
	var cmdCount atomic.Int32
	discoverSubcommands(ctx, p, root, 1, opts.MaxDepth, opts.MaxCommands, &cmdCount, tree)

	return tree, nil
}

func discoverSubcommands(ctx context.Context, p *probe.Prober, parent *Command, depth, maxDepth, maxCommands int, cmdCount *atomic.Int32, tree *CommandTree) {
	if depth >= maxDepth {
		return
	}

	type subResult struct {
		sub      *Command
		helpText string
		parsed   *Command
		err      error
	}

	// Skip help/completion subcommands.
	toProcess := make([]*Command, 0, len(parent.Subcommands))
	for _, sub := range parent.Subcommands {
		fp := make([]string, 0, len(parent.FullPath)+1)
		sub.FullPath = append(append(fp, parent.FullPath...), sub.Name)
		if sub.Name == "help" || sub.Name == "completion" || sub.Name == "completions" {
			continue
		}
		toProcess = append(toProcess, sub)
	}

	results := make([]subResult, len(toProcess))
	var wg sync.WaitGroup
	sem := make(chan struct{}, defaultDiscoveryConcurrency)

	for i, sub := range toProcess {
		// Check command count limit before launching each goroutine.
		if int(cmdCount.Add(1)) > maxCommands {
			tree.DiscoveryErrors = append(tree.DiscoveryErrors,
				fmt.Errorf("discovery limit reached: exceeded %d commands", maxCommands))
			break
		}

		wg.Add(1)
		go func(i int, sub *Command) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			args := make([]string, 0, len(sub.FullPath))
			args = append(args, sub.FullPath[1:]...)
			result, err := p.RunHelp(ctx, args...)
			if err != nil {
				results[i] = subResult{sub: sub, err: fmt.Errorf("help %s: %w", strings.Join(sub.FullPath, " "), err)}
				return
			}

			helpText := helpTextOf(result)
			parsed := ParseHelpOutput(helpText, sub.Name)

			// Some CLIs answer "<cmd> --help" with a one-line usage that points
			// at "<prog> help <cmd>" (e.g. go). Follow that pointer once.
			if len(parsed.Flags) == 0 && len(parsed.Subcommands) == 0 && pointsToHelpCommand(helpText, sub.FullPath[1:]) {
				alt, altErr := p.Run(ctx, probe.Opts{Args: append([]string{"help"}, sub.FullPath[1:]...)})
				if altErr == nil && !alt.TimedOut && alt.ExitCode == 0 {
					if altText := helpTextOf(alt); strings.TrimSpace(altText) != "" {
						helpText = altText
						parsed = ParseHelpOutput(helpText, sub.Name)
					}
				}
			}
			results[i] = subResult{sub: sub, helpText: helpText, parsed: parsed}
		}(i, sub)
	}
	wg.Wait()

	// Apply results sequentially (safe mutation of tree).
	for _, r := range results {
		if r.err != nil {
			tree.DiscoveryErrors = append(tree.DiscoveryErrors, r.err)
			continue
		}
		if r.parsed == nil {
			continue
		}
		r.sub.RawHelp = r.helpText
		r.sub.Flags = mergeFlags(r.sub.Flags, r.parsed.Flags)
		r.sub.InheritedFlags = r.parsed.InheritedFlags
		r.sub.Subcommands = r.parsed.Subcommands
		r.sub.Description = firstNonEmpty(r.sub.Description, r.parsed.Description)
		classifyCommand(r.sub)
	}

	// Recurse sequentially — depth adds complexity to parallelize safely.
	for _, r := range results {
		if r.err == nil && r.parsed != nil {
			discoverSubcommands(ctx, p, r.sub, depth+1, maxDepth, maxCommands, cmdCount, tree)
		}
	}
}

// helpTextOf returns the help text from a probe result: stdout, or stderr when
// stdout is empty, with terminal overstrike formatting removed.
func helpTextOf(result *probe.Result) string {
	text := result.StdoutStr()
	if text == "" {
		text = result.StderrStr()
	}
	return StripOverstrike(text)
}

// StripOverstrike removes backspace overstrike sequences that man-page style
// help uses for bold ("N\bN") and underline ("_\bN"), like `col -b`.
func StripOverstrike(s string) string {
	if !strings.Contains(s, "\b") {
		return s
	}
	var out []rune
	for _, r := range s {
		if r == '\b' {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// pointsToHelpCommand reports whether help text redirects to a
// "<prog> help <subpath>" command, as in "Run 'go help build' for details."
func pointsToHelpCommand(helpText string, subPath []string) bool {
	if len(subPath) == 0 {
		return false
	}
	want := "help " + strings.ToLower(strings.Join(subPath, " "))
	return strings.Contains(strings.ToLower(helpText), want)
}

// ParseHelpOutput parses CLI help text and extracts commands and flags.
// Handles Cobra, Click/Typer, argparse, and Clap formats.
func ParseHelpOutput(helpText string, name string) *Command {
	cmd := &Command{Name: name}
	lines := strings.Split(helpText, "\n")

	cmd.Description = extractDescription(lines)

	var currentSection string
	var sectionLines []string

	flushSection := func() {
		// Flag sections are checked first: a heading such as "The build flags
		// are shared by the build, clean, ... commands:" (go help build) names
		// both, and its lines are flags.
		switch {
		case isFlagSection(currentSection):
			inherited := strings.Contains(strings.ToLower(currentSection), "global") ||
				strings.Contains(strings.ToLower(currentSection), "inherited") ||
				strings.Contains(strings.ToLower(currentSection), "persistent")
			flags := parseFlagLines(sectionLines)
			if inherited {
				cmd.InheritedFlags = append(cmd.InheritedFlags, flags...)
			} else {
				cmd.Flags = append(cmd.Flags, flags...)
			}
		case isCommandSection(currentSection):
			cmd.Subcommands = append(cmd.Subcommands, parseCommandLines(sectionLines)...)
		case isSubcommandBraceSection(currentSection):
			cmd.Subcommands = append(cmd.Subcommands, parseBraceSubcommands(currentSection)...)
		}
		sectionLines = nil
	}

	prevLine := "" // previous line, raw; "" after a blank line
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if isSectionHeaderLine(line) {
			header := trimmed
			// A heading can wrap: "The build flags are shared by the build,
			// clean, ... run,\nand test commands:" (go help build). Join an
			// unindented prose line directly above it so the heading is
			// classified by its full text, and drop that line from the
			// previous section.
			// Only a heading that starts lowercase is treated as the end of a
			// wrapped sentence; "Manage feature flags\nCommands:" stays as is.
			if prevLine != "" && prevLine[0] != ' ' && prevLine[0] != '\t' &&
				unicode.IsLower([]rune(trimmed)[0]) && !isSectionHeaderLine(prevLine) {
				header = strings.TrimSpace(prevLine) + " " + trimmed
				if n := len(sectionLines); n > 0 && sectionLines[n-1] == prevLine {
					sectionLines = sectionLines[:n-1]
				}
			}
			flushSection()
			currentSection = header
			prevLine = line
			continue
		}
		prevLine = line
		if trimmed == "" {
			prevLine = ""
		}

		if currentSection != "" {
			if trimmed == "" {
				continue
			}
			sectionLines = append(sectionLines, line)
		}
	}
	flushSection()

	cmd.Flags = append(cmd.Flags, parseUsageFlags(lines)...)
	cmd.Flags = deduplicateFlags(cmd.Flags)

	classifyCommand(cmd)
	return cmd
}

// --- Section detection ---

var sectionHeaderRe = regexp.MustCompile(`^[A-Z][A-Za-z /\-]+:?\s*$`)

// isSectionHeaderLine reports whether a raw (untrimmed) help line starts a
// section. Unindented lines use the general rules. Indented lines only count
// when they end with ":" and name a known section; otherwise a wrapped
// description such as "      API token" would be taken for a heading and the
// flags after it lost.
func isSectionHeaderLine(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if raw[0] != ' ' && raw[0] != '\t' {
		return isSectionHeader(trimmed)
	}
	// Indented headings must also look like headings: start with a capital
	// and be short. Man-page prose such as "commands to add the commits:"
	// must not start a command section.
	if !strings.HasSuffix(trimmed, ":") || !unicode.IsUpper([]rune(trimmed)[0]) || len(strings.Fields(trimmed)) > 4 {
		return false
	}
	return isCommandSection(trimmed) || isFlagSection(trimmed) || isSubcommandBraceSection(trimmed)
}

func isSectionHeader(line string) bool {
	if line == "" {
		return false
	}
	// Must end with ":" or be all-caps style.
	if strings.HasSuffix(line, ":") || sectionHeaderRe.MatchString(line) {
		return true
	}
	return false
}

func isCommandSection(header string) bool {
	h := strings.ToLower(strings.TrimRight(header, ": "))
	for _, kw := range []string{"available commands", "commands", "subcommands", "positional arguments", "available services"} {
		if strings.Contains(h, kw) {
			return true
		}
	}
	return false
}

func isFlagSection(header string) bool {
	h := strings.ToLower(strings.TrimRight(header, ": "))
	for _, kw := range []string{"flags", "options", "optional arguments", "global flags", "inherited flags", "persistent flags"} {
		if strings.Contains(h, kw) {
			return true
		}
	}
	return false
}

func isSubcommandBraceSection(header string) bool {
	return strings.Contains(header, "{") && strings.Contains(header, "}")
}

// --- Command parsing ---

// commandLineRe matches "  name   description", indented by 2+ spaces or a
// tab (go uses a single tab).
var commandLineRe = regexp.MustCompile(`^(?:\t|\s{2,})(\S+)\s+(.*)$`)

// bulletCommandRe matches man-page style bullet entries such as
// "       o accessanalyzer" (aws), optionally followed by a description.
var bulletCommandRe = regexp.MustCompile(`^\s+(?:o|\*|•|-)\s+([A-Za-z0-9][\w.:-]*)(?:\s+(.*))?$`)

// indentWidth returns the visual indent of line, counting a tab as 8 columns.
func indentWidth(line string) int {
	w := 0
	for _, r := range line {
		switch r {
		case ' ':
			w++
		case '\t':
			w += 8 - w%8
		default:
			return w
		}
	}
	return w
}

func parseCommandLines(lines []string) []*Command {
	// Entries sit at the section's smallest indent; deeper lines are wrapped
	// descriptions (man-page definition lists put them on the next lines).
	minIndent := -1
	for _, line := range lines {
		if !bulletCommandRe.MatchString(line) && !commandLineRe.MatchString(line) {
			continue
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "{") || (strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "- ")) {
			continue // argparse "{a,b}" group line or a flag, not an entry
		}
		if w := indentWidth(line); minIndent < 0 || w < minIndent {
			minIndent = w
		}
	}

	var cmds []*Command
	for _, line := range lines {
		if indentWidth(line) != minIndent {
			continue
		}
		if b := bulletCommandRe.FindStringSubmatch(line); b != nil {
			cmds = append(cmds, &Command{Name: b[1], Description: strings.TrimSpace(b[2])})
			continue
		}
		m := commandLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := strings.TrimRight(m[1], ":")
		desc := strings.TrimSpace(m[2])
		if strings.HasPrefix(name, "-") {
			continue
		}
		cmds = append(cmds, &Command{
			Name:        name,
			Description: desc,
		})
	}
	return cmds
}

func parseBraceSubcommands(header string) []*Command {
	start := strings.Index(header, "{")
	end := strings.Index(header, "}")
	if start < 0 || end < 0 || end <= start {
		return nil
	}
	inner := header[start+1 : end]
	parts := strings.Split(inner, ",")
	var cmds []*Command
	for _, p := range parts {
		name := strings.TrimSpace(p)
		if name != "" {
			cmds = append(cmds, &Command{Name: name})
		}
	}
	return cmds
}

// --- Flag parsing ---
//
// A flag line is split into a "spec" (flags and value placeholders) and a
// description. The spec ends at the first run of two or more spaces or a tab,
// which is how Cobra, Click, argparse and Clap all align descriptions. The
// spec is then tokenised (commas, spaces and "/" separate tokens, except
// inside {}, [] or <>), so all of these forms are understood:
//
//	-o, --output string            Cobra/pflag
//	-o FORMAT, --output FORMAT     argparse, short form first
//	-o {json,text}, --output {json,text}
//	--yes, -y                      long form first
//	--[no-]color                   negatable
//	--debug / --no-debug           Click boolean pair
//	--format [json|text]           Click choice
//	--output=<FORMAT>, -c <FILE>   Clap, docopt

func parseFlagLines(lines []string) []*Flag {
	var flags []*Flag
	for _, line := range lines {
		f := parseFlagLine(line)
		if f != nil {
			flags = append(flags, f)
		}
	}
	return flags
}

func parseFlagLine(line string) *Flag {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "-") {
		return nil
	}

	spec, desc, hasGap := splitSpecAndDescription(trimmed)
	tokens := tokenizeFlagSpec(spec)

	f := &Flag{}
	consumed := 0 // number of tokens that belong to the flag spec
	prevWasFlag := false
	for i, tok := range tokens {
		if isFlagToken(tok) {
			applyFlagToken(f, tok)
			consumed = i + 1
			prevWasFlag = true
			continue
		}
		// Not a flag: either a value placeholder or the start of the
		// description (when the help uses a single space before it). A bare
		// word only counts as a value directly after a flag.
		loose := hasGap && prevWasFlag
		prevWasFlag = false
		if consumed == i && looksLikePlaceholder(tok, loose) {
			if f.ValueType == "" {
				f.ValueType = tok
			}
			consumed = i + 1
			continue
		}
		break
	}

	if f.Name == "" && f.ShortName == "" {
		return nil
	}

	if consumed < len(tokens) {
		// Leftover spec text is really the start of the description.
		lead := strings.Join(tokens[consumed:], " ")
		if desc == "" {
			desc = lead
		} else {
			desc = lead + " " + desc
		}
	}
	f.Description = strings.TrimSpace(desc)

	if f.ValueType != "" {
		f.EnumValues = parsePlaceholderEnum(f.ValueType)
		f.ValueType = stripPlaceholderBrackets(f.ValueType)
	}
	if len(f.EnumValues) == 0 {
		f.EnumValues = parseEnumFromDesc(f.Description)
	}
	return f
}

// splitSpecAndDescription splits at the first tab or run of 2+ spaces that is
// outside brackets. hasGap reports whether such a separator was found.
func splitSpecAndDescription(s string) (spec, desc string, hasGap bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '{', '[', '<':
			depth++
		case '}', ']', '>':
			if depth > 0 {
				depth--
			}
		case '\t', ' ':
			if depth > 0 {
				continue
			}
			if c == '\t' || (i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\t')) {
				return s[:i], strings.TrimSpace(s[i:]), true
			}
		}
	}
	return s, "", false
}

// tokenizeFlagSpec splits a flag spec on whitespace, commas and "/" outside
// of {}, [] and <>. "=" stays attached to its flag (--out=FILE) and is split
// later. A "/" splits only when it separates flags (-f/--flag, --a / --no-a).
func tokenizeFlagSpec(spec string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	depth := 0
	for i := 0; i < len(spec); i++ {
		c := spec[i]
		switch {
		case c == '{' || c == '[' || c == '<':
			depth++
		case (c == '}' || c == ']' || c == '>') && depth > 0:
			depth--
		case depth == 0 && (c == ' ' || c == '\t' || c == ','):
			flush()
			continue
		case depth == 0 && c == '/' && (i+1 >= len(spec) || spec[i+1] == '-' || spec[i+1] == ' '):
			flush()
			continue
		}
		cur.WriteByte(c)
	}
	flush()
	return tokens
}

func isFlagToken(tok string) bool {
	return len(tok) >= 2 && tok[0] == '-' && tok != "--" && isFlagNameStart(strings.TrimLeft(tok, "-"))
}

func isFlagNameStart(s string) bool {
	if strings.HasPrefix(s, "[no-]") {
		return true
	}
	if s == "" {
		return false
	}
	c := s[0]
	return c == '?' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// applyFlagToken records a single "-x", "--name", "--name=VALUE",
// "--name[=VALUE]" or "--[no-]name" token on f. The first long name and the
// first short name win; a later "--no-<name>" marks f as negatable.
func applyFlagToken(f *Flag, tok string) {
	long := strings.HasPrefix(tok, "--")
	body := strings.TrimLeft(tok, "-")

	negatable := false
	if strings.HasPrefix(body, "[no-]") {
		negatable = true
		body = body[len("[no-]"):]
	}

	name, value := body, ""
	if idx := strings.IndexAny(body, "=[<{"); idx >= 0 {
		name, value = body[:idx], body[idx:]
		value = strings.TrimPrefix(value, "=")
		if strings.HasPrefix(value, "[=") && strings.HasSuffix(value, "]") {
			value = value[2 : len(value)-1] // --name[=VALUE]
		}
	}
	if name == "" {
		return
	}

	switch {
	case long || len(name) > 1:
		// Single-dash multi-letter flags (Go's flag package: "-name string")
		// are long names in all but syntax.
		if f.Name == "" {
			f.Name = name
		} else if name == "no-"+f.Name {
			negatable = true
		}
	default:
		if f.ShortName == "" {
			f.ShortName = name
		}
	}
	if negatable {
		f.Negatable = true
	}
	if value != "" && f.ValueType == "" {
		f.ValueType = value
	}
}

var (
	upperPlaceholderRe = regexp.MustCompile(`^[A-Z][A-Z0-9_\-]*(\.\.\.)?$`)
	simpleWordRe       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_\-]*$`)
	enumValueRe        = regexp.MustCompile(`^[A-Za-z0-9_.+\-]+$`)
)

// looksLikePlaceholder reports whether tok is a value placeholder rather than
// the first word of a description. When the help text separates the spec from
// the description with a wide gap, any single word in the spec is a value
// (e.g. Cobra's "--since time"); otherwise only unambiguous forms count.
func looksLikePlaceholder(tok string, inSpec bool) bool {
	switch tok[0] {
	case '<', '[', '{':
		return true
	}
	if strings.Contains(tok, "|") || upperPlaceholderRe.MatchString(tok) || looksLikeValueType(tok) {
		return true
	}
	return inSpec && simpleWordRe.MatchString(tok)
}

func stripPlaceholderBrackets(s string) string {
	if len(s) >= 2 && (s[0] == '<' && s[len(s)-1] == '>' || s[0] == '[' && s[len(s)-1] == ']') {
		return s[1 : len(s)-1]
	}
	return s
}

// parsePlaceholderEnum extracts choices from a value placeholder:
// "{json,text}", "[json|text]", "<json|text>" or "json|text|short".
func parsePlaceholderEnum(placeholder string) []string {
	if vals := parseEnumValues(placeholder); vals != nil {
		return vals
	}
	inner := stripPlaceholderBrackets(placeholder)
	if !strings.Contains(inner, "|") {
		return nil
	}
	var vals []string
	for _, p := range strings.Split(inner, "|") {
		v := strings.TrimSpace(p)
		if !enumValueRe.MatchString(v) {
			return nil
		}
		vals = append(vals, v)
	}
	return vals
}

func looksLikeValueType(s string) bool {
	upper := strings.ToUpper(s)
	for _, t := range []string{"STRING", "INT", "BOOL", "FLOAT", "DURATION", "FILE", "PATH", "URL", "FORMAT"} {
		if upper == t {
			return true
		}
	}
	return false
}

var enumRe = regexp.MustCompile(`\{([^}]+)\}`)
var usageFlagRe = regexp.MustCompile(`--(\[no-\])?([a-zA-Z0-9][a-zA-Z0-9\-_]*)`)

func parseEnumValues(s string) []string {
	m := enumRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	parts := strings.Split(m[1], ",")
	var vals []string
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v != "" {
			vals = append(vals, v)
		}
	}
	return vals
}

func parseEnumFromDesc(desc string) []string {
	return parseEnumValues(desc)
}

func parseUsageFlags(lines []string) []*Flag {
	var flags []*Flag
	for _, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		if !strings.HasPrefix(lower, "usage:") && !strings.HasPrefix(lower, "usage :") {
			continue
		}
		matches := usageFlagRe.FindAllStringSubmatch(line, -1)
		for _, m := range matches {
			flags = append(flags, &Flag{Name: m[2], Negatable: m[1] != ""})
		}
		break
	}
	return flags
}

func deduplicateFlags(flags []*Flag) []*Flag {
	seen := make(map[string]bool, len(flags))
	result := make([]*Flag, 0, len(flags))
	for _, f := range flags {
		key := f.Name
		if key == "" {
			key = f.ShortName
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, f)
	}
	return result
}

// --- Description extraction ---

func extractDescription(lines []string) string {
	var desc []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(desc) > 0 {
				break
			}
			continue
		}
		// Stop at section headers or usage lines.
		if isSectionHeader(trimmed) || strings.HasPrefix(strings.ToLower(trimmed), "usage") {
			break
		}
		desc = append(desc, trimmed)
	}
	return strings.Join(desc, " ")
}

// --- Command classification ---

var mutatingNames = regexp.MustCompile(`^(create|delete|update|set|remove|add|modify|push|put|post|patch|destroy|rm|write|drop|insert|apply|install|uninstall)$`)
var destructiveNames = regexp.MustCompile(`^(delete|destroy|rm|remove|drop|uninstall|purge)$`)
var listLikeNames = regexp.MustCompile(`^(list|ls|search|find|query)$`)
var readOnlyNames = regexp.MustCompile(`^(list|ls|search|find|query|get|show|view|describe|inspect|status|info|cat|read|dump|export|print|check|verify|validate|diff|log|history|whoami)$`)

func classifyCommand(cmd *Command) {
	lower := strings.ToLower(cmd.Name)
	cmd.IsMutating = mutatingNames.MatchString(lower)
	cmd.IsDestructive = destructiveNames.MatchString(lower)
	cmd.IsListLike = listLikeNames.MatchString(lower)
	cmd.IsReadOnly = readOnlyNames.MatchString(lower)
}

func mergeFlags(existing, parsed []*Flag) []*Flag {
	if len(existing) == 0 {
		return parsed
	}
	if len(parsed) == 0 {
		return existing
	}
	combined := make([]*Flag, 0, len(existing)+len(parsed))
	combined = append(combined, existing...)
	combined = append(combined, parsed...)
	return deduplicateFlags(combined)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
