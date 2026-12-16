// Package syncer copies employee rows from the source table to the target
// table. SQL Server 2005 has no MERGE and no table-valued parameters, so
// rows are compared in Go and only changed rows are written, one
// UPDATE or INSERT each.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// Reader reads a table.
type Reader interface {
	Columns(ctx context.Context) ([]Column, error)
	// FetchAll returns every row with values in the order of cols.
	FetchAll(ctx context.Context, cols []string) ([][]any, error)
}

// Writer is the target table.
type Writer interface {
	Reader
	// Insert writes a new row; vals align with cols (key first).
	Insert(ctx context.Context, cols []string, vals []any) error
	// Update sets every non-key column where key = vals[0] and returns rows affected.
	Update(ctx context.Context, cols []string, vals []any) (int64, error)
}

// Notifier receives every finished report (e.g. to email it).
type Notifier interface {
	Notify(r *Report) error
}

// ErrBusy is returned when a sync is already running.
var ErrBusy = errors.New("a sync is already running")

// Options tune a Syncer.
type Options struct {
	KeyColumn      string
	ExcludeColumns []string
	NameColumn     string // shown next to the key in reports
	MaxListed      int    // cap on rows listed in a report
	Timeout        time.Duration
}

// Syncer runs one sync at a time.
type Syncer struct {
	src      Reader
	dst      Writer
	opt      Options
	notifier Notifier

	mu      sync.Mutex
	running bool
	last    *Report
}

// New creates a Syncer.
func New(src Reader, dst Writer, n Notifier, opt Options) *Syncer {
	if opt.MaxListed <= 0 {
		opt.MaxListed = 300
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 30 * time.Minute
	}
	if opt.NameColumn == "" {
		opt.NameColumn = "UHR_FullName_th"
	}
	return &Syncer{src: src, dst: dst, notifier: n, opt: opt}
}

// Last returns the most recent report, or nil.
func (s *Syncer) Last() *Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Running reports whether a sync is in progress.
func (s *Syncer) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Run performs a sync (or a dry run that writes nothing), notifies, and
// stores the report. It returns ErrBusy if another run is in progress.
func (s *Syncer) Run(ctx context.Context, trigger string, dryRun bool) (*Report, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.running = true
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, s.opt.Timeout)
	defer cancel()

	r := &Report{Trigger: trigger, DryRun: dryRun, Start: time.Now()}
	if err := s.run(ctx, r); err != nil {
		r.Err = err.Error()
	}
	r.End = time.Now()
	log.Printf("sync finished: %s", r.Summary())

	if s.notifier != nil {
		if err := s.notifier.Notify(r); err != nil {
			r.MailErr = err.Error()
			log.Printf("report mail failed: %v", err)
		}
	}

	s.mu.Lock()
	s.running = false
	s.last = r
	s.mu.Unlock()
	return r, nil
}

func (s *Syncer) run(ctx context.Context, r *Report) error {
	srcCols, err := s.src.Columns(ctx)
	if err != nil {
		return fmt.Errorf("read source columns: %w", err)
	}
	dstCols, err := s.dst.Columns(ctx)
	if err != nil {
		return fmt.Errorf("read target columns: %w", err)
	}
	plan, err := ResolveColumns(srcCols, dstCols, s.opt.KeyColumn, s.opt.ExcludeColumns)
	if err != nil {
		return err
	}
	r.Columns, r.IgnoredColumns = plan.Target, plan.Ignored
	nameIdx := indexOf(plan.Target, s.opt.NameColumn)

	srcRows, err := s.src.FetchAll(ctx, plan.Source)
	if err != nil {
		return fmt.Errorf("read source rows: %w", err)
	}
	r.SourceCount = len(srcRows)
	if len(srcRows) == 0 {
		return errors.New("source returned 0 rows: sync aborted, target not changed")
	}

	dstRows, err := s.dst.FetchAll(ctx, plan.Target)
	if err != nil {
		return fmt.Errorf("read target rows: %w", err)
	}
	r.TargetCount = len(dstRows)
	existing := make(map[string][]any, len(dstRows))
	for _, row := range dstRows {
		k := keyOf(row[0])
		if _, dup := existing[k]; dup {
			r.TargetDuplicates++
			continue
		}
		existing[k] = row
	}

	seen := make(map[string]bool, len(srcRows))
	for _, row := range srcRows {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("stopped: %w", err)
		}
		k := keyOf(row[0])
		name := ""
		if nameIdx >= 0 && row[nameIdx] != nil {
			name = strings.TrimSpace(toString(row[nameIdx]))
		}
		switch {
		case k == "":
			r.addSkipped(RowIssue{Key: "(blank)", Name: name, Reason: "blank " + s.opt.KeyColumn}, s.opt.MaxListed)
			continue
		case seen[k]:
			r.addSkipped(RowIssue{Key: k, Name: name, Reason: "duplicate in source, first row used"}, s.opt.MaxListed)
			continue
		}
		seen[k] = true
		// write the trimmed key so padding never creates near-duplicates
		row[0] = strings.TrimSpace(toString(row[0]))

		old, found := existing[k]
		if !found {
			if err := s.write(ctx, r, plan.Target, row, false); err != nil {
				r.addFailed(RowIssue{Key: k, Name: name, Reason: err.Error()}, s.opt.MaxListed)
				continue
			}
			r.Inserted++
			r.addChange(Change{Key: k, Name: name, Action: "insert"}, s.opt.MaxListed)
			continue
		}
		changed := diffRow(plan.Target, row, old)
		if len(changed) == 0 {
			r.Unchanged++
			continue
		}
		if err := s.write(ctx, r, plan.Target, row, true); err != nil {
			r.addFailed(RowIssue{Key: k, Name: name, Reason: err.Error()}, s.opt.MaxListed)
			continue
		}
		r.Updated++
		r.addChange(Change{Key: k, Name: name, Action: "update", Columns: changed}, s.opt.MaxListed)
	}
	return nil
}

// write performs the UPDATE or INSERT. An UPDATE that hits no row (the row
// vanished since it was read) falls back to INSERT.
func (s *Syncer) write(ctx context.Context, r *Report, cols []string, row []any, update bool) error {
	if r.DryRun {
		return nil
	}
	if update {
		n, err := s.dst.Update(ctx, cols, row)
		if err != nil || n > 0 {
			return err
		}
	}
	return s.dst.Insert(ctx, cols, row)
}

func indexOf(list []string, name string) int {
	for i, v := range list {
		if strings.EqualFold(v, name) {
			return i
		}
	}
	return -1
}
