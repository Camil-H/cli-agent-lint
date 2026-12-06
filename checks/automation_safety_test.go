package checks

import (
	"context"
	"testing"

	"github.com/Camil-H/cli-agent-lint/discovery"
)

// SA-1: Confirmation bypass for destructive commands (passive check)

func TestSA1_Metadata(t *testing.T) {
	check := newCheckSA1()

	if check.ID() != "SA-1" {
		t.Errorf("expected SA-1, got %s", check.ID())
	}
	if check.Category() != CatAutomationSafety {
		t.Errorf("expected automation-safety, got %s", check.Category())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

func TestSA1_SkipNilTree(t *testing.T) {
	check := newCheckSA1()
	result := check.Run(context.Background(), &Input{Tree: nil})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA1_SkipNoDestructiveCommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true},
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true},
		},
	}

	check := newCheckSA1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip (no destructive commands), got %s: %s", result.Status, result.Detail)
	}
}

func TestSA1_PassAllHaveYesFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:          "delete",
				FullPath:      []string{"mycli", "delete"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "yes", ShortName: "y", Description: "Skip confirmation"},
				},
			},
			{
				Name:          "remove",
				FullPath:      []string{"mycli", "remove"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "yes", ShortName: "y", Description: "Skip confirmation"},
				},
			},
		},
	}

	check := newCheckSA1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA1_PassWithForceFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:          "delete",
				FullPath:      []string{"mycli", "delete"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "force", Description: "Force without confirmation"},
				},
			},
		},
	}

	check := newCheckSA1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for --force flag, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA1_FailMissingBypassFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:          "destroy",
				FullPath:      []string{"mycli", "destroy"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "verbose", Description: "Verbose output"},
				},
			},
		},
	}

	check := newCheckSA1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA1_PassWithShortYFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:          "delete",
				FullPath:      []string{"mycli", "delete"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "y", ShortName: "y", Description: "Skip confirmation"},
				},
			},
		},
	}

	check := newCheckSA1()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass for -y flag, got %s: %s", result.Status, result.Detail)
	}
}

// SA-2: Rejects path traversal (active check)

func TestSA2_SkipNilProber(t *testing.T) {
	check := newCheckSA2()
	result := check.Run(context.Background(), &Input{
		Prober: nil,
		Tree:   makeTree(&discovery.Command{Name: "mycli", FullPath: []string{"mycli"}}),
	})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil prober, got %s: %s", result.Status, result.Detail)
	}
	if result.Detail != "skipped: active check disabled by --no-probe" {
		t.Errorf("unexpected detail: %s", result.Detail)
	}
}

func TestSA2_Metadata(t *testing.T) {
	check := newCheckSA2()

	t.Run("ID", func(t *testing.T) {
		if check.ID() != "SA-2" {
			t.Errorf("expected SA-2, got %s", check.ID())
		}
	})

	t.Run("Category", func(t *testing.T) {
		if check.Category() != CatAutomationSafety {
			t.Errorf("expected automation-safety, got %s", check.Category())
		}
	})

	t.Run("Severity", func(t *testing.T) {
		if check.Severity() != Warn {
			t.Errorf("expected Warn, got %s", check.Severity())
		}
	})

	t.Run("Method", func(t *testing.T) {
		if check.Method() != Active {
			t.Errorf("expected Active, got %s", check.Method())
		}
	})
}

func TestLooksLikeFileCommand(t *testing.T) {
	tests := []struct {
		name     string
		cmdName  string
		expected bool
	}{
		{"open command", "open", true},
		{"read command", "read", true},
		{"load command", "load", true},
		{"import command", "import", true},
		{"file-upload", "file-upload", true},
		{"list command", "list", false},
		{"delete command", "delete", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := &discovery.Command{
				Name:     "mycli",
				FullPath: []string{"mycli"},
				Subcommands: []*discovery.Command{
					{Name: tt.cmdName, FullPath: []string{"mycli", tt.cmdName}},
				},
			}
			idx := makeIndex(root)
			fileCmds := idx.FileAccepting()
			got := false
			for _, c := range fileCmds {
				if c.Name == tt.cmdName {
					got = true
					break
				}
			}
			if got != tt.expected {
				t.Errorf("FileAccepting for %q: got %v, want %v", tt.cmdName, got, tt.expected)
			}
		})
	}
}

