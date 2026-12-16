package syncer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTable struct {
	cols    []Column
	rows    [][]any
	failKey string // Insert/Update of this key fails
	block   chan struct{}

	mu      sync.Mutex
	inserts []string
	updates []string
}

func (f *fakeTable) Columns(context.Context) ([]Column, error) {
	if f.block != nil {
		<-f.block
	}
	return f.cols, nil
}

func (f *fakeTable) FetchAll(_ context.Context, want []string) ([][]any, error) {
	idx := map[string]int{}
	for i, c := range f.cols {
		idx[strings.ToLower(c.Name)] = i
	}
	var out [][]any
	for _, r := range f.rows {
		row := make([]any, len(want))
		for i, w := range want {
			row[i] = r[idx[strings.ToLower(w)]]
		}
		out = append(out, row)
	}
	return out, nil
}

func (f *fakeTable) Insert(_ context.Context, _ []string, vals []any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if vals[0] == f.failKey {
		return errors.New("String or binary data would be truncated")
	}
	f.inserts = append(f.inserts, vals[0].(string))
	return nil
}

func (f *fakeTable) Update(_ context.Context, _ []string, vals []any) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if vals[0] == f.failKey {
		return 0, errors.New("conversion failed")
	}
	f.updates = append(f.updates, vals[0].(string))
	return 1, nil
}

type fakeNotifier struct {
	got *Report
	err error
}

func (n *fakeNotifier) Notify(r *Report) error { n.got = r; return n.err }

func newTables() (*fakeTable, *fakeTable) {
	src := &fakeTable{cols: cols("UHR_EmpCode", "UHR_FullName_th", "UHR_Password", "AD_Mail")}
	dst := &fakeTable{cols: cols("UHR_EmpCode", "UHR_FullName_th", "UHR_Password", "UHR_ResignStaff")}
	return src, dst
}

func TestRunClassifiesRows(t *testing.T) {
	src, dst := newTables()
	src.rows = [][]any{
		{"E001", "สมชาย", "secret1", "a@x"},   // unchanged
		{"E002", "สมหญิง", "secret-NEW", "b"}, // update (password)
		{"E003", "New Guy", "pw", "c"},        // insert
		{"  ", "Blank", "pw", "d"},            // skipped blank
		{"E003", "Dup", "pw", "e"},            // skipped duplicate
	}
	dst.rows = [][]any{
		{"E001   ", "สมชาย", "secret1", nil},
		{"e002", "สมหญิง", "secret-OLD", nil},
		{"E999", "Gone From Source", "x", nil}, // never touched
	}
	n := &fakeNotifier{}
	s := New(src, dst, n, Options{KeyColumn: "UHR_EmpCode"})
	r, err := s.Run(context.Background(), "test", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Err != "" {
		t.Fatal(r.Err)
	}
	if r.Inserted != 1 || r.Updated != 1 || r.Unchanged != 1 || r.SkippedCount != 2 || r.FailedCount != 0 {
		t.Fatalf("counts wrong: %s", r.Summary())
	}
	if fmt.Sprint(dst.inserts) != "[E003]" || fmt.Sprint(dst.updates) != "[E002]" {
		t.Fatalf("writes: inserts=%v updates=%v", dst.inserts, dst.updates)
	}
	if n.got != r || s.Last() != r {
		t.Fatal("report not notified/stored")
	}
	for _, c := range r.Changes {
		if c.Action == "update" && fmt.Sprint(c.Columns) != "[UHR_Password]" {
			t.Fatalf("changed columns: %v", c.Columns)
		}
	}
	// values of sensitive columns must never be in the report
	if strings.Contains(fmt.Sprintf("%+v", *r), "secret") {
		t.Fatal("report leaks column values")
	}
	if !strings.Contains(strings.Join(r.IgnoredColumns, ","), "UHR_ResignStaff (target only") {
		t.Fatalf("ignored: %v", r.IgnoredColumns)
	}
}

func TestRunIsolatesFailedRow(t *testing.T) {
	src, dst := newTables()
	src.rows = [][]any{{"A", "a", "p", nil}, {"BAD", "b", "p", nil}, {"C", "c", "p", nil}}
	dst.failKey = "BAD"
	r, _ := New(src, dst, nil, Options{KeyColumn: "UHR_EmpCode"}).Run(context.Background(), "test", false)
	if r.Inserted != 2 || r.FailedCount != 1 || r.Failed[0].Key != "BAD" || r.OK() {
		t.Fatalf("got %s failed=%v", r.Summary(), r.Failed)
	}
}

func TestRunAbortsOnEmptySource(t *testing.T) {
	src, dst := newTables()
	dst.rows = [][]any{{"A", "a", "p", nil}}
	r, _ := New(src, dst, nil, Options{KeyColumn: "UHR_EmpCode"}).Run(context.Background(), "test", false)
	if !strings.Contains(r.Err, "0 rows") || len(dst.inserts)+len(dst.updates) != 0 {
		t.Fatalf("expected abort, got %s", r.Summary())
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	src, dst := newTables()
	src.rows = [][]any{{"A", "a", "p", nil}, {"B", "b", "new", nil}}
	dst.rows = [][]any{{"B", "b", "old", nil}}
	r, _ := New(src, dst, nil, Options{KeyColumn: "UHR_EmpCode"}).Run(context.Background(), "test", true)
	if r.Inserted != 1 || r.Updated != 1 || len(dst.inserts)+len(dst.updates) != 0 {
		t.Fatalf("dry run wrote: %s", r.Summary())
	}
}

func TestMailErrorDoesNotFailRun(t *testing.T) {
	src, dst := newTables()
	src.rows = [][]any{{"A", "a", "p", nil}}
	n := &fakeNotifier{err: errors.New("dial tcp: connection refused")}
	r, _ := New(src, dst, n, Options{KeyColumn: "UHR_EmpCode"}).Run(context.Background(), "test", false)
	if r.Inserted != 1 || r.MailErr == "" || r.Err != "" {
		t.Fatalf("got %+v", r)
	}
}

func TestRunRejectsOverlap(t *testing.T) {
	src, dst := newTables()
	src.rows = [][]any{{"A", "a", "p", nil}}
	src.block = make(chan struct{})
	s := New(src, dst, nil, Options{KeyColumn: "UHR_EmpCode"})
	done := make(chan struct{})
	go func() { s.Run(context.Background(), "a", false); close(done) }()
	for !s.Running() {
		time.Sleep(time.Millisecond)
	}
	if _, err := s.Run(context.Background(), "b", false); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
	close(src.block)
	<-done
}
