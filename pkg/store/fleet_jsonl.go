package store

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strings"

	"gelt/internal/money"
)

var ratText = regexp.MustCompile(`^-?[0-9]+/[1-9][0-9]*$`)

func importDecimal(s string) (money.Decimal, error) {
	if len(s) <= 4096 && ratText.MatchString(s) {
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			return money.Decimal{}, errors.New("invalid rational")
		}
		places, exact := r.FloatPrec()
		if !exact || places > 4096 {
			return money.Decimal{}, errors.New("rational has no representable exact decimal")
		}
		s = r.FloatString(places)
	}
	return money.Parse(s)
}

// ImportJSONL reads the v1 row stream atomically. No input file is opened
// for writing. Decimal fields are quoted decimal or exact rational strings.
func (s *FleetStore) ImportJSONL(ctx context.Context, r io.Reader) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		in := bufio.NewReader(r)
		for line := 1; ; line++ {
			raw, err := in.ReadBytes('\n')
			if err != nil && err != io.EOF {
				return err
			}
			if len(raw) > 0 {
				if e := importRow(ctx, tx, raw); e != nil && !errors.Is(e, ErrDuplicate) {
					return fmt.Errorf("line %d: %w", line, e)
				}
			}
			if err == io.EOF {
				return nil
			}
		}
	})
}

func importRow(ctx context.Context, tx *sql.Tx, raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return errors.New("expected row object")
	}
	row := map[string]any{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		if _, found := row[name]; !ok || found {
			return errors.New("invalid or duplicate field")
		}
		value, err := dec.Token()
		if err != nil {
			return err
		}
		row[name] = value
	}
	if end, e := dec.Token(); e != nil || end != json.Delim('}') {
		return errors.New("invalid row")
	}
	if _, e := dec.Token(); e != io.EOF {
		return errors.New("trailing row data")
	}
	for _, t := range fleetTables {
		if row["table"] != t.name {
			continue
		}
		cols := strings.Split(t.columns, ",")
		if len(row) != len(cols)+1 {
			return errors.New("unexpected row fields")
		}
		args := make([]any, len(cols))
		for i, col := range cols {
			val, exists := row[col]
			if !exists {
				return fmt.Errorf("missing %s", col)
			}
			if decimalColumn(col) && val != nil {
				text, ok := val.(string)
				if !ok {
					return errors.New("expected quoted decimal")
				}
				val, err = importDecimal(text)
				if err != nil {
					return fmt.Errorf("%s: %w", col, err)
				}
			} else if col == "seq" {
				number, ok := val.(json.Number)
				if !ok {
					return errors.New("expected integer sequence")
				}
				val, err = number.Int64()
				if err != nil {
					return err
				}
			}
			args[i] = val
		}
		return t.insert(ctx, tx, args...)
	}
	return errors.New("unknown fleet table")
}

// ExportJSONL uses one read snapshot, fixed table order and primary-key order.
func (s *FleetStore) ExportJSONL(ctx context.Context, w io.Writer) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	enc := json.NewEncoder(w)
	for _, t := range fleetTables {
		if err = t.export(ctx, tx, enc); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (t fleetTable) export(ctx context.Context, tx *sql.Tx, enc *json.Encoder) error {
	rows, err := tx.QueryContext(ctx, "SELECT "+t.columns+" FROM "+t.name+" ORDER BY "+t.order) //nolint:gosec // Only compile-time fleetTable identifiers.
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	cols := strings.Split(t.columns, ",")
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range values {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(dest...); err != nil {
			return err
		}
		row := map[string]any{"table": t.name}
		for i, col := range cols {
			if decimalColumn(col) && values[i] != nil {
				text, ok := values[i].(string)
				d, e := money.Parse(text)
				if !ok || e != nil || d.String() != text {
					return fmt.Errorf("noncanonical %s.%s", t.name, col)
				}
			}
			row[col] = values[i]
		}
		if err = enc.Encode(row); err != nil {
			return err
		}
	}
	return rows.Err()
}