func TestFileArgFlag_Detection(t *testing.T) {
	makeIdxFor := func(cmd *discovery.Command) *discovery.CommandIndex {
		root := &discovery.Command{
			Name:        "mycli",
			FullPath:    []string{"mycli"},
			Subcommands: []*discovery.Command{cmd},
		}
		cmd.FullPath = []string{"mycli", cmd.Name}
		return makeIndex(root)
	}

	t.Run("has file flag", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "upload",
			Flags: []*discovery.Flag{
				{Name: "file", ValueType: "string", Description: "Path to the file"},
			},
		}
		if makeIdxFor(cmd).FileArgFlag(cmd) == "" {
			t.Error("expected FileArgFlag to return non-empty for file flag")
		}
	})

	// Descriptions are not evidence: only the flag name counts.
	t.Run("path only in description is ignored", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "upload",
			Flags: []*discovery.Flag{
				{Name: "input", ValueType: "string", Description: "The file path to upload"},
			},
		}
		if got := makeIdxFor(cmd).FileArgFlag(cmd); got != "" {
			t.Errorf("expected no file flag from description alone, got %q", got)
		}
	})

	// Regressions from the audit: none of these take a file path.
	for _, tc := range []struct {
		name string
		flag *discovery.Flag
	}{
		{"bool --force mentioning files", &discovery.Flag{Name: "force", Description: "ignore nonexistent files"}},
		{"bool --file without value", &discovery.Flag{Name: "file", Description: "treat input as a file"}},
		{"--profile", &discovery.Flag{Name: "profile", ValueType: "string", Description: "profile from config file"}},
		{"--direction", &discovery.Flag{Name: "direction", ValueType: "string", Description: "sort direction"}},
		{"--config-file", &discovery.Flag{Name: "config-file", ValueType: "FILE", Description: "Configuration file"}},
		{"--kubeconfig", &discovery.Flag{Name: "kubeconfig", ValueType: "string", Description: "Path to the kubeconfig file"}},
		{"--config-dir", &discovery.Flag{Name: "config-dir", ValueType: "string", Description: "config dir"}},
	} {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			cmd := &discovery.Command{Name: "sync", Flags: []*discovery.Flag{tc.flag}}
			if got := makeIdxFor(cmd).FileArgFlag(cmd); got != "" {
				t.Errorf("expected no file flag, got %q", got)
			}
		})
	}

	t.Run("token match on compound name", func(t *testing.T) {
		cmd := &discovery.Command{
			Name:  "export",
			Flags: []*discovery.Flag{{Name: "output_path", ValueType: "PATH"}},
		}
		if got := makeIdxFor(cmd).FileArgFlag(cmd); got != "output_path" {
			t.Errorf("expected output_path, got %q", got)
		}
	})

	t.Run("has dir flag", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "scan",
			Flags: []*discovery.Flag{
				{Name: "directory", ValueType: "DIR", Description: "The dir to scan"},
			},
		}
		if makeIdxFor(cmd).FileArgFlag(cmd) == "" {
			t.Error("expected FileArgFlag to return non-empty for dir flag")
		}
	})

	t.Run("inherited file flag", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "deploy",
			InheritedFlags: []*discovery.Flag{
				{Name: "input-file", ValueType: "FILE", Description: "Input file"},
			},
		}
		if makeIdxFor(cmd).FileArgFlag(cmd) == "" {
			t.Error("expected FileArgFlag to return non-empty for inherited file flag")
		}
	})

	t.Run("no file flag", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "status",
			Flags: []*discovery.Flag{
				{Name: "verbose", Description: "Show verbose output"},
			},
		}
		if makeIdxFor(cmd).FileArgFlag(cmd) != "" {
			t.Error("expected FileArgFlag to return empty")
		}
	})
}

func TestFindFileCommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:     "open",
				FullPath: []string{"mycli", "open"},
			},
			{
				Name:     "list",
				FullPath: []string{"mycli", "list"},
			},
			{
				Name:     "upload",
				FullPath: []string{"mycli", "upload"},
				Flags: []*discovery.Flag{
					{Name: "file", ValueType: "string", Description: "File to upload"},
				},
			},
		},
	}
	tree := makeTree(root)

	cmds := makeIndex(tree.Root).FileAccepting()
	if len(cmds) != 2 {
		t.Fatalf("expected 2 file commands (open, upload), got %d", len(cmds))
	}
}

func TestFileArgFlag(t *testing.T) {
	makeIdxFor := func(cmd *discovery.Command) *discovery.CommandIndex {
		root := &discovery.Command{
			Name:        "mycli",
			FullPath:    []string{"mycli"},
			Subcommands: []*discovery.Command{cmd},
		}
		cmd.FullPath = []string{"mycli", cmd.Name}
		return makeIndex(root)
	}

	t.Run("returns file flag name", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "upload",
			Flags: []*discovery.Flag{
				{Name: "file", ValueType: "string", Description: "Path to file"},
			},
		}
		got := makeIdxFor(cmd).FileArgFlag(cmd)
		if got != "file" {
			t.Errorf("expected 'file', got %q", got)
		}
	})

	t.Run("returns empty for no file flag", func(t *testing.T) {
		cmd := &discovery.Command{
			Name: "open",
			Flags: []*discovery.Flag{
				{Name: "verbose", Description: "Verbose mode"},
			},
		}
		got := makeIdxFor(cmd).FileArgFlag(cmd)
		if got != "" {
			t.Errorf("expected empty string, got %q", got)
		}
	})
}

// SA-3: Rejects control characters (active check)

func TestSA3_SkipNilProber(t *testing.T) {
	check := newCheckSA3()
	result := check.Run(context.Background(), &Input{
		Prober: nil,
		Tree:   makeTree(&discovery.Command{Name: "mycli", FullPath: []string{"mycli"}}),
	})

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip for nil prober, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA3_Metadata(t *testing.T) {
	check := newCheckSA3()

	if check.ID() != "SA-3" {
		t.Errorf("expected SA-3, got %s", check.ID())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn, got %s", check.Severity())
	}
	if check.Method() != Active {
		t.Errorf("expected Active, got %s", check.Method())
	}
}

func TestFindStringInputCommand(t *testing.T) {
	t.Run("finds command with string flag", func(t *testing.T) {
		root := &discovery.Command{
			Name:     "mycli",
			FullPath: []string{"mycli"},
			Subcommands: []*discovery.Command{
				{
					Name:     "create",
					FullPath: []string{"mycli", "create"},
					Flags: []*discovery.Flag{
						{Name: "name", ValueType: "string", Description: "Resource name"},
					},
				},
			},
		}
		tree := makeTree(root)
		idx := makeIndex(tree.Root)

		stringCmds := idx.StringInput()
		if len(stringCmds) == 0 {
			t.Fatal("expected to find a command with string input")
		}
		flagName := idx.StringInputFlag(stringCmds[0])
		if flagName != "name" {
			t.Errorf("expected flag 'name', got %q", flagName)
		}
	})

	t.Run("finds leaf command without string flag", func(t *testing.T) {
		root := &discovery.Command{
			Name:     "mycli",
			FullPath: []string{"mycli"},
			Subcommands: []*discovery.Command{
				{
					Name:     "echo",
					FullPath: []string{"mycli", "echo"},
					// No flags, but it is a leaf with depth > 1
				},
			},
		}
		tree := makeTree(root)
		idx := makeIndex(tree.Root)

		stringCmds := idx.StringInput()
		if len(stringCmds) == 0 {
			t.Fatal("expected to find a leaf command")
		}
		flagName := idx.StringInputFlag(stringCmds[0])
		if flagName != "" {
			t.Errorf("expected empty flag name for leaf command, got %q", flagName)
		}
	})

	t.Run("returns empty for root-only tree", func(t *testing.T) {
		root := &discovery.Command{
			Name:     "mycli",
			FullPath: []string{"mycli"},
			// No string flags, no subcommands
		}
		tree := makeTree(root)
		idx := makeIndex(tree.Root)

		stringCmds := idx.StringInput()
		if len(stringCmds) != 0 {
			t.Errorf("expected empty for root-only tree, got %d commands", len(stringCmds))
		}
	})
}

// SA-4: Dry-run support (passive check)

func TestSA4_SkipNoDestructiveCommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true},
			{Name: "show", FullPath: []string{"mycli", "show"}, IsReadOnly: true},
		},
	}

	check := newCheckSA4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusSkip {
		t.Errorf("expected StatusSkip (no mutating commands), got %s: %s", result.Status, result.Detail)
	}
}

