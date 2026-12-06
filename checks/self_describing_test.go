package checks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Camil-H/cli-agent-lint/discovery"
	"github.com/Camil-H/cli-agent-lint/probe"
)

func TestSD1_SkipNilProber(t *testing.T) {
	check := newCheckSD1()
	result := check.Run(context.Background(), &Input{Prober: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD1_SkipWhenSO1NotPassed(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "output", EnumValues: []string{"json", "text"}},
		},
	}
	tree := makeTree(root)

	// Create a ResultSet where TE-1 failed.
	rs := NewResultSet()
	rs.Set("TE-1", &Result{CheckID: "TE-1", Status: StatusFail})

	// SD-1 is active but we need a prober. With nil prober it skips first.
	// Test the cross-check logic by verifying metadata.
	check := newCheckSD1()
	if check.ID() != "SD-1" {
		t.Errorf("expected ID SD-1, got %s", check.ID())
	}
	if check.Method() != Active {
		t.Errorf("expected Active method, got %s", check.Method())
	}

	// With nil prober, active check is skipped.
	result := check.Run(context.Background(), &Input{Tree: tree, Index: makeIndex(root), Prober: nil, ResultSet: rs})
	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil prober, got %s", result.Status)
	}
}

func TestSD1_Metadata(t *testing.T) {
	check := newCheckSD1()
	if check.Method() != Active {
		t.Errorf("expected Active method, got %s", check.Method())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn severity, got %s", check.Severity())
	}
}

func TestSD2_SkipNilProber(t *testing.T) {
	check := newCheckSD2()
	result := check.Run(context.Background(), &Input{Prober: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD2_Metadata(t *testing.T) {
	check := newCheckSD2()
	if check.Method() != Active {
		t.Errorf("expected Active method, got %s", check.Method())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn severity, got %s", check.Severity())
	}
}

// SD-3: Shell completions available (passive check)

func TestSD3_PassWithCompletionSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "completion", FullPath: []string{"mycli", "completion"}},
			{Name: "help", FullPath: []string{"mycli", "help"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for completion subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_PassWithCompletionsSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "completions", FullPath: []string{"mycli", "completions"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for completions subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_PassWithGenerateCompletionFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "generate-completion", Description: "Generate shell completion script"},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --generate-completion flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_PassWithCompletionsFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "completions", Description: "Generate shell completions"},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --completions flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_PassWithNestedCompletionSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:     "tools",
				FullPath: []string{"mycli", "tools"},
				Subcommands: []*discovery.Command{
					{Name: "completion", FullPath: []string{"mycli", "tools", "completion"}},
				},
			},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for nested completion subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_FailNoCompletion(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}},
			{Name: "create", FullPath: []string{"mycli", "create"}},
		},
		Flags: []*discovery.Flag{
			{Name: "verbose"},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_SkipNilTree(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-3")
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil tree, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD3_Metadata(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-3")

	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Category() != CatSelfDescribing {
		t.Errorf("expected self-describing, got %s", check.Category())
	}
}

// SD-4: Schema / describe introspection (passive check)

func TestSD4_PassWithSchemaSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "schema", FullPath: []string{"mycli", "schema"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for schema subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_PassWithDescribeSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "describe", FullPath: []string{"mycli", "describe"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for describe subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_FailWithInspectSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "inspect", FullPath: []string{"mycli", "inspect"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected StatusFail for inspect subcommand (inspects resources, not schemas), got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_FailWithApiSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "api", FullPath: []string{"mycli", "api"}},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected StatusFail for api subcommand (raw API access, not introspection), got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_PassWithDescribeFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "describe", Description: "Describe the schema"},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --describe flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_PassWithSchemaInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nPrint the JSON Schema of any command with --schema.",
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for schema in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_FailNoIntrospection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "A basic CLI tool.",
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}},
		},
		Flags: []*discovery.Flag{
			{Name: "verbose"},
		},
	}

	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_SkipNilTree(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-4")
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil tree, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD4_Metadata(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-4")

	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn, got %s", check.Severity())
	}
}

