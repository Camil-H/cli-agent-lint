package discovery

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Camil-H/cli-agent-lint/probe"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "help", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func subcommandNames(cmd *Command) map[string]bool {
	names := make(map[string]bool, len(cmd.Subcommands))
	for _, s := range cmd.Subcommands {
		names[s.Name] = true
	}
	return names
}

func flagByName(cmd *Command, name string) *Flag {
	for _, f := range cmd.Flags {
		if f.Name == name || f.ShortName == name {
			return f
		}
	}
	return nil
}

// go --help lists commands under "The commands are:" indented by one tab.
func TestParseHelpOutput_GoTabIndentedCommands(t *testing.T) {
	cmd := ParseHelpOutput(readFixture(t, "go-root.txt"), "go")
	got := subcommandNames(cmd)
	for _, want := range []string{"bug", "build", "mod", "test", "vet"} {
		if !got[want] {
			t.Errorf("missing subcommand %q (got %v)", want, got)
		}
	}
	// "Additional help topics:" entries are not commands.
	for _, topic := range []string{"buildconstraint", "gopath", "modules"} {
		if got[topic] {
			t.Errorf("help topic %q parsed as a subcommand", topic)
		}
	}
}

// aws --help is a man page with backspace overstrike and bullet lists.
func TestParseHelpOutput_AwsManPage(t *testing.T) {
	raw := readFixture(t, "aws-root.txt")
	if StripOverstrike(raw) == raw {
		t.Fatal("fixture should contain overstrike sequences")
	}
	cmd := ParseHelpOutput(StripOverstrike(raw), "aws")

	got := subcommandNames(cmd)
	for _, want := range []string{"abuse-signal", "accessanalyzer", "account", "acm"} {
		if !got[want] {
			t.Errorf("missing service %q (got %v)", want, got)
		}
	}
	// aws flag lines ("--debug (boolean)" with the description on following
	// lines) are not parsed yet; that is tracked separately.
}

func TestStripOverstrike(t *testing.T) {
	cases := map[string]string{
		"N\bNA\bAM\bME\bE":  "NAME",
		"_\bf_\bi_\bl_\be":  "file",
		"+\bo acm":          "o acm",
		"plain text, no bs": "plain text, no bs",
	}
	for in, want := range cases {
		if got := StripOverstrike(in); got != want {
			t.Errorf("StripOverstrike(%q) = %q, want %q", in, got, want)
		}
	}
}

// An indented, capitalised description line must not start a new section and
// swallow the flags that follow it.
func TestParseHelpOutput_IndentedDescriptionIsNotAHeading(t *testing.T) {
	help := `Usage: tool [flags]

Flags:
  --token string   Token used for the
      API token
  --verbose        Verbose output
  --region string  Region
`
	cmd := ParseHelpOutput(help, "tool")
	for _, want := range []string{"token", "verbose", "region"} {
		if flagByName(cmd, want) == nil {
			t.Errorf("missing flag --%s after wrapped description; flags: %+v", want, cmd.Flags)
		}
	}
}

func TestParseHelpOutput_IndentedKnownHeadingStillCounts(t *testing.T) {
	help := `tool - does things

  Commands:
    run    Run it
    stop   Stop it
`
	got := subcommandNames(ParseHelpOutput(help, "tool"))
	if !got["run"] || !got["stop"] {
		t.Errorf("indented 'Commands:' heading should still be parsed; got %v", got)
	}
}

func TestPointsToHelpCommand(t *testing.T) {
	usage := readFixture(t, "go-build-usage.txt")
	if !pointsToHelpCommand(usage, []string{"build"}) {
		t.Errorf("go build usage should point to 'go help build'")
	}
	if pointsToHelpCommand(usage, []string{"test"}) {
		t.Errorf("must only match the subcommand being discovered")
	}
	if pointsToHelpCommand("Usage: tool run [flags]", []string{"run"}) {
		t.Errorf("plain usage must not count as a redirect")
	}
}

