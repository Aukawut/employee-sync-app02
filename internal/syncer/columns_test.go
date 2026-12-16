package syncer

import (
	"reflect"
	"testing"
	"time"
)

func cols(names ...string) []Column {
	out := make([]Column, len(names))
	for i, n := range names {
		out[i] = Column{Name: n}
	}
	return out
}

func TestResolveColumns(t *testing.T) {
	src := cols("UHR_Prefix_th", "UHR_EmpCode", "UHR_Email", "AD_Mail", "UHR_Remark1", "RowID")
	dst := cols("uhr_empcode", "UHR_EMAIL", "UHR_ResignStaff", "UHR_Prefix_th", "UHR_Remark1")
	dst = append(dst, Column{Name: "RowID", IsIdentity: true})

	p, err := ResolveColumns(src, dst, "UHR_EmpCode", []string{"UHR_Remark1"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"UHR_EmpCode", "UHR_Prefix_th", "UHR_Email"}; !reflect.DeepEqual(p.Source, want) {
		t.Fatalf("source = %v, want %v", p.Source, want)
	}
	if want := []string{"uhr_empcode", "UHR_Prefix_th", "UHR_EMAIL"}; !reflect.DeepEqual(p.Target, want) {
		t.Fatalf("target = %v, want %v", p.Target, want)
	}
	wantIgnored := []string{"AD_Mail (source only)", "UHR_Remark1 (excluded)", "RowID (identity in target)", "UHR_ResignStaff (target only, untouched)"}
	if !reflect.DeepEqual(p.Ignored, wantIgnored) {
		t.Fatalf("ignored = %v, want %v", p.Ignored, wantIgnored)
	}
}

func TestResolveColumnsMissingKey(t *testing.T) {
	if _, err := ResolveColumns(cols("A", "B"), cols("A", "B"), "UHR_EmpCode", nil); err == nil {
		t.Fatal("expected error when key missing")
	}
}

func TestEqualValues(t *testing.T) {
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name string
		a, b any
		want bool
	}{
		{"nil nil", nil, nil, true},
		{"nil vs empty", nil, "", false},
		{"empty vs nil", "", nil, false},
		{"char padding", "ABC   ", "ABC", true},
		{"leading space matters", " ABC", "ABC", false},
		{"thai text", "นาย", "นาย", true},
		{"datetime2 vs datetime ms", base.Add(123456789 * time.Nanosecond), base.Add(123 * time.Millisecond), true},
		{"datetime2 rounding up", base.Add(999900 * time.Microsecond), base.Add(time.Second), true},
		{"different day", base, base.AddDate(0, 0, 1), false},
		{"decimal scale", "1.50", "1.5", true},
		{"int widths", int64(5), int32(5), true},
		{"bit vs int", true, int64(1), true},
		{"code leading zero", "0012", "12", false},
		{"phone text", "0812345678", "0812345678", true},
		{"int vs numeric string", int64(42), "42", true},
		{"changed text", "a", "b", false},
	}
	for _, c := range cases {
		if got := equalValues(c.a, c.b); got != c.want {
			t.Errorf("%s: equalValues(%v, %v) = %v, want %v", c.name, c.a, c.b, got, c.want)
		}
	}
}

func TestDiffRowSkipsKey(t *testing.T) {
	got := diffRow([]string{"K", "A", "B"}, []any{"1", "x", "y"}, []any{"2", "x", "z"})
	if !reflect.DeepEqual(got, []string{"B"}) {
		t.Fatalf("got %v", got)
	}
}
