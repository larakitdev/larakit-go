package larakit

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"
)

// Exportable enables CSV export for the resource table.
func (s *Resource[T]) Exportable() *Resource[T] {
	s.table.Exportable = true
	return s
}

func csvSafe(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func formatExportCell(c Column, m any) string {
	v := c.path.read(m)
	if v == nil {
		return ""
	}
	var s string
	switch t := v.(type) {
	case time.Time:
		switch c.Look.Format {
		case "date":
			s = t.Format(time.DateOnly)
		case "time":
			s = t.Format(time.TimeOnly)
		default:
			s = t.Format(time.RFC3339)
		}
	default:
		s = fmt.Sprint(v)
	}
	if c.Look.Labels != nil {
		if label, ok := c.Look.Labels[s]; ok {
			s = label
		}
	}
	return csvSafe(s)
}

func exportColumns(columns []Column, requested string) []Column {
	if requested == "" {
		return columns
	}
	byKey := make(map[string]Column, len(columns))
	for _, c := range columns {
		byKey[c.Key] = c
	}
	var out []Column
	for key := range strings.SplitSeq(requested, ",") {
		key = strings.TrimSpace(key)
		if c, ok := byKey[key]; ok {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return columns
	}
	return out
}

func writeCSV[T any](w io.Writer, cols []Column, items []T) error {
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = csvSafe(c.Text)
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	row := make([]string, len(cols))
	for i := range items {
		for j, c := range cols {
			row[j] = formatExportCell(c, &items[i])
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func (s *Resource[T]) export(r *web.Request) *web.Response {
	if !s.table.Exportable {
		return web.Abort(404)
	}
	q := r.URL.Query()
	tab, err := resolveTab(s.tabs, q.Get("tab"))
	if err != nil {
		return web.Invalid("tab", err.Error())
	}
	b, bad := s.narrow(r, r, s.start(r))
	if bad != nil {
		return bad
	}
	if tab != nil && tab.query != nil {
		b = tab.query(r, b)
	}
	if rawIDs := strings.TrimSpace(q.Get("ids")); rawIDs != "" {
		var ids []string
		for part := range strings.SplitSeq(rawIDs, ",") {
			if part = strings.TrimSpace(part); part != "" {
				ids = append(ids, part)
			}
		}
		if len(ids) > bulkLimit {
			return web.Invalid("ids", "These are more than 5000 records. Filter them first.")
		}
		if len(ids) > 0 {
			b = b.WhereIn(s.keyColumn(), keysOf(reflect.TypeFor[T](), ids))
		}
	}
	desc := false
	if sort := cmp.Or(q.Get("sort"), s.sort); sort != "" {
		var key string
		key, desc = strings.CutPrefix(sort, "-")
		i := slices.IndexFunc(s.columns, func(c Column) bool { return c.CanSort && c.Key == key })
		if i < 0 {
			return web.Invalid("sort", "This column can't be sorted.")
		}
		b = order(b, s.columns[i].place, desc)
	}
	if desc {
		b = b.OrderByDesc(s.keyColumn())
	} else {
		b = b.OrderBy(s.keyColumn())
	}
	items, err := b.Limit(bulkLimit + 1).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(items) > bulkLimit {
		return web.Invalid("ids", "These are more than 5000 records. Filter them first.")
	}
	items = slices.DeleteFunc(items, func(m T) bool { return !s.canViewRecord(r, &m) })
	cols := columnsIn(r, exportColumns(s.columns, cmp.Or(q.Get("columns"), q.Get("shown"))))
	return web.StreamDownload(s.name+".csv", func(w io.Writer) error {
		return writeCSV(w, cols, items)
	}).WithHeader("Content-Type", "text/csv; charset=utf-8")
}