// SD-5: Skill / context files (passive check)

func TestSD5_SkipNilTree(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-5")
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil tree, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD5_SkipEmptyTargetPath(t *testing.T) {
	root := &discovery.Command{Name: "mycli", FullPath: []string{"mycli"}}
	tree := &discovery.CommandTree{
		Root:       root,
		TargetPath: "",
	}

	r := DefaultRegistry()
	check := r.Get("SD-5")
	result := check.Run(context.Background(), &Input{Tree: tree, Index: discovery.NewIndex(root)})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for empty target path, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD5_PassWithMentionInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nPlace an AGENTS.md file in your project root.",
	}
	tree := &discovery.CommandTree{
		Root:       root,
		TargetPath: "/tmp/nonexistent/path/mycli",
	}

	r := DefaultRegistry()
	check := r.Get("SD-5")
	result := check.Run(context.Background(), &Input{Tree: tree, Index: discovery.NewIndex(root)})

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for AGENTS.md mention in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD5_PassWithLlmsTxtMentionInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nReads llms.txt for context.",
	}
	tree := &discovery.CommandTree{
		Root:       root,
		TargetPath: "/tmp/nonexistent/path/mycli",
	}

	r := DefaultRegistry()
	check := r.Get("SD-5")
	result := check.Run(context.Background(), &Input{Tree: tree, Index: discovery.NewIndex(root)})

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for llms.txt mention in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD5_FailNoContextFiles(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nA simple tool.",
	}
	// Use a non-existent path so no files will be found on disk.
	tree := &discovery.CommandTree{
		Root:       root,
		TargetPath: "/tmp/nonexistent-abcdef123456/mycli",
	}

	r := DefaultRegistry()
	check := r.Get("SD-5")
	result := check.Run(context.Background(), &Input{Tree: tree, Index: discovery.NewIndex(root)})

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD5_Metadata(t *testing.T) {
	r := DefaultRegistry()
	check := r.Get("SD-5")

	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Category() != CatSelfDescribing {
		t.Errorf("expected self-describing, got %s", check.Category())
	}
}

// SD-6: Help text with usage examples (passive check)

func TestSD6_Metadata(t *testing.T) {
	check := newCheckSD6()

	if check.ID() != "SD-6" {
		t.Errorf("expected SD-6, got %s", check.ID())
	}
	if check.Category() != CatSelfDescribing {
		t.Errorf("expected self-describing, got %s", check.Category())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

func TestSD6_SkipNilTree(t *testing.T) {
	check := newCheckSD6()
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD6_PassWithExamplesSection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli [command]\n\nExamples:\n  mycli list --output json\n  mycli create --name foo\n",
	}

	check := newCheckSD6()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for Examples: section, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD6_PassWithExampleSection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nExample:\n  mycli run\n",
	}

	check := newCheckSD6()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for Example: section, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD6_PassWithEXAMPLESSection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "USAGE: mycli\n\nEXAMPLES:\n  mycli run\n",
	}

	check := newCheckSD6()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for EXAMPLES: section, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD6_PassWithExamplesOnSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli [command]",
		Subcommands: []*discovery.Command{
			{
				Name:     "list",
				FullPath: []string{"mycli", "list"},
				RawHelp:  "List items\n\nExamples:\n  mycli list --all\n",
			},
		},
	}

	check := newCheckSD6()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for Examples: on subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD6_FailNoExamples(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli [command]\n\nA simple tool.\n\nFlags:\n  --verbose\n",
		Subcommands: []*discovery.Command{
			{
				Name:     "list",
				FullPath: []string{"mycli", "list"},
				RawHelp:  "List items\n\nFlags:\n  --all\n",
			},
		},
	}

	check := newCheckSD6()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

// SD-7: Actionable error messages (active check)

func TestSD7_SkipNilProber(t *testing.T) {
	check := newCheckSD7()
	result := check.Run(context.Background(), &Input{Prober: nil})
	if result.Status != StatusSkip {
		t.Errorf("expected skip, got %s", result.Status)
	}
}

