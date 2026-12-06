package cmd

import (
	_ "embed"
	"fmt"

	"github.com/spf13/cobra"
)

//go:embed schemas/report.schema.json
var reportSchema []byte

//go:embed schemas/checks.schema.json
var checksSchema []byte

var outputSchemas = map[string][]byte{
	"report": reportSchema,
	"checks": checksSchema,
}

func newSchemaCmd(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "schema [report|checks]",
		Short: "Print the JSON Schema of this tool's JSON output",
		Long: "Print the JSON Schema (draft 2020-12) describing JSON output, so agents can\n" +
			"validate and parse results without guessing.\n\n" +
			"  report  output of `check <target> -o json` (default)\n" +
			"  checks  output of `checks -o json` and `checks <id> -o json`",
		Example:   "  cli-agent-lint schema\n  cli-agent-lint schema checks",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: []string{"report", "checks"},
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "report"
			if len(args) == 1 {
				name = args[0]
			}
			s, ok := outputSchemas[name]
			if !ok {
				return fmt.Errorf("unknown schema %q (valid: report, checks)", name)
			}
			_, err := opts.Out.DataWriter().Write(s)
			return err
		},
	}
}
