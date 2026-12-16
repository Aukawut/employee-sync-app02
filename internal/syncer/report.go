package syncer

import (
	"fmt"
	"time"
)

// Change is one row written to the target. Only column names are kept,
// never values, so passwords and tokens cannot leak into reports.
type Change struct {
	Key     string   `json:"key"`
	Name    string   `json:"name,omitempty"`
	Action  string   `json:"action"` // insert | update
	Columns []string `json:"columns,omitempty"`
}

// RowIssue is a row that was skipped or failed.
type RowIssue struct {
	Key    string `json:"key"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

// Report is the outcome of one run.
type Report struct {
	Trigger          string     `json:"trigger"` // schedule | api | cli
	DryRun           bool       `json:"dry_run"`
	Start            time.Time  `json:"start"`
	End              time.Time  `json:"end"`
	SourceCount      int        `json:"source_count"`
	TargetCount      int        `json:"target_count"`
	TargetDuplicates int        `json:"target_duplicates"`
	Inserted         int        `json:"inserted"`
	Updated          int        `json:"updated"`
	Unchanged        int        `json:"unchanged"`
	FailedCount      int        `json:"failed_count"`
	SkippedCount     int        `json:"skipped_count"`
	Changes          []Change   `json:"changes,omitempty"`
	Failed           []RowIssue `json:"failed,omitempty"`
	Skipped          []RowIssue `json:"skipped,omitempty"`
	Truncated        bool       `json:"truncated"` // lists were capped
	Columns          []string   `json:"columns,omitempty"`
	IgnoredColumns   []string   `json:"ignored_columns,omitempty"`
	Err              string     `json:"error,omitempty"`
	MailErr          string     `json:"mail_error,omitempty"`
}

// OK is true when the run finished with no fatal error and no failed rows.
func (r *Report) OK() bool { return r.Err == "" && r.FailedCount == 0 }

// Duration of the run.
func (r *Report) Duration() time.Duration { return r.End.Sub(r.Start).Round(time.Millisecond) }

// Summary is a one-line description.
func (r *Report) Summary() string {
	s := fmt.Sprintf("source=%d target=%d inserted=%d updated=%d unchanged=%d failed=%d skipped=%d in %s",
		r.SourceCount, r.TargetCount, r.Inserted, r.Updated, r.Unchanged, r.FailedCount, r.SkippedCount, r.Duration())
	if r.DryRun {
		s = "[dry run] " + s
	}
	if r.Err != "" {
		s += " error=" + r.Err
	}
	return s
}

func (r *Report) addChange(c Change, max int) {
	if len(r.Changes) < max {
		r.Changes = append(r.Changes, c)
	} else {
		r.Truncated = true
	}
}

func (r *Report) addFailed(i RowIssue, max int) {
	r.FailedCount++
	if len(r.Failed) < max {
		r.Failed = append(r.Failed, i)
	} else {
		r.Truncated = true
	}
}

func (r *Report) addSkipped(i RowIssue, max int) {
	r.SkippedCount++
	if len(r.Skipped) < max {
		r.Skipped = append(r.Skipped, i)
	} else {
		r.Truncated = true
	}
}
