// Package db implements syncer.Reader / syncer.Writer on SQL Server.
// Only plain SELECT / UPDATE / INSERT and sys.columns are used, so the same
// code runs against SQL Server 2005 and 2022.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	mssql "github.com/microsoft/go-mssqldb"

	"employee-sync/internal/syncer"
)

// Table is one SQL Server table.
type Table struct {
	db          *sql.DB
	schema      string
	table       string
	columnTypes map[string]string // lower(name) -> lower(type), filled by Columns
}

// Open prepares a connection pool. It does not dial: the service must start
// even when a database is down, and each sync reconnects as needed.
func Open(dsn, schema, table string) (*Table, error) {
	conn, err := sql.Open("sqlserver", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(2)
	conn.SetConnMaxIdleTime(5 * time.Minute)
	return &Table{db: conn, schema: schema, table: table, columnTypes: map[string]string{}}, nil
}

// Close releases the pool.
func (t *Table) Close() error { return t.db.Close() }

// Ping checks the connection.
func (t *Table) Ping(ctx context.Context) error { return t.db.PingContext(ctx) }

func quote(name string) string { return "[" + strings.ReplaceAll(name, "]", "]]") + "]" }

func (t *Table) fullName() string { return quote(t.schema) + "." + quote(t.table) }

// Columns lists the table's columns in ordinal order.
func (t *Table) Columns(ctx context.Context) ([]syncer.Column, error) {
	rows, err := t.db.QueryContext(ctx, `
SELECT c.name, TYPE_NAME(c.user_type_id), c.is_identity, c.is_computed
FROM sys.columns c
WHERE c.object_id = OBJECT_ID(@p1)
ORDER BY c.column_id`, t.fullName())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []syncer.Column
	for rows.Next() {
		var c syncer.Column
		if err := rows.Scan(&c.Name, &c.DataType, &c.IsIdentity, &c.IsComputed); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("table %s not found or has no columns", t.fullName())
	}
	t.columnTypes = map[string]string{}
	for _, c := range out {
		t.columnTypes[strings.ToLower(c.Name)] = strings.ToLower(c.DataType)
	}
	return out, nil
}

// FetchAll reads every row. DECIMAL/MONEY values are returned as strings so
// they can be compared and written back without losing precision.
func (t *Table) FetchAll(ctx context.Context, cols []string) ([][]any, error) {
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = quote(c)
	}
	rows, err := t.db.QueryContext(ctx, "SELECT "+strings.Join(q, ",")+" FROM "+t.fullName())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	asText := make([]bool, len(types))
	for i, ct := range types {
		switch ct.DatabaseTypeName() {
		case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
			asText[i] = true
		}
	}

	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok && asText[i] {
				vals[i] = string(b)
			}
		}
		out = append(out, vals)
	}
	return out, rows.Err()
}

// keyParam sends the key as VARCHAR when the column is (VAR)CHAR so SQL
// Server can seek the index instead of converting every row to NVARCHAR.
func (t *Table) keyParam(col string, v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch t.columnTypes[strings.ToLower(col)] {
	case "varchar", "char":
		if isASCII(s) {
			return mssql.VarChar(s)
		}
	}
	return s
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

// Insert adds one row. vals[i] belongs to cols[i].
func (t *Table) Insert(ctx context.Context, cols []string, vals []any) error {
	names := make([]string, len(cols))
	params := make([]string, len(cols))
	args := make([]any, len(vals))
	copy(args, vals)
	args[0] = t.keyParam(cols[0], vals[0])
	for i, c := range cols {
		names[i] = quote(c)
		params[i] = fmt.Sprintf("@p%d", i+1)
	}
	_, err := t.db.ExecContext(ctx, "INSERT INTO "+t.fullName()+" ("+strings.Join(names, ",")+") VALUES ("+strings.Join(params, ",")+")", args...)
	return err
}

// Update sets cols[1:] where cols[0] = vals[0].
func (t *Table) Update(ctx context.Context, cols []string, vals []any) (int64, error) {
	sets := make([]string, 0, len(cols)-1)
	args := make([]any, 0, len(vals))
	for i := 1; i < len(cols); i++ {
		sets = append(sets, fmt.Sprintf("%s=@p%d", quote(cols[i]), i))
		args = append(args, vals[i])
	}
	args = append(args, t.keyParam(cols[0], vals[0]))
	q := fmt.Sprintf("UPDATE %s SET %s WHERE %s=@p%d", t.fullName(), strings.Join(sets, ","), quote(cols[0]), len(cols))
	res, err := t.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