func TestSA4_PassAllMutatingHaveDryRun(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:       "create",
				FullPath:   []string{"mycli", "create"},
				IsMutating: true,
				Flags: []*discovery.Flag{
					{Name: "dry-run", Description: "Simulate the operation"},
				},
			},
			{
				Name:       "delete",
				FullPath:   []string{"mycli", "delete"},
				IsMutating: true, IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "dry-run", Description: "Simulate deletion"},
				},
			},
		},
	}

	check := newCheckSA4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusPass {
		t.Errorf("expected StatusPass, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA4_FailMissingDryRun(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{
				Name:       "create",
				FullPath:   []string{"mycli", "create"},
				IsMutating: true,
				Flags: []*discovery.Flag{
					{Name: "dry-run", Description: "Simulate the operation"},
				},
			},
			{
				Name:          "delete",
				FullPath:      []string{"mycli", "delete"},
				IsMutating:    true,
				IsDestructive: true,
				Flags: []*discovery.Flag{
					{Name: "force", Description: "Force deletion"},
				},
			},
		},
	}

	check := newCheckSA4()
	result := check.Run(context.Background(), makeInput(root))

	if result.Status != StatusFail {
		t.Errorf("expected Fail, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA4_PassWithAlternateDryRunNames(t *testing.T) {
	alternateNames := []string{"dryrun", "whatif", "simulate", "dry_run"}

	for _, flagName := range alternateNames {
		t.Run(flagName, func(t *testing.T) {
			root := &discovery.Command{
				Name:     "mycli",
				FullPath: []string{"mycli"},
				Subcommands: []*discovery.Command{
					{
						Name:       "delete",
						FullPath:   []string{"mycli", "delete"},
						IsMutating: true, IsDestructive: true,
						Flags: []*discovery.Flag{
							{Name: flagName, Description: "Simulate"},
						},
					},
				},
			}

			check := newCheckSA4()
			result := check.Run(context.Background(), makeInput(root))

			if result.Status != StatusPass {
				t.Errorf("expected StatusPass for flag --%s, got %s: %s", flagName, result.Status, result.Detail)
			}
		})
	}
}

func TestSA4_Metadata(t *testing.T) {
	check := newCheckSA4()

	if check.ID() != "SA-4" {
		t.Errorf("expected SA-4, got %s", check.ID())
	}
	if check.Category() != CatAutomationSafety {
		t.Errorf("expected automation-safety, got %s", check.Category())
	}
	if check.Severity() != Warn {
		t.Errorf("expected Warn, got %s", check.Severity())
	}
	if check.Method() != Passive {
		t.Errorf("expected Passive, got %s", check.Method())
	}
}

// SA-5: Idempotency indicators

func TestSA5_SkipNoMutating(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true},
		},
	}
	check := newCheckSA5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (no mutating), got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_PassWithIdempotencyFlag(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true,
				Flags: []*discovery.Flag{{Name: "if-not-exists", Description: "Skip if already exists"}}},
		},
	}
	check := newCheckSA5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for --if-not-exists, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_FailCreateWithoutIdempotency(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true},
		},
	}
	check := newCheckSA5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for create without idempotency, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_SkipDeleteOnly(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true},
		},
	}
	check := newCheckSA5()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (delete is inherently idempotent), got %s: %s", result.Status, result.Detail)
	}
}

// SA-6: Read/write command separation