// SD-8: Subcommand fan-out (passive check)

func TestSD8_PassFewSubcommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}},
			{Name: "create", FullPath: []string{"mycli", "create"}},
			{Name: "delete", FullPath: []string{"mycli", "delete"}},
		},
	}
	check := newCheckSD8()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for 3 subcommands, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD8_FailTooManySubcommands(t *testing.T) {
	subs := make([]*discovery.Command, 20)
	for i := range subs {
		name := fmt.Sprintf("cmd%d", i)
		subs[i] = &discovery.Command{Name: name, FullPath: []string{"mycli", name}}
	}
	root := &discovery.Command{
		Name:        "mycli",
		FullPath:    []string{"mycli"},
		Subcommands: subs,
	}
	check := newCheckSD8()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for 20 subcommands, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD8_SkipNoSubcommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
	}
	check := newCheckSD8()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip for no subcommands, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD8_ChecksNestedLevels(t *testing.T) {
	// Root has 3 subcommands, but one nested command has 20
	bigSubs := make([]*discovery.Command, 20)
	for i := range bigSubs {
		name := fmt.Sprintf("sub%d", i)
		bigSubs[i] = &discovery.Command{Name: name, FullPath: []string{"mycli", "admin", name}}
	}
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}},
			{Name: "admin", FullPath: []string{"mycli", "admin"}, Subcommands: bigSubs},
		},
	}
	check := newCheckSD8()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for nested 20 subcommands, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD8_SkipNilTree(t *testing.T) {
	check := newCheckSD8()
	result := check.Run(context.Background(), &Input{Tree: nil})
	if result.Status != StatusSkip {
		t.Errorf("expected skip, got %s", result.Status)
	}
}

// Active execution tests

func TestSD1_Active_GoodCLI(t *testing.T) {
	input := probeInput(t, "good-cli.sh")
	te1Result := newCheckTE1().Run(context.Background(), input)
	input.ResultSet.Set("TE-1", te1Result)
	if te1Result.Status != StatusPass {
		t.Fatalf("TE-1 must pass first, got %s: %s", te1Result.Status, te1Result.Detail)
	}

	result := newCheckSD1().Run(context.Background(), input)
	if result.Status != StatusPass {
		t.Errorf("expected pass, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD1_Active_BadCLI(t *testing.T) {
	input := probeInput(t, "bad-cli.sh")
	te1Result := newCheckTE1().Run(context.Background(), input)
	input.ResultSet.Set("TE-1", te1Result)

	result := newCheckSD1().Run(context.Background(), input)
	if result.Status != StatusSkip {
		t.Errorf("expected skip (TE-1 not passed), got %s: %s", result.Status, result.Detail)
	}
}

func TestSD2_Active_GoodCLI(t *testing.T) {
	input := probeInput(t, "good-cli.sh")
	result := newCheckSD2().Run(context.Background(), input)
	if result.Status != StatusPass {
		t.Errorf("expected pass, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD2_Active_BadCLI(t *testing.T) {
	input := probeInput(t, "bad-cli.sh")
	result := newCheckSD2().Run(context.Background(), input)
	if result.Status != StatusFail {
		t.Errorf("expected fail (decorated version), got %s: %s", result.Status, result.Detail)
	}
}

func TestSD7_Active_GoodCLI(t *testing.T) {
	input := probeInput(t, "good-cli.sh")
	result := newCheckSD7().Run(context.Background(), input)
	if result.Status != StatusPass {
		t.Errorf("expected pass, got %s: %s", result.Status, result.Detail)
	}
}

func TestSD7_Active_BadCLI(t *testing.T) {
	input := probeInput(t, "bad-cli.sh")
	result := newCheckSD7().Run(context.Background(), input)
	if result.Status != StatusFail {
		t.Errorf("expected fail (no actionable guidance), got %s: %s", result.Status, result.Detail)
	}
}

// Regression tests from the 2026-12 check audit.

func jsonErrorRunner(stderr string) *fsStubRunner {
	return &fsStubRunner{respond: stubResult("", stderr, 2, false)}
}

func TestSD1_DoesNotDependOnTE1Result(t *testing.T) {
	root := rootWithFlags(&discovery.Flag{Name: "output", EnumValues: []string{"json", "text"}})
	r := jsonErrorRunner(`{"error":"unknown flag"}`)
	in := stubInput(root, r) // no ResultSet / TE-1 entry
	res := newCheckSD1().Run(context.Background(), in)
	if res.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %s", res.Status, res.Detail)
	}
	got := strings.Join(r.calls[0].Args, " ")
	if got != "--output=json "+sd1InvalidFlag {
		t.Errorf("unexpected probe args %q", got)
	}
}

func TestSD1_ShortOnlyFlag(t *testing.T) {
	root := rootWithFlags(&discovery.Flag{ShortName: "o", EnumValues: []string{"json", "text"}})
	r := jsonErrorRunner(`{"message":"bad flag"}`)
	res := newCheckSD1().Run(context.Background(), stubInput(root, r))
	if res.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %s", res.Status, res.Detail)
	}
	got := strings.Join(r.calls[0].Args, " ")
	if got != "-o json "+sd1InvalidFlag {
		t.Errorf("expected -o json, got %q", got)
	}
}

func TestSD1_SubcommandFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				Flags: []*discovery.Flag{{Name: "json"}}},
			{Name: "list", FullPath: []string{"mycli", "list"}, IsReadOnly: true,
				Flags: []*discovery.Flag{{Name: "json"}}},
		},
	}
	r := jsonErrorRunner(`{"error":"x"}`)
	res := newCheckSD1().Run(context.Background(), stubInput(root, r))
	if res.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %s", res.Status, res.Detail)
	}
	got := strings.Join(r.calls[0].Args, " ")
	if got != "list --json "+sd1InvalidFlag {
		t.Errorf("expected probe via list subcommand, got %q", got)
	}
}

