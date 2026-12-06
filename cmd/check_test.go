package cmd

import (
	"strings"
	"testing"

	"github.com/Camil-H/cli-agent-lint/checks"
)

func TestBuildFilter_ValidatesCategory(t *testing.T) {
	reg := checks.DefaultRegistry()

	f, _, err := buildFilter(reg, &checkFlags{category: "Flow-Safety"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.Category != checks.CatFlowSafety {
		t.Errorf("category: got %q, want %q", f.Category, checks.CatFlowSafety)
	}

	_, _, err = buildFilter(reg, &checkFlags{category: "flowsafety"})
	if err == nil || !strings.Contains(err.Error(), "unknown category") {
		t.Errorf("expected unknown category error, got %v", err)
	}
}

func TestBuildFilter_SkipIsCaseInsensitiveAndValidated(t *testing.T) {
	reg := checks.DefaultRegistry()

	f, _, err := buildFilter(reg, &checkFlags{skip: []string{"fs-1", " TE-2 "}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !f.SkipIDs["FS-1"] || !f.SkipIDs["TE-2"] {
		t.Errorf("expected FS-1 and TE-2 skipped, got %v", f.SkipIDs)
	}

	_, _, err = buildFilter(reg, &checkFlags{skip: []string{"XX-9"}})
	if err == nil || !strings.Contains(err.Error(), "XX-9") {
		t.Errorf("expected unknown check ID error, got %v", err)
	}
}

func TestBuildFilter_SeverityDoesNotFilterChecks(t *testing.T) {
	reg := checks.DefaultRegistry()

	f, sev, err := buildFilter(reg, &checkFlags{severity: "fail"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.MinSeverity != nil {
		t.Errorf("severity must not be applied to the run filter")
	}
	if sev == nil || *sev != checks.Fail {
		t.Errorf("expected display severity fail, got %v", sev)
	}
	if got, want := len(reg.Filter(f)), len(reg.All()); got != want {
		t.Errorf("all checks should run: got %d, want %d", got, want)
	}
}