// Discover follows "Run '<prog> help <cmd>'" when "<cmd> --help" only prints
// a usage line, as go does.
func TestDiscover_FollowsHelpCommandRedirect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	script := `#!/bin/sh
case "$*" in
  "--help")
    printf 'Gotool manages things.\n\nThe commands are:\n\n\tbuild       compile packages\n\tclean       remove objects\n'
    ;;
  "build --help")
    printf "usage: gotool build [-o output]\nRun 'gotool help build' for details.\n"
    ;;
  "help build")
    printf 'usage: gotool build [-o output]\n\nThe build flags are:\n\n\t-o file\n\t\twrite output to file\n\t-race\n\t\tenable race detection\n'
    ;;
  *)
    printf 'usage: gotool %s\n' "$*"
    ;;
esac
`
	path := filepath.Join(t.TempDir(), "gotool")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := probe.New(path, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Discover(context.Background(), p, DiscoverOpts{})
	if err != nil {
		t.Fatal(err)
	}

	var build *Command
	for _, s := range tree.Root.Subcommands {
		if s.Name == "build" {
			build = s
		}
	}
	if build == nil {
		t.Fatalf("build subcommand not discovered; got %v", subcommandNames(tree.Root))
	}
	if flagByName(build, "o") == nil || flagByName(build, "race") == nil {
		t.Errorf("flags from 'gotool help build' not discovered: %+v", build.Flags)
	}
	if want := "The build flags are"; !strings.Contains(build.RawHelp, want) {
		t.Errorf("RawHelp should come from 'help build'; got %q", build.RawHelp)
	}
}

// "go help build" has a heading naming both flags and commands; its lines
// are flags, not subcommands.
func TestParseHelpOutput_GoHelpBuildFlagsNotCommands(t *testing.T) {
	cmd := ParseHelpOutput(readFixture(t, "go-help-build.txt"), "build")
	if len(cmd.Subcommands) != 0 {
		t.Errorf("expected no subcommands, got %v", subcommandNames(cmd))
	}
	for _, want := range []string{"a", "n", "race"} {
		if flagByName(cmd, want) == nil {
			t.Errorf("missing flag -%s", want)
		}
	}
}

func TestParseHelpOutput_DescriptionAboveHeadingNotJoined(t *testing.T) {
	help := `Manage feature flags
Commands:
  list    List flags
  set     Set a flag
`
	got := subcommandNames(ParseHelpOutput(help, "flagctl"))
	if !got["list"] || !got["set"] {
		t.Errorf("expected list/set commands, got %v", got)
	}
}

func TestParseHelpOutput_ManPageDefinitionList(t *testing.T) {
	// git history --help style: entries with descriptions on deeper lines,
	// plus indented prose ending in ":" that is not a heading.
	help := `COMMANDS
       The following commands are available to rewrite history in different
       ways:

       drop <commit>
           Remove the specified commit from the history. All descendants of
           the commit are replayed directly onto its parent.

       fixup <commit>
           Apply the currently staged changes to the specified commit.

DESCRIPTION
       issue the following commands to add the commits:

           git bisect start
`
	got := subcommandNames(ParseHelpOutput(help, "history"))
	if !got["drop"] || !got["fixup"] {
		t.Errorf("expected drop and fixup, got %v", got)
	}
	for _, bogus := range []string{"Remove", "Apply", "the", "git", "ways:"} {
		if got[bogus] {
			t.Errorf("prose %q parsed as a subcommand (got %v)", bogus, got)
		}
	}
}

func TestParseHelpOutput_DashBulletCommands(t *testing.T) {
	help := `Commands:
  - init   Create a project
  - build  Build it
`
	got := subcommandNames(ParseHelpOutput(help, "tool"))
	if !got["init"] || !got["build"] {
		t.Errorf("expected init and build, got %v", got)
	}
}

