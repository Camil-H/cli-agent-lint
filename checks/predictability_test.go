package checks

import (
	"context"
	"strings"
	"testing"

	"github.com/Camil-H/cli-agent-lint/discovery"
)

// PV-1: Timeout flag (passive check)

func TestPV1_PassWithTimeoutFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "timeout", Description: "Request timeout in seconds"},
		},
	}

	check := newCheckPV1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --timeout flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_PassWithRequestTimeoutFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "request-timeout", Description: "Request timeout duration"},
		},
	}

	check := newCheckPV1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --request-timeout flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_PassWithTimeoutFlagOnSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:     "query",
				FullPath: []string{"mycli", "query"},
				Flags: []*discovery.Flag{
					{Name: "timeout", Description: "Query timeout"},
				},
			},
		},
	}

	check := newCheckPV1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --timeout on subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_PassWithTimeoutInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli [options]\n\n  --timeout duration  Set request timeout",
	}

	check := newCheckPV1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --timeout in help text, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_FailNoTimeoutFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli [options]\n\nA CLI tool.",
		Flags: []*discovery.Flag{
			{Name: "verbose", Description: "Verbose output"},
		},
	}

	check := newCheckPV1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_SkipNilTree(t *testing.T) {
	check := newCheckPV1()
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil tree, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV1_Metadata(t *testing.T) {
	check := newCheckPV1()

	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

// PV-2: Retry / rate-limit hints (passive check)

func TestPV2_PassWithRetryFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "retry", Description: "Number of retries"},
		},
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --retry flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_PassWithMaxRetriesFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Flags: []*discovery.Flag{
			{Name: "max-retries", Description: "Maximum number of retries"},
		},
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --max-retries flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_PassWithRetryInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nWill retry failed requests up to 3 times.",
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for retry in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_PassWithRateLimitInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nRespects rate-limit headers from the server.",
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for rate-limit in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_PassWithThrottleInHelp(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nThrottle requests to avoid API limits.",
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for throttle in help, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_PassWithRetryFlagOnSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:     "fetch",
				FullPath: []string{"mycli", "fetch"},
				Flags: []*discovery.Flag{
					{Name: "retry-count", Description: "Number of retry attempts"},
				},
			},
		},
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --retry-count on subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_SkipNoNetworkCommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nA CLI tool.",
		Flags: []*discovery.Flag{
			{Name: "verbose", Description: "Verbose output"},
		},
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip (no network commands), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_FailNetworkCLINoRetry(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nA client for the Example REST API.",
		Flags: []*discovery.Flag{
			{Name: "verbose", Description: "Verbose output"},
		},
	}

	check := newCheckPV2()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail (network CLI without retry), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_SkipNilTree(t *testing.T) {
	check := newCheckPV2()
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil tree, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_Metadata(t *testing.T) {
	check := newCheckPV2()

	if check.ID() != "PV-2" {
		t.Errorf("expected PV-2, got %s", check.ID())
	}
	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

// PV-3: Deterministic output (active check)

func TestPV3_SkipNilProber(t *testing.T) {
	check := newCheckPV3()
	result := check.Run(context.Background(), &Input{Prober: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil prober, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV3_Metadata(t *testing.T) {
	check := newCheckPV3()

	if check.ID() != "PV-3" {
		t.Errorf("expected PV-3, got %s", check.ID())
	}
	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Method() != Active {
		t.Errorf("expected Active, got %s", check.Method())
	}
	if check.Category() != CatPredictability {
		t.Errorf("expected predictability, got %s", check.Category())
	}
}

// PV-4: Distinct exit codes for error classes (passive check)

func TestPV4_Metadata(t *testing.T) {
	check := newCheckPV4()

	if check.ID() != "PV-4" {
		t.Errorf("expected PV-4, got %s", check.ID())
	}
	if check.Category() != CatPredictability {
		t.Errorf("expected predictability, got %s", check.Category())
	}
	if check.Severity() != Info {
		t.Errorf("expected Info, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

func TestPV4_SkipNilTree(t *testing.T) {
	check := newCheckPV4()
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_PassWithExitCodesSection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nEXIT CODES\n  0  Success\n  1  General error\n  2  Usage error\n",
	}

	check := newCheckPV4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for EXIT CODES section, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_PassWithExitStatusSection(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nEXIT STATUS\n  0  OK\n  1  Error\n",
	}

	check := newCheckPV4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for EXIT STATUS section, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_FailSingleExitCodeMention(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nReturns exit code 1 on failure.",
	}

	check := newCheckPV4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail for a single documented exit code, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_FailVagueReturnCodeMention(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nThe return code indicates the result.",
	}

	check := newCheckPV4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail for a vague return code mention, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_FailNoDocumentation(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		RawHelp:  "Usage: mycli\n\nA simple CLI tool.",
		Flags: []*discovery.Flag{
			{Name: "verbose", Description: "Verbose output"},
		},
	}

	check := newCheckPV4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

// PV-5: Reports actual effects

func TestPV5_SkipNoMutating(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true},
		},
	}
	check := newCheckPV5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (no mutating), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV5_PassWithEffectTerms(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				RawHelp: "Create a resource.\n\nReports the count of created and skipped items."},
		},
	}
	check := newCheckPV5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for effect terms, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV5_FailNoEffectTerms(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				RawHelp: "Create a new resource."},
		},
	}
	check := newCheckPV5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for missing effect terms, got %s: %s", result.Status, result.Detail)
	}
}

