package discovery

import (
	"reflect"
	"testing"
)

func TestParseFlagLine_Forms(t *testing.T) {
	tests := []struct {
		name      string
		line      string
		wantName  string
		wantShort string
		wantType  string
		wantEnum  []string
		wantNeg   bool
		wantDesc  string
	}{
		// Cobra / pflag
		{name: "cobra short+long typed", line: "  -o, --output string     Output format",
			wantName: "output", wantShort: "o", wantType: "string", wantDesc: "Output format"},
		{name: "cobra long only typed", line: "      --timeout duration  Request timeout (default 30s)",
			wantName: "timeout", wantType: "duration", wantDesc: "Request timeout (default 30s)"},
		{name: "cobra bool", line: "  -v, --verbose           Enable verbose logging",
			wantName: "verbose", wantShort: "v", wantDesc: "Enable verbose logging"},
		{name: "cobra enum in description braces", line: "  -o, --output string     Output format {json,text,yaml}",
			wantName: "output", wantShort: "o", wantType: "string", wantEnum: []string{"json", "text", "yaml"},
			wantDesc: "Output format {json,text,yaml}"},

		// argparse
		{name: "argparse short-first with value", line: "  -o FORMAT, --output FORMAT   Output format",
			wantName: "output", wantShort: "o", wantType: "FORMAT", wantDesc: "Output format"},
		{name: "argparse short-first token", line: "  -t TOKEN, --token TOKEN  API token",
			wantName: "token", wantShort: "t", wantType: "TOKEN", wantDesc: "API token"},
		{name: "argparse short-first choices", line: "  -o {json,text}, --output {json,text}",
			wantName: "output", wantShort: "o", wantType: "{json,text}", wantEnum: []string{"json", "text"}},
		{name: "argparse choices with desc", line: "  --verbosity {0,1,2,3}  Verbosity level",
			wantName: "verbosity", wantType: "{0,1,2,3}", wantEnum: []string{"0", "1", "2", "3"}, wantDesc: "Verbosity level"},
		{name: "argparse help", line: "  -h, --help            show this help message and exit",
			wantName: "help", wantShort: "h", wantDesc: "show this help message and exit"},

		// Long form first
		{name: "long first then short", line: "  --yes, -y   Skip confirmation",
			wantName: "yes", wantShort: "y", wantDesc: "Skip confirmation"},
		{name: "long first with value then short", line: "  --output FORMAT, -o FORMAT  Output format",
			wantName: "output", wantShort: "o", wantType: "FORMAT", wantDesc: "Output format"},

		// Negatable
		{name: "no- prefix brackets", line: "  --[no-]color   Colorize output",
			wantName: "color", wantNeg: true, wantDesc: "Colorize output"},
		{name: "no- prefix brackets dry-run", line: "      --[no-]dry-run  Preview changes",
			wantName: "dry-run", wantNeg: true, wantDesc: "Preview changes"},
		{name: "click boolean pair", line: "  --debug / --no-debug  Enable debug mode.",
			wantName: "debug", wantNeg: true, wantDesc: "Enable debug mode."},

		// Click
		{name: "click choice", line: "  --format [json|text]  Output format.",
			wantName: "format", wantType: "json|text", wantEnum: []string{"json", "text"}, wantDesc: "Output format."},
		{name: "click short+long choice", line: "  -f, --format [json|text|csv]  Output format.",
			wantName: "format", wantShort: "f", wantType: "json|text|csv", wantEnum: []string{"json", "text", "csv"}, wantDesc: "Output format."},
		{name: "click typed", line: "  -n, --count INTEGER  Number of items.",
			wantName: "count", wantShort: "n", wantType: "INTEGER", wantDesc: "Number of items."},

		// Pipe-separated placeholders
		{name: "bare pipe enum", line: "  --format json|text|short  Output format",
			wantName: "format", wantType: "json|text|short", wantEnum: []string{"json", "text", "short"}, wantDesc: "Output format"},
		{name: "angle pipe enum", line: "  --format <json|text>  Output format",
			wantName: "format", wantType: "json|text", wantEnum: []string{"json", "text"}, wantDesc: "Output format"},

		// --flag=VALUE
		{name: "equals value", line: "  --output=FORMAT   Output format",
			wantName: "output", wantType: "FORMAT", wantDesc: "Output format"},
		{name: "equals angle value with short", line: "  -c, --config=<FILE>  Config file",
			wantName: "config", wantShort: "c", wantType: "FILE", wantDesc: "Config file"},
		{name: "equals brace enum", line: "  --format={json,text}  Output format",
			wantName: "format", wantType: "{json,text}", wantEnum: []string{"json", "text"}, wantDesc: "Output format"},
		{name: "optional equals value", line: "  --color[=WHEN]   Colorize output",
			wantName: "color", wantType: "WHEN", wantDesc: "Colorize output"},

		// Clap
		{name: "clap angle value", line: "    -c, --config <FILE>    Sets a custom config file",
			wantName: "config", wantShort: "c", wantType: "FILE", wantDesc: "Sets a custom config file"},

		// Slash separated
		{name: "slash separated", line: "  -f/--force   Force it",
			wantName: "force", wantShort: "f", wantDesc: "Force it"},

		// Single-space description: words are not mistaken for values.
		{name: "single space desc", line: "  --verbose Enable verbose output",
			wantName: "verbose", wantDesc: "Enable verbose output"},
		{name: "single space desc after value", line: "  --output FILE Write to file",
			wantName: "output", wantType: "FILE", wantDesc: "Write to file"},
		{name: "spec only", line: "  --dry-run",
			wantName: "dry-run"},
		{name: "short only", line: "  -q  Quiet",
			wantShort: "q", wantDesc: "Quiet"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := parseFlagLine(tt.line)
			if f == nil {
				t.Fatalf("parseFlagLine(%q) = nil", tt.line)
			}
			if f.Name != tt.wantName {
				t.Errorf("Name = %q; want %q", f.Name, tt.wantName)
			}
			if f.ShortName != tt.wantShort {
				t.Errorf("ShortName = %q; want %q", f.ShortName, tt.wantShort)
			}
			if f.ValueType != tt.wantType {
				t.Errorf("ValueType = %q; want %q", f.ValueType, tt.wantType)
			}
			if !reflect.DeepEqual(f.EnumValues, tt.wantEnum) {
				t.Errorf("EnumValues = %#v; want %#v", f.EnumValues, tt.wantEnum)
			}
			if f.Negatable != tt.wantNeg {
				t.Errorf("Negatable = %v; want %v", f.Negatable, tt.wantNeg)
			}
			if f.Description != tt.wantDesc {
				t.Errorf("Description = %q; want %q", f.Description, tt.wantDesc)
			}
		})
	}
}