func TestSD1_SkipWhenOnlyMutatingCommandHasFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true, IsDestructive: true,
				Flags: []*discovery.Flag{{Name: "json"}}},
		},
	}
	r := jsonErrorRunner(`{"error":"x"}`)
	res := newCheckSD1().Run(context.Background(), stubInput(root, r))
	if res.Status != StatusSkip {
		t.Errorf("expected skip, got %s: %s", res.Status, res.Detail)
	}
	if len(r.calls) != 0 {
		t.Errorf("mutating command was probed: %v", r.calls)
	}
}

func TestSD1_JSONShapes(t *testing.T) {
	tests := []struct {
		name   string
		stderr string
		want   Status
	}{
		{"array of errors", `[{"error":"bad flag"}]`, StatusPass},
		{"ndjson", "{\"level\":\"debug\"}\n{\"message\":\"bad flag\"}", StatusPass},
		{"pretty object", "{\n  \"error\": {\"code\": 2}\n}", StatusPass},
		{"plain text", "Error: unknown flag", StatusFail},
		{"json without error field", `{"level":"info"}`, StatusFail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := rootWithFlags(&discovery.Flag{Name: "json"})
			res := newCheckSD1().Run(context.Background(), stubInput(root, jsonErrorRunner(tt.stderr)))
			if res.Status != tt.want {
				t.Errorf("expected %s, got %s: %s", tt.want, res.Status, res.Detail)
			}
		})
	}
}

func TestSD1_TimeoutSkips(t *testing.T) {
	root := rootWithFlags(&discovery.Flag{Name: "json"})
	r := &fsStubRunner{respond: stubResult("", "", 0, true)}
	res := newCheckSD1().Run(context.Background(), stubInput(root, r))
	if res.Status != StatusSkip {
		t.Errorf("expected skip on timeout, got %s: %s", res.Status, res.Detail)
	}
}