func inheritedFlag(cmd *Command, name string) *Flag {
	for _, f := range cmd.InheritedFlags {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// aws man-page options: "(type)" after the flag and the description on the
// following lines.
func TestParseHelpOutput_AwsOptions(t *testing.T) {
	help := `GLOBAL OPTIONS
       --debug (boolean)

       Turn on debug logging.

       --output (string)

       The formatting style for command output.

       o json

       o text

       o table

       --endpoint-url (string)

       Override command's default URL with the given URL.
`
	cmd := ParseHelpOutput(help, "aws")
	debug := inheritedFlag(cmd, "debug")
	if debug == nil || debug.ValueType != "boolean" || debug.Description != "Turn on debug logging." {
		t.Errorf("--debug: got %+v", debug)
	}
	out := inheritedFlag(cmd, "output")
	if out == nil || out.ValueType != "string" || !strings.Contains(out.Description, "o json o text o table") {
		t.Errorf("--output: got %+v", out)
	}
	if ep := inheritedFlag(cmd, "endpoint-url"); ep == nil || strings.Contains(ep.Description, "json") {
		t.Errorf("--endpoint-url description must not absorb --output's: %+v", ep)
	}
}

func TestParseFlagLines_WrappedDescriptionAndFooter(t *testing.T) {
	help := `options:
  -h, --help            show this help message and exit
  --format FORMAT       output format, one of
                        json or text

Report bugs to example.org with --format json output attached.
`
	cmd := ParseHelpOutput(help, "tool")
	f := flagByName(cmd, "format")
	if f == nil || f.Description != "output format, one of json or text" {
		t.Errorf("--format: got %+v", f)
	}
}

func TestCommandsFromUsageLines_Brew(t *testing.T) {
	cmds := commandsFromUsageLines(readFixture(t, "brew-root.txt"), "brew")
	got := make(map[string]bool)
	for _, c := range cmds {
		got[c.Name] = true
	}
	for _, want := range []string{"search", "install", "upgrade", "uninstall", "list", "doctor", "commands"} {
		if !got[want] {
			t.Errorf("missing %q (got %v)", want, got)
		}
	}
	if got["help"] {
		t.Errorf("help must be excluded")
	}
}

func TestCommandsFromUsageLines_Guards(t *testing.T) {
	cases := map[string]string{
		"single usage line":   "Usage:\n  tool convert FILE\n",
		"placeholders only":   "Usage:\n  tool [OPTIONS] FILE\n  tool <input>\n",
		"flags only":          "Usage:\n  tool --verbose\n  tool -h\n",
		"other program lines": "Examples:\n  git status\n  git log\n",
	}
	for name, help := range cases {
		if cmds := commandsFromUsageLines(help, "tool"); cmds != nil {
			t.Errorf("%s: expected no commands, got %d", name, len(cmds))
		}
	}
}

// writeFanoutCLI writes a fake CLI whose root lists n commands (c000...),
// each with k subcommands (s0...).
func writeFanoutCLI(t *testing.T, n, k int) string {
	t.Helper()
	script := `#!/bin/sh
n=` + strconv.Itoa(n) + `; k=` + strconv.Itoa(k) + `
if [ "$1" = "--help" ]; then
  printf 'Available Commands:\n'
  i=0; while [ $i -lt $n ]; do printf '  c%03d   command %d\n' $i $i; i=$((i+1)); done
  exit 0
fi
if [ "$2" = "--help" ]; then
  printf 'Available Commands:\n'
  j=0; while [ $j -lt $k ]; do printf '  s%d   sub %d\n' $j $j; j=$((j+1)); done
  printf '\nFlags:\n  --verbose   Verbose\n'
  exit 0
fi
printf 'Flags:\n  --yes   Skip prompts\n'
`
	path := filepath.Join(t.TempDir(), "fanout")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDiscover_SamplesLargeFanoutAndDropsUninspected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	p, err := probe.New(writeFanoutCLI(t, 100, 3), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Discover(context.Background(), p, DiscoverOpts{})
	if err != nil {
		t.Fatal(err)
	}
	root := tree.Root
	if len(root.Subcommands) != maxHelpPerParent || root.OmittedSubcommands != 100-maxHelpPerParent {
		t.Errorf("root: kept %d, omitted %d; want %d and %d",
			len(root.Subcommands), root.OmittedSubcommands, maxHelpPerParent, 100-maxHelpPerParent)
	}
	// Sampled evenly, not just the first 40.
	if last := root.Subcommands[len(root.Subcommands)-1].Name; last < "c090" {
		t.Errorf("sample should span the list, last kept is %s", last)
	}
	// Every command left in the tree had its help read.
	root.Walk(func(c *Command) {
		if c != root && c.RawHelp == "" {
			t.Errorf("%v is in the tree without help", c.FullPath)
		}
	})
	if tree.Omitted != 100-maxHelpPerParent {
		t.Errorf("tree.Omitted = %d", tree.Omitted)
	}
}

func TestDiscover_BudgetSpreadAcrossParents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	p, err := probe.New(writeFanoutCLI(t, 10, 5), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// 10 top-level calls, then 20 of the 50 second-level calls.
	tree, err := Discover(context.Background(), p, DiscoverOpts{MaxCommands: 30})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range tree.Root.Subcommands {
		if len(c.Subcommands) != 2 || c.OmittedSubcommands != 3 {
			t.Errorf("%s: kept %d omitted %d; want 2 kept, 3 omitted (budget spread evenly)",
				c.Name, len(c.Subcommands), c.OmittedSubcommands)
		}
	}
	if tree.Omitted != 30 {
		t.Errorf("tree.Omitted = %d, want 30", tree.Omitted)
	}
}

func TestParseFlagLine_RepeatableDots(t *testing.T) {
	f := parseFlagLine("  -q, --quiet...   Use quiet output")
	if f == nil || f.Name != "quiet" || f.ShortName != "q" {
		t.Errorf("got %+v, want Name=quiet ShortName=q", f)
	}
}