func TestParseFlagLine_NotFlags(t *testing.T) {
	for _, line := range []string{
		"  some description continuation",
		"  - a bullet point",
		"  --",
		"",
	} {
		if f := parseFlagLine(line); f != nil {
			t.Errorf("parseFlagLine(%q) = %+v; want nil", line, f)
		}
	}
}

func TestParseFlagLine_NoPunctuationInNames(t *testing.T) {
	for _, line := range []string{
		"  --yes, -y   Skip confirmation",
		"  --[no-]color   Colorize",
		"  -o FORMAT, --output FORMAT   Output",
		"  --format [json|text]  Output",
		"  --output=FORMAT  Output",
	} {
		f := parseFlagLine(line)
		if f == nil {
			t.Fatalf("parseFlagLine(%q) = nil", line)
		}
		for _, n := range []string{f.Name, f.ShortName} {
			for _, bad := range "[],={}<>| " {
				for _, c := range n {
					if c == bad {
						t.Errorf("parseFlagLine(%q): name %q contains %q", line, n, bad)
					}
				}
			}
		}
	}
}

func TestParseHelpOutput_ArgparseShortFirstAndNegatable(t *testing.T) {
	help := `usage: tool [-h] [-o {json,text}] [--[no-]color]

options:
  -h, --help            show this help message and exit
  -o {json,text}, --output {json,text}
                        output format
  -t TOKEN, --token TOKEN
                        the api token
  --yes, -y             skip confirmation
  --[no-]color          colorize output
`
	cmd := ParseHelpOutput(help, "tool")

	out := cmd.FindFlag("output")
	if out == nil {
		t.Fatalf("--output not found; flags: %v", flagNamesList(cmd.Flags))
	}
	if out.ShortName != "o" || !reflect.DeepEqual(out.EnumValues, []string{"json", "text"}) {
		t.Errorf("output = %+v", out)
	}
	if f := cmd.FindFlag("token"); f == nil || f.ShortName != "t" {
		t.Errorf("token = %+v", f)
	}
	if f := cmd.FindFlag("y"); f == nil || f.Name != "yes" {
		t.Errorf("yes = %+v", f)
	}
	color := cmd.FindFlag("color")
	if color == nil || !color.Negatable {
		t.Errorf("color = %+v", color)
	}
	for _, f := range cmd.Flags {
		if f.Name == "" && f.ShortName == "" {
			t.Errorf("flag with no name: %+v", f)
		}
	}
}

func TestParseUsageFlags_Negatable(t *testing.T) {
	flags := parseUsageFlags([]string{"usage: tool [--[no-]color] [--verbose]"})
	names := map[string]bool{}
	for _, f := range flags {
		names[f.Name] = true
	}
	if !names["color"] || !names["verbose"] {
		t.Errorf("usage flags = %v; want color and verbose", flagNamesList(flags))
	}
}