func TestSD2_VersionFormats(t *testing.T) {
	tests := []struct {
		name   string
		prog   string
		output string
		want   Status
	}{
		{"click", "prog", "prog, version 1.2.3\n", StatusPass},
		{"jq X.Y", "jq", "jq-1.7\n", StatusPass},
		{"jq X.Y.Z", "jq", "jq-1.7.1\n", StatusPass},
		{"plain", "tool", "v2.0.0\n", StatusPass},
		{"decorated", "tool", "tool version 2.0.0 (built 2025-01-01, commit abc)", StatusFail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := &discovery.Command{Name: tt.prog, FullPath: []string{tt.prog}}
			r := &fsStubRunner{respond: stubResult(tt.output, "", 0, false)}
			res := newCheckSD2().Run(context.Background(), stubInput(root, r))
			if res.Status != tt.want {
				t.Errorf("expected %s, got %s: %s", tt.want, res.Status, res.Detail)
			}
		})
	}
}

func TestSD3_TyperCompletion(t *testing.T) {
	flagRoot := rootWithFlags(&discovery.Flag{Name: "install-completion", Description: "Install completion for the current shell."})
	if res := newCheckSD3().Run(context.Background(), makeInput(flagRoot)); res.Status != StatusPass {
		t.Errorf("expected pass for --install-completion, got %s: %s", res.Status, res.Detail)
	}
	cmdRoot := &discovery.Command{
		Name:        "mycli",
		FullPath:    []string{"mycli"},
		Subcommands: []*discovery.Command{{Name: "show-completion", FullPath: []string{"mycli", "show-completion"}}},
	}
	if res := newCheckSD3().Run(context.Background(), makeInput(cmdRoot)); res.Status != StatusPass {
		t.Errorf("expected pass for show-completion subcommand, got %s: %s", res.Status, res.Detail)
	}
}

func TestSD4_FailWithIncidentalSchemaMention(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nApply database schema migrations.",
		Subcommands: []*discovery.Command{
			{Name: "checks", FullPath: []string{"mycli", "checks"}},
		},
	}
	res := newCheckSD4().Run(context.Background(), makeInput(root))
	if res.Status != StatusFail {
		t.Errorf("expected fail, got %s: %s", res.Status, res.Detail)
	}
}

// sd5Touch creates a file at path, creating parent directories.
func sd5Touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func sd5Input(targetPath string) *Input {
	root := &discovery.Command{Name: "tool", FullPath: []string{"tool"}}
	return &Input{
		Tree:  &discovery.CommandTree{Root: root, TargetPath: targetPath},
		Index: makeIndex(root),
	}
}

func TestSD5_IgnoresHomeContextFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sd5Touch(t, filepath.Join(home, "bin", "tool"))
	sd5Touch(t, filepath.Join(home, ".claude", "settings.json"))
	sd5Touch(t, filepath.Join(home, "CLAUDE.md"))
	sd5Touch(t, filepath.Join(home, ".local", "bin", "tool2"))
	sd5Touch(t, filepath.Join(home, ".local", "CLAUDE.md"))

	for _, bin := range []string{filepath.Join(home, "bin", "tool"), filepath.Join(home, ".local", "bin", "tool2")} {
		res := newCheckSD5().Run(context.Background(), sd5Input(bin))
		if res.Status != StatusFail {
			t.Errorf("%s: user's own context files must not count, got %s: %s", bin, res.Status, res.Detail)
		}
	}
}

func TestSD5_ResolvesSymlinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(t.TempDir(), "project")
	real := filepath.Join(project, "bin", "tool")
	sd5Touch(t, real)
	sd5Touch(t, filepath.Join(project, "AGENTS.md"))

	link := filepath.Join(home, "bin", "tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	res := newCheckSD5().Run(context.Background(), sd5Input(link))
	if res.Status != StatusPass || !strings.Contains(res.Detail, "AGENTS.md") {
		t.Errorf("expected pass via symlink target, got %s: %s", res.Status, res.Detail)
	}
}

func TestSD6_LowercaseIndentedExamples(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "usage: mycli [-h]\n\n  examples:\n    mycli run\n",
	}
	if res := newCheckSD6().Run(context.Background(), makeInput(root)); res.Status != StatusPass {
		t.Errorf("expected pass, got %s: %s", res.Status, res.Detail)
	}
}