// PV-6: Long-running operation support

func TestPV6_SkipNoLongRunning(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true},
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true},
		},
	}
	check := newCheckPV6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (no long-running commands), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_PassWithWaitFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "deploy", FullPath: []string{"mycli", "deploy"},
				Flags: []*discovery.Flag{{Name: "wait", Description: "Wait for completion"}}},
		},
	}
	check := newCheckPV6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for --wait flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_PassWithStatusSubcommand(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "deploy", FullPath: []string{"mycli", "deploy"}},
			{Name: "status", FullPath: []string{"mycli", "status"}},
		},
	}
	check := newCheckPV6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for status subcommand, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_FailDeployNoAsync(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "deploy", FullPath: []string{"mycli", "deploy"}},
		},
	}
	check := newCheckPV6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for deploy without async support, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_SkipNilTree(t *testing.T) {
	check := newCheckPV6()
	result := check.Run(context.Background(), &Input{Tree: nil})
	if result.Status != StatusSkip {
		t.Errorf("expected skip, got %s", result.Status)
	}
}

// Active execution tests

func TestPV3_Active_GoodCLI(t *testing.T) {
	input := probeInput(t, "good-cli.sh")
	result := newCheckPV3().Run(context.Background(), input)
	if result.Status != StatusPass {
		t.Errorf("expected pass, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV3_Active_BadCLI(t *testing.T) {
	input := probeInput(t, "bad-cli.sh")
	result := newCheckPV3().Run(context.Background(), input)
	if result.Status != StatusPass {
		t.Errorf("expected pass (bad-cli help is still deterministic), got %s: %s", result.Status, result.Detail)
	}
}

// Regressions from the audit

func pvRoot(help string, subs ...*discovery.Command) *discovery.Command {
	return &discovery.Command{Name: "mycli", FullPath: []string{"mycli"}, RawHelp: help, Subcommands: subs}
}

func pvSub(path string, mutating bool, help string, flags ...*discovery.Flag) *discovery.Command {
	parts := append([]string{"mycli"}, strings.Fields(path)...)
	return &discovery.Command{Name: parts[len(parts)-1], FullPath: parts, IsMutating: mutating, RawHelp: help, Flags: flags}
}

func TestPV2_DocsURLIsNotNetworkEvidence(t *testing.T) {
	root := pvRoot("Usage: mycli\n\nDocs: https://example.com/docs\nHomepage: http://example.com")
	result := newCheckPV2().Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (a docs URL is not network use), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV2_RetryWordBoundary(t *testing.T) {
	// "retrying" is a retry hint; "retrystatic" (made-up) is not.
	root := pvRoot("Usage: mycli\n\nTalks to the REST API, retrying on 429.")
	if r := newCheckPV2().Run(context.Background(), makeInput(root)); r.Status != StatusPass {
		t.Errorf("expected pass for 'retrying', got %s: %s", r.Status, r.Detail)
	}
	root = pvRoot("Usage: mycli\n\nTalks to the REST API. See retrystatic.")
	if r := newCheckPV2().Run(context.Background(), makeInput(root)); r.Status != StatusFail {
		t.Errorf("expected fail for substring-only match, got %s: %s", r.Status, r.Detail)
	}
}

func TestPV4_NonZeroExitStatusAloneFails(t *testing.T) {
	root := pvRoot("Usage: mycli\n\nReturns a non-zero exit status on failure.")
	result := newCheckPV4().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for vague 'non-zero exit status', got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_IndentedLowercaseSection(t *testing.T) {
	root := pvRoot("Usage: mycli\n\n  exit codes:\n    0  ok\n    1  error\n")
	result := newCheckPV4().Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for indented lowercase section, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_TwoDistinctCodesInProse(t *testing.T) {
	root := pvRoot("Usage: mycli\n\nExits 0 on success, 1 on error and 2 on usage errors.")
	result := newCheckPV4().Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for two documented codes, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV4_SectionWordInProseIsNotASection(t *testing.T) {
	root := pvRoot("Usage: mycli\n\nThe exit status of the last command is printed.")
	result := newCheckPV4().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV5_SubstringTermsDoNotMatch(t *testing.T) {
	for _, help := range []string{
		"Create a new account.",                // "count" in "account"
		"Create an item. Use the arrows keys.", // "rows" in "arrows"
		"Create an item. The created item is private.",
		"Delete an item. Deleted items cannot be recovered.",
		"Apply a manifest. Changes are applied atomically.",
	} {
		root := pvRoot("", pvSub("create", true, help))
		result := newCheckPV5().Run(context.Background(), makeInput(root))
		if result.Status != StatusFail {
			t.Errorf("help %q: expected fail, got %s: %s", help, result.Status, result.Detail)
		}
	}
}

func TestPV5_OnlyMutatingHelpCounts(t *testing.T) {
	root := pvRoot("Prints a summary of results.",
		pvSub("create", true, "Create an item."),
		pvSub("list", false, "Lists items and prints a count of rows."))
	result := newCheckPV5().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail (effect terms only in non-mutating help), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV5_EffectReportingPhrasesPass(t *testing.T) {
	for _, help := range []string{
		"Apply a manifest. Prints a summary of changes.",
		"Sync items. Reports the number of created and updated items.",
		"Import rows. Rows that already exist are skipped.",
	} {
		root := pvRoot("", pvSub("apply", true, help))
		result := newCheckPV5().Run(context.Background(), makeInput(root))
		if result.Status != StatusPass {
			t.Errorf("help %q: expected pass, got %s: %s", help, result.Status, result.Detail)
		}
	}
}

func TestPV6_UnrelatedAuthStatusDoesNotPass(t *testing.T) {
	root := pvRoot("", pvSub("deploy", false, "Deploy the app."))
	auth := pvSub("auth", false, "")
	auth.Subcommands = []*discovery.Command{pvSub("auth status", false, "Show login status.")}
	root.Subcommands = append(root.Subcommands, auth)
	result := newCheckPV6().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail (auth status is unrelated to deploy), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_SiblingStatusPasses(t *testing.T) {
	app := pvSub("app", false, "")
	app.Subcommands = []*discovery.Command{
		pvSub("app deploy", false, "Deploy the app."),
		pvSub("app status", false, "Show deployment status."),
	}
	result := newCheckPV6().Run(context.Background(), makeInput(pvRoot("", app)))
	if result.Status != StatusPass {
		t.Errorf("expected pass for sibling `app status`, got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_FlagElsewhereDoesNotPass(t *testing.T) {
	root := pvRoot("",
		pvSub("deploy", false, "Deploy the app."),
		pvSub("logs", false, "Show logs.", &discovery.Flag{Name: "watch", Description: "Follow logs"}))
	result := newCheckPV6().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail (--watch is on logs, not deploy), got %s: %s", result.Status, result.Detail)
	}
}

func TestPV6_AsyncHelpOnCommandPasses(t *testing.T) {
	root := pvRoot("", pvSub("deploy", false, "Deploy the app. Use --no-wait to return immediately."))
	result := newCheckPV6().Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for --no-wait in deploy help, got %s: %s", result.Status, result.Detail)
	}
}