func TestSA6_PassClearSeparation(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "list", FullPath: []string{"mycli", "list"}, IsListLike: true, IsReadOnly: true},
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true},
		},
	}
	check := newCheckSA6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusPass {
		t.Errorf("expected pass for clear separation, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA6_FailMutatingOnly(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
		Subcommands: []*discovery.Command{
			{Name: "create", FullPath: []string{"mycli", "create"}, IsMutating: true},
			{Name: "delete", FullPath: []string{"mycli", "delete"}, IsMutating: true},
		},
	}
	check := newCheckSA6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for mutating-only, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA6_SkipNoCommands(t *testing.T) {
	root := &discovery.Command{
		Name:     "mycli",
		FullPath: []string{"mycli"},
	}
	check := newCheckSA6()
	result := check.Run(context.Background(), makeInput(root))
	if result.Status != StatusSkip {
		t.Errorf("expected skip (no commands), got %s: %s", result.Status, result.Detail)
	}
}

// SA-1: the bypass list must not alias (or mutate) the shared flag list.
func TestSA1_BypassNamesDoNotAliasSharedList(t *testing.T) {
	for _, n := range confirmBypassFlagNames {
		if n == "y" {
			t.Fatal("confirmBypassFlagNames was mutated to contain \"y\"")
		}
	}
	if len(sa1BypassNames) != len(confirmBypassFlagNames)+1 || sa1BypassNames[len(sa1BypassNames)-1] != "y" {
		t.Errorf("sa1BypassNames = %v, want confirmBypassFlagNames + y", sa1BypassNames)
	}
	if len(confirmBypassFlagNames) > 0 && &sa1BypassNames[0] == &confirmBypassFlagNames[0] {
		t.Error("sa1BypassNames shares a backing array with confirmBypassFlagNames")
	}
}

// SA-5 regressions

func sa5Root(subs ...*discovery.Command) *discovery.Command {
	for _, s := range subs {
		s.FullPath = []string{"mycli", s.Name}
	}
	return &discovery.Command{Name: "mycli", FullPath: []string{"mycli"}, Subcommands: subs}
}

func TestSA5_NewCommandCountsAsCreate(t *testing.T) {
	// The parser doesn't flag "new" as mutating; the index does.
	root := sa5Root(&discovery.Command{Name: "new"})
	result := newCheckSA5().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for `new` without idempotency, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_AlreadyExistsErrorIsNotIdempotency(t *testing.T) {
	root := sa5Root(&discovery.Command{Name: "create", IsMutating: true,
		RawHelp: "Create a bucket.\n\nFails with an error if the bucket already exists."})
	result := newCheckSA5().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail: 'fails if already exists' is not idempotency, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_ReplaceFlagIsNotIdempotency(t *testing.T) {
	root := sa5Root(&discovery.Command{Name: "create", IsMutating: true,
		Flags: []*discovery.Flag{{Name: "replace", ValueType: "string", Description: "replace text"}}})
	result := newCheckSA5().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail for --replace, got %s: %s", result.Status, result.Detail)
	}
}

func TestSA5_IdempotencyPhrasesPass(t *testing.T) {
	for _, help := range []string{
		"Create a bucket. This operation is idempotent.",
		"Create a bucket. Does nothing if the bucket already exists.",
		"Create a bucket, skipping it when it already exists.",
		"Create a bucket only if it does not exist.",
	} {
		root := sa5Root(&discovery.Command{Name: "create", IsMutating: true, RawHelp: help})
		result := newCheckSA5().Run(context.Background(), makeInput(root))
		if result.Status != StatusPass {
			t.Errorf("help %q: expected pass, got %s: %s", help, result.Status, result.Detail)
		}
	}
}

func TestSA5_IdempotentSubstringDoesNotMatch(t *testing.T) {
	root := sa5Root(&discovery.Command{Name: "create", IsMutating: true,
		RawHelp: "Create a non-idempotentialish thing."})
	result := newCheckSA5().Run(context.Background(), makeInput(root))
	if result.Status != StatusFail {
		t.Errorf("expected fail (no whole-word match), got %s: %s", result.Status, result.Detail)
	}
}