func TestSD7_WordBoundedPatterns(t *testing.T) {
	tests := []struct {
		name   string
		stderr string
		want   Status
	}{
		{"invalid only", "Error: invalid command", StatusFail},
		{"because", "failed because of an error", StatusFail},
		{"rerun/retry", "rerun failed; retry later", StatusFail},
		{"did you mean", "unknown command \"lst\". Did you mean \"list\"?", StatusPass},
		{"run quoted", "unknown command. Run 'mycli --help' for usage.", StatusPass},
		{"valid values", "invalid value; valid values are: a, b", StatusPass},
		{"see", "unknown command. See mycli help.", StatusPass},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &fsStubRunner{respond: stubResult("", tt.stderr, 1, false)}
			res := newCheckSD7().Run(context.Background(), stubInput(simpleRoot(), r))
			if res.Status != tt.want {
				t.Errorf("expected %s, got %s: %s", tt.want, res.Status, res.Detail)
			}
		})
	}
}

func TestSD8_ExcludesAutoGeneratedSubcommands(t *testing.T) {
	subs := make([]*discovery.Command, 0, 17)
	for i := 0; i < maxSubcommandsPerLevel; i++ {
		name := fmt.Sprintf("cmd%d", i)
		subs = append(subs, &discovery.Command{Name: name, FullPath: []string{"mycli", name}})
	}
	for _, name := range []string{"help", "completion"} {
		subs = append(subs, &discovery.Command{Name: name, FullPath: []string{"mycli", name}})
	}
	root := &discovery.Command{Name: "mycli", FullPath: []string{"mycli"}, Subcommands: subs}
	res := newCheckSD8().Run(context.Background(), makeInput(root))
	if res.Status != StatusPass {
		t.Errorf("help/completion must not count; got %s: %s", res.Status, res.Detail)
	}
}

var _ probe.Runner = (*fsStubRunner)(nil)

// fsStubRunner is a probe.Runner test double: respond decides the result for
// each invocation, and every call's Opts is recorded.
type fsStubRunner struct {
	mu      sync.Mutex
	calls   []probe.Opts
	respond func(opts probe.Opts) *probe.Result
}

func (s *fsStubRunner) Run(_ context.Context, opts probe.Opts) (*probe.Result, error) {
	s.mu.Lock()
	s.calls = append(s.calls, opts)
	s.mu.Unlock()
	return s.respond(opts), nil
}

func (s *fsStubRunner) RunHelp(ctx context.Context, args ...string) (*probe.Result, error) {
	full := make([]string, 0, len(args)+1)
	full = append(full, args...)
	full = append(full, "--help")
	return s.Run(ctx, probe.Opts{Args: full})
}

// stubResult returns a constant response for every call.
func stubResult(stdout, stderr string, exit int, timedOut bool) func(probe.Opts) *probe.Result {
	return func(probe.Opts) *probe.Result {
		return &probe.Result{Stdout: []byte(stdout), Stderr: []byte(stderr), ExitCode: exit, TimedOut: timedOut}
	}
}

func stubInput(root *discovery.Command, r *fsStubRunner) *Input {
	in := makeInput(root)
	in.Prober = r
	return in
}

func simpleRoot() *discovery.Command {
	return &discovery.Command{Name: "mycli", FullPath: []string{"mycli"}}
}

func TestSD8_CountsSampledOutSubcommands(t *testing.T) {
	subs := make([]*discovery.Command, 5)
	for i := range subs {
		name := fmt.Sprintf("cmd%d", i)
		subs[i] = &discovery.Command{Name: name, FullPath: []string{"mycli", name}}
	}
	root := &discovery.Command{
		Name:               "mycli",
		FullPath:           []string{"mycli"},
		Subcommands:        subs,
		OmittedSubcommands: 30,
	}
	result := newCheckSD8().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail || !strings.Contains(result.Detail, "35 subcommands") {
		t.Errorf("expected fail counting 35 subcommands, got %s: %s", result.Status, result.Detail)
	}
}
