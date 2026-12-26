package larakit

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

const maxImportBytes = 10 * 1024 * 1024

// ImportColumn defines one column accepted by CSV import.
type ImportColumn struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required,omitzero"`
}

type importConfig struct {
	Columns   []ImportColumn `json:"columns"`
	importRow func(ctx context.Context, row map[string]string) error
}

type importRowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// Importable enables CSV import for the resource table.
func (s *Resource[T]) Importable(columns []ImportColumn, importRow func(ctx context.Context, row map[string]string) error) *Resource[T] {
	s.table.Importable = &importConfig{
		Columns:   slices.Clone(columns),
		importRow: importRow,
	}
	return s
}

func (s *Resource[T]) checkImportable() error {
	cfg := s.table.Importable
	if cfg == nil {
		return nil
	}
	var errs []error
	if len(cfg.Columns) == 0 {
		errs = append(errs, fmt.Errorf("larakit: %s: Importable needs at least one column", s.name))
	}
	if cfg.importRow == nil {
		errs = append(errs, fmt.Errorf("larakit: %s: Importable needs an importRow callback", s.name))
	}
	seen := map[string]bool{}
	for _, c := range cfg.Columns {
		if c.Key == "" || c.Label == "" || seen[c.Key] {
			errs = append(errs, fmt.Errorf("larakit: %s: import column %q needs a unique key and a label", s.name, c.Key))
		}
		seen[c.Key] = true
	}
	return errors.Join(errs...)
}

func stripUTF8BOM(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	bom, err := br.Peek(3)
	if err == nil && len(bom) == 3 && bom[0] == 0xEF && bom[1] == 0xBB && bom[2] == 0xBF {
		_, _ = br.Discard(3)
	}
	return br
}

func (s *Resource[T]) importCSV(r *web.Request) *web.Response {
	cfg := s.table.Importable
	if cfg == nil || s.noCreate {
		return web.Abort(404)
	}
	if !s.gate.allows(r, s.name+".create") || (s.create != nil && !s.create(r)) {
		return web.Abort(403)
	}
	in, err := r.Validate[uploadInput]()
	if err != nil {
		return web.Fail(err)
	}
	if in.File.Size > maxImportBytes {
		return web.Invalid("file", "The file may be at most 10 MB.")
	}
	f, err := in.File.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer f.Close()

	cr := csv.NewReader(stripUTF8BOM(f))
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return web.Invalid("file", "The CSV file is empty.")
	}
	if err != nil {
		return web.Invalid("file", "The CSV header could not be read.")
	}

	colIndex := make(map[int]string, len(cfg.Columns))
	present := make(map[string]bool, len(cfg.Columns))
	for idx, raw := range header {
		h := strings.TrimSpace(raw)
		for _, col := range cfg.Columns {
			if present[col.Key] {
				continue
			}
			if strings.EqualFold(h, col.Key) || strings.EqualFold(h, col.Label) {
				colIndex[idx] = col.Key
				present[col.Key] = true
				break
			}
		}
	}
	for _, col := range cfg.Columns {
		if col.Required && !present[col.Key] {
			return web.Invalid("file", fmt.Sprintf("Missing required column %q.", col.Label))
		}
	}

	var rows [][]string
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return web.Invalid("file", "The CSV file could not be parsed.")
		}
		if len(rows) >= bulkLimit {
			return web.Invalid("file", "The CSV file has more than 5000 rows.")
		}
		rows = append(rows, rec)
	}

	imported, failed := 0, 0
	rowErrors := []importRowError{}
	for i, rec := range rows {
		rowNum := i + 1
		rowMap := make(map[string]string, len(colIndex))
		for idx, key := range colIndex {
			if idx < len(rec) {
				// A file is no input that cleanNUL sees.
				rowMap[key] = strings.TrimSpace(strings.ReplaceAll(rec[idx], "\x00", ""))
			} else {
				rowMap[key] = ""
			}
		}
		missing := ""
		for _, col := range cfg.Columns {
			if col.Required && rowMap[col.Key] == "" {
				missing = col.Label
				break
			}
		}
		if missing != "" {
			failed++
			rowErrors = append(rowErrors, importRowError{Row: rowNum, Message: fmt.Sprintf("%s is required.", missing)})
			continue
		}
		if err := cfg.importRow(r, rowMap); err != nil {
			failed++
			rowErrors = append(rowErrors, importRowError{Row: rowNum, Message: rowMessage(r, err)})
			continue
		}
		imported++
	}

	return web.JSON(map[string]any{
		"imported": imported,
		"failed":   failed,
		"errors":   rowErrors,
	})
}

// rowMessage is what a row that was not imported says. The database's own words, with its tables and SQL, are not for
// the visitor, so they go to the log.
func rowMessage(r *web.Request, err error) string {
	if _, ok := errors.AsType[*db.QueryError](err); !ok {
		return err.Error()
	}
	if db.IsUniqueViolation(err) {
		return say(r, "server.taken")
	}
	slog.ErrorContext(r, "larakit: a row was not imported", "error", err)
	return say(r, "page.wentWrong")
}
