package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Camil-H/cli-agent-lint/checks"
	"github.com/Camil-H/cli-agent-lint/report"
)

// validate checks doc against the subset of JSON Schema used by our schemas:
// type, required, additionalProperties:false, properties, items, enum,
// pattern, oneOf and local $ref. It returns every violation found.
func validate(root, schema map[string]any, doc any, path string) []string {
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/$defs/")
		return validate(root, root["$defs"].(map[string]any)[name].(map[string]any), doc, path)
	}
	if alts, ok := schema["oneOf"].([]any); ok {
		matches := 0
		for _, a := range alts {
			if len(validate(root, a.(map[string]any), doc, path)) == 0 {
				matches++
			}
		}
		if matches != 1 {
			return []string{fmt.Sprintf("%s: matches %d of oneOf, want 1", path, matches)}
		}
		return nil
	}

	var errs []string
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if e == doc {
				found = true
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: %v not in enum %v", path, doc, enum))
		}
	}
	if pat, ok := schema["pattern"].(string); ok {
		if s, _ := doc.(string); !regexp.MustCompile(pat).MatchString(s) {
			errs = append(errs, fmt.Sprintf("%s: %q does not match %s", path, s, pat))
		}
	}

	switch schema["type"] {
	case "object":
		obj, ok := doc.(map[string]any)
		if !ok {
			return append(errs, fmt.Sprintf("%s: want object, got %T", path, doc))
		}
		props, _ := schema["properties"].(map[string]any)
		for _, r := range asSlice(schema["required"]) {
			if _, ok := obj[r.(string)]; !ok {
				errs = append(errs, fmt.Sprintf("%s: missing required %q", path, r))
			}
		}
		for k, v := range obj {
			ps, ok := props[k].(map[string]any)
			if !ok {
				if schema["additionalProperties"] == false {
					errs = append(errs, fmt.Sprintf("%s: unexpected property %q", path, k))
				}
				continue
			}
			errs = append(errs, validate(root, ps, v, path+"."+k)...)
		}
	case "array":
		arr, ok := doc.([]any)
		if !ok {
			return append(errs, fmt.Sprintf("%s: want array, got %T", path, doc))
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, v := range arr {
				errs = append(errs, validate(root, items, v, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	case "string":
		if _, ok := doc.(string); !ok {
			errs = append(errs, fmt.Sprintf("%s: want string, got %T", path, doc))
		}
	case "integer", "number":
		if _, ok := doc.(float64); !ok {
			errs = append(errs, fmt.Sprintf("%s: want number, got %T", path, doc))
		}
	case "boolean":
		if _, ok := doc.(bool); !ok {
			errs = append(errs, fmt.Sprintf("%s: want boolean, got %T", path, doc))
		}
	}
	return errs
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func mustSchema(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	return s
}

func TestReportSchemaMatchesOutput(t *testing.T) {
	schema := mustSchema(t, reportSchema)

	// One result per status/severity combination the formatter can emit.
	var results []*checks.Result
	statuses := []checks.Status{checks.StatusPass, checks.StatusFail, checks.StatusSkip, checks.StatusError}
	severities := []checks.Severity{checks.Info, checks.Warn, checks.Fail}
	n := 0
	for _, st := range statuses {
		for _, sev := range severities {
			n++
			r := &checks.Result{
				CheckID:        fmt.Sprintf("FS-%d", n),
				CheckName:      "name",
				Category:       checks.AllCategories()[n%len(checks.AllCategories())],
				Severity:       sev,
				Status:         st,
				Method:         checks.Method(n % 2),
				Recommendation: "rec",
				Detail:         "detail",
			}
			if st == checks.StatusError {
				r.Error = fmt.Errorf("boom")
			}
			results = append(results, r)
		}
	}

	for name, rpt := range map[string]*report.Report{
		"mixed":    report.NewReport(results, "/bin/x", "1.0", time.Second),
		"ungraded": report.NewReport(nil, "/bin/x", "", time.Second),
	} {
		var buf bytes.Buffer
		if err := (&report.JSONFormatter{}).Format(&buf, rpt); err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		for _, e := range validate(schema, schema, doc, "$") {
			t.Errorf("%s report: %s", name, e)
		}
	}
}

func TestChecksSchemaMatchesOutput(t *testing.T) {
	schema := mustSchema(t, checksSchema)
	reg := checks.DefaultRegistry()

	var list []jsonCheckInfo
	for _, c := range reg.All() {
		list = append(list, jsonCheckInfo{
			ID: c.ID(), Name: c.Name(), Category: string(c.Category()),
			Severity: c.Severity().String(), Method: c.Method().String(),
			Recommendation: c.Recommendation(),
		})
	}
	for name, v := range map[string]any{"list": list, "single": list[0]} {
		raw, _ := json.Marshal(v)
		var doc any
		_ = json.Unmarshal(raw, &doc)
		for _, e := range validate(schema, schema, doc, "$") {
			t.Errorf("%s: %s", name, e)
		}
	}
}

func TestReportSchemaRejectsUnknownField(t *testing.T) {
	schema := mustSchema(t, reportSchema)
	doc := map[string]any{"version": "1", "surprise": true}
	errs := validate(schema, schema, doc, "$")
	if !strings.Contains(strings.Join(errs, "\n"), `unexpected property "surprise"`) {
		t.Errorf("validator should flag unknown fields, got %v", errs)
	}
}
