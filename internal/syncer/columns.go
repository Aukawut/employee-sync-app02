package syncer

import (
	"fmt"
	"strings"
)

// Column is one column of a table as reported by sys.columns.
type Column struct {
	Name       string
	DataType   string
	IsIdentity bool
	IsComputed bool
}

// ColumnPlan says which columns are copied and which are left out.
type ColumnPlan struct {
	Source  []string // names as spelled in the source, key first
	Target  []string // matching names as spelled in the target, key first
	Ignored []string // human-readable reasons for columns not synced
}

// ResolveColumns intersects source and target columns (case-insensitive).
// The key column comes first. Identity and computed target columns and the
// exclude list are never written.
func ResolveColumns(src, dst []Column, key string, exclude []string) (ColumnPlan, error) {
	var plan ColumnPlan
	dstBy := map[string]Column{}
	for _, c := range dst {
		dstBy[strings.ToLower(c.Name)] = c
	}
	excl := map[string]bool{}
	for _, e := range exclude {
		excl[strings.ToLower(e)] = true
	}
	srcSeen := map[string]bool{}
	keyL := strings.ToLower(key)

	var keySrc, keyDst string
	for _, s := range src {
		l := strings.ToLower(s.Name)
		srcSeen[l] = true
		d, ok := dstBy[l]
		switch {
		case !ok:
			plan.Ignored = append(plan.Ignored, s.Name+" (source only)")
		case l == keyL:
			keySrc, keyDst = s.Name, d.Name
		case excl[l]:
			plan.Ignored = append(plan.Ignored, s.Name+" (excluded)")
		case d.IsIdentity:
			plan.Ignored = append(plan.Ignored, s.Name+" (identity in target)")
		case d.IsComputed:
			plan.Ignored = append(plan.Ignored, s.Name+" (computed in target)")
		default:
			plan.Source = append(plan.Source, s.Name)
			plan.Target = append(plan.Target, d.Name)
		}
	}
	for _, d := range dst {
		if !srcSeen[strings.ToLower(d.Name)] {
			plan.Ignored = append(plan.Ignored, d.Name+" (target only, untouched)")
		}
	}
	if keySrc == "" {
		return ColumnPlan{}, fmt.Errorf("key column %q must exist in both source and target", key)
	}
	plan.Source = append([]string{keySrc}, plan.Source...)
	plan.Target = append([]string{keyDst}, plan.Target...)
	if len(plan.Target) < 2 {
		return ColumnPlan{}, fmt.Errorf("no common columns besides the key")
	}
	return plan, nil
}
