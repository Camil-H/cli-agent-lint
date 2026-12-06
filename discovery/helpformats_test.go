package discovery

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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
