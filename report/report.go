package report

import (
	"time"

	"github.com/Camil-H/cli-agent-lint/checks"
)

type Grade string

const (
	GradeA Grade = "A"
	GradeB Grade = "B"
	GradeC Grade = "C"
	GradeD Grade = "D"
	GradeF Grade = "F"
	// GradeNone is used when no check produced a gradable result (every
	// selected check was skipped or errored), so there is nothing to score.
	GradeNone Grade = "N/A"
)

func GradeFromPercent(pct float64) Grade {
	switch {
	case pct >= 90:
		return GradeA
	case pct >= 70:
		return GradeB
	case pct >= 50:
		return GradeC
	case pct >= 30:
		return GradeD
	default:
		return GradeF
	}
}

func GradeLabel(g Grade) string {
	switch g {
	case GradeA:
		return "Agent-ready"
	case GradeB:
		return "Mostly ready, some gaps"
	case GradeC:
		return "Significant gaps"
	case GradeD:
		return "Major work needed"
	case GradeF:
		return "Not agent-ready"
	case GradeNone:
		return "No gradable checks"
	default:
		return ""
	}
}

type CategoryScore struct {
	Category checks.Category
	Earned   int
	Possible int
	Percent  float64
	Results  []*checks.Result
}

type Report struct {
	TargetPath    string
	TargetVersion string
	Timestamp     time.Time
	Duration      time.Duration
	Results       []*checks.Result
	Categories    []*CategoryScore
	TotalEarned   int
	TotalPossible int
	Percent       float64
	Grade         Grade
}

func NewReport(results []*checks.Result, targetPath string, targetVersion string, duration time.Duration) *Report {
	checks.SortResultsByCategory(results)

	r := &Report{
		TargetPath:    targetPath,
		TargetVersion: targetVersion,
		Timestamp:     time.Now(),
		Duration:      duration,
		Results:       results,
	}

	catMap := make(map[checks.Category]*CategoryScore)
	var catOrder []checks.Category

	for _, res := range results {
		cs, ok := catMap[res.Category]
		if !ok {
			cs = &CategoryScore{Category: res.Category}
			catMap[res.Category] = cs
			catOrder = append(catOrder, res.Category)
		}
		cs.Results = append(cs.Results, res)
		earned := res.Points()
		possible := res.MaxPoints()
		cs.Earned += earned
		cs.Possible += possible
		r.TotalEarned += earned
		r.TotalPossible += possible
	}

	for _, cat := range catOrder {
		cs := catMap[cat]
		if cs.Possible > 0 {
			cs.Percent = float64(cs.Earned) / float64(cs.Possible) * 100
		}
		r.Categories = append(r.Categories, cs)
	}

	if r.TotalPossible > 0 {
		r.Percent = float64(r.TotalEarned) / float64(r.TotalPossible) * 100
		r.Grade = GradeFromPercent(r.Percent)
	} else {
		r.Grade = GradeNone
	}

	return r
}

func (r *Report) HasCriticalFailures() bool {
	for _, res := range r.Results {
		if res.Severity == checks.Fail && res.Status != checks.StatusPass && res.Status != checks.StatusSkip {
			return true
		}
	}
	return false
}

type Summary struct {
	Total int
	Pass  int
	Warn  int
	Fail  int
	Info  int // failed checks whose severity is Info (advisory only)
	Skip  int
	Error int
}

func (r *Report) GetSummary() Summary {
	var s Summary
	for _, res := range r.Results {
		s.Total++
		switch res.Status {
		case checks.StatusPass:
			s.Pass++
		case checks.StatusFail:
			switch res.Severity {
			case checks.Fail:
				s.Fail++
			case checks.Warn:
				s.Warn++
			default:
				s.Info++
			}
		case checks.StatusSkip:
			s.Skip++
		case checks.StatusError:
			s.Error++
		}
	}
	return s
}

// AttentionCount counts failed checks of Fail and Warn severity. Info-severity
// failures are advisory and counted separately in Summary.Info.
func (r *Report) AttentionCount() (total, failCount, warnCount int) {
	for _, res := range r.Results {
		if res.Status != checks.StatusFail {
			continue
		}
		switch res.Severity {
		case checks.Fail:
			failCount++
		case checks.Warn:
			warnCount++
		default:
			continue
		}
		total++
	}
	return
}

// WithMinSeverity returns a copy of the report whose Results (and per-category
// Results) only include checks at or above min. Scores, percentages and the
// grade are left unchanged: severity filters what is shown, not what is scored.
func (r *Report) WithMinSeverity(min checks.Severity) *Report {
	keep := func(in []*checks.Result) []*checks.Result {
		out := make([]*checks.Result, 0, len(in))
		for _, res := range in {
			if res.Severity >= min {
				out = append(out, res)
			}
		}
		return out
	}
	cp := *r
	cp.Results = keep(r.Results)
	cp.Categories = make([]*CategoryScore, 0, len(r.Categories))
	for _, cs := range r.Categories {
		c := *cs
		c.Results = keep(cs.Results)
		cp.Categories = append(cp.Categories, &c)
	}
	return &cp
}
