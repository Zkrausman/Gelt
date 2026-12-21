package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gelt/internal/money"
)

type FleetStore struct{ db *sql.DB }

func (s *FleetStore) Close() error { return s.db.Close() }

var (
	ErrDuplicate = errors.New("duplicate fleet record")
	ErrConflict  = errors.New("conflicting fleet record")
)

type Strategy struct {
	ID, RuleDigest, Symbol, SchemaName, Stage, ConfigJSON string
	CreatedUTC                                            time.Time
}
type MarketBar struct {
	Symbol, Timeframe              string
	Timestamp                      time.Time
	Open, High, Low, Close, Volume money.Decimal
	Source                         string
}
type VirtualBook struct {
	StrategyID, Mode                                                  string
	Cash, Qty, Basis, RealizedPnL, Fees, Equity, PeakEquity, Drawdown money.Decimal
	LastBar                                                           time.Time
	Freshness                                                         string
}
type FleetFill struct {
	ID, Side                        string
	Qty, Price, FeeUSD, SlippageUSD money.Decimal
}
type BarStep struct {
	Bar     MarketBar
	Book    VirtualBook
	Fills   []FleetFill
	Regime  string
	Initial *money.Decimal
}
type LifecycleReceipt struct {
	IdempotencyKey                                                      string
	Seq                                                                 int64
	Timestamp                                                           time.Time
	StrategyID, FromStage, ToStage, RuleDigest, ReasonCode, MetricsJSON string
}
type FleetAlert struct {
	ID                                                 string
	Timestamp                                          time.Time
	EventType, Severity, StrategyID, Message, Decision string
}

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func (s *FleetStore) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *FleetStore) RegisterStrategy(ctx context.Context, v Strategy) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return strategies.insert(ctx, tx, v.ID, v.RuleDigest, v.Symbol, v.SchemaName, v.Stage, v.ConfigJSON, timestamp(v.CreatedUTC))
	})
}
func (s *FleetStore) AppendReceipt(ctx context.Context, v LifecycleReceipt) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return receipts.insert(ctx, tx, v.IdempotencyKey, v.Seq, timestamp(v.Timestamp), v.StrategyID, v.FromStage, v.ToStage, v.RuleDigest, v.ReasonCode, v.MetricsJSON)
	})
}
func (s *FleetStore) AppendAlert(ctx context.Context, v FleetAlert) error {
	var id any
	if v.StrategyID != "" {
		id = v.StrategyID
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		return alerts.insert(ctx, tx, v.ID, timestamp(v.Timestamp), v.EventType, v.Severity, id, v.Message, v.Decision)
	})
}

// ApplyBarStep derives the equity point and all fill identities from a single
// post-step snapshot. A shared market bar must match across strategies.
func (s *FleetStore) ApplyBarStep(ctx context.Context, step BarStep) error {
	b, v := step.Bar, step.Book
	ts := timestamp(b.Timestamp)
	if !v.LastBar.IsZero() && !v.LastBar.Equal(b.Timestamp) {
		return ErrConflict
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		err := bars.insert(ctx, tx, b.Symbol, b.Timeframe, ts, b.Open, b.High, b.Low, b.Close, b.Volume, b.Source)
		if err != nil && !errors.Is(err, ErrDuplicate) {
			return err
		}
		shared := errors.Is(err, ErrDuplicate)
		var symbol string
		if err = tx.QueryRowContext(ctx, "SELECT symbol FROM strategies WHERE strategy_id=?", v.StrategyID).Scan(&symbol); err != nil {
			return err
		}
		if symbol != b.Symbol {
			return ErrConflict
		}
		err = points.insert(ctx, tx, v.StrategyID, ts, v.Equity, v.Cash, v.Drawdown, step.Regime)
		replay := errors.Is(err, ErrDuplicate)
		if err != nil && !replay {
			return err
		}
		if replay && !shared {
			return ErrConflict
		}
		seen := make(map[string]bool)
		for _, f := range step.Fills {
			if seen[f.ID] {
				return ErrConflict
			}
			seen[f.ID] = true
			err = fills.insert(ctx, tx, v.StrategyID, f.ID, ts, b.Symbol, f.Side, f.Qty, f.Price, f.FeeUSD, f.SlippageUSD)
			if replay && errors.Is(err, ErrDuplicate) {
				continue
			}
			if err != nil {
				return err
			}
			if replay {
				return ErrConflict
			}
		}
		if replay {
			var n int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM fills WHERE strategy_id=? AND bar_ts=?", v.StrategyID, ts).Scan(&n); err != nil {
				return err
			}
			if n != len(step.Fills) {
				return ErrConflict
			}
		}
		bookRow := []any{v.StrategyID, v.Mode, v.Cash, v.Qty, v.Basis, v.RealizedPnL, v.Fees, v.Equity, v.PeakEquity, v.Drawdown, ts, v.Freshness}
		if err = books.normalizeRow(bookRow); err != nil {
			return err
		}
		if step.Initial != nil {
			if _, err = money.Parse(step.Initial.String()); err != nil {
				return err
			}
			if v.Cash.Add(v.Basis) != step.Initial.Add(v.RealizedPnL) {
				return errors.New("fleet conservation failure")
			}
		}
		var last sql.NullString
		err = tx.QueryRowContext(ctx, "SELECT last_bar_ts FROM virtual_books WHERE strategy_id=?", v.StrategyID).Scan(&last)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if last.Valid {
			prev, e := time.Parse(time.RFC3339Nano, last.String)
			if e != nil {
				return e
			}
			if b.Timestamp.Before(prev) && replay {
				return ErrDuplicate
			}
			if !replay && !b.Timestamp.After(prev) {
				return ErrConflict
			}
		}
		if !replay {
			if _, err = tx.ExecContext(ctx, "DELETE FROM virtual_books WHERE strategy_id=?", v.StrategyID); err != nil {
				return err
			}
		}
		err = books.insertNormalized(ctx, tx, bookRow)
		if err != nil {
			return err
		}
		if replay {
			return ErrConflict
		}

		return nil
	})
}

func (s *FleetStore) Book(ctx context.Context, id string) (VirtualBook, error) {
	var v VirtualBook
	var last sql.NullString
	var raw [8]string
	err := s.db.QueryRowContext(ctx, `SELECT strategy_id,mode,cash,qty,basis,realized_pnl,fees,equity,peak_equity,drawdown,last_bar_ts,freshness FROM virtual_books WHERE strategy_id=?`, id).Scan(&v.StrategyID, &v.Mode, &raw[0], &raw[1], &raw[2], &raw[3], &raw[4], &raw[5], &raw[6], &raw[7], &last, &v.Freshness)
	if err != nil {
		return VirtualBook{}, err
	}
	for i, d := range []*money.Decimal{&v.Cash, &v.Qty, &v.Basis, &v.RealizedPnL, &v.Fees, &v.Equity, &v.PeakEquity, &v.Drawdown} {
		*d, err = money.Parse(raw[i])
		if err != nil || d.String() != raw[i] {
			return VirtualBook{}, errors.New("noncanonical book value")
		}
	}
	if last.Valid {
		v.LastBar, err = time.Parse(time.RFC3339Nano, last.String)
	}
	return v, err
}

type fleetTable struct{ name, columns, order string }

var (
	strategies  = fleetTable{"strategies", "strategy_id,rule_digest,symbol,schema_name,stage,config_json,created_utc", "strategy_id"}
	bars        = fleetTable{"market_bars", "symbol,timeframe,bar_ts,open,high,low,close,volume,source", "symbol,timeframe,bar_ts"}
	books       = fleetTable{"virtual_books", "strategy_id,mode,cash,qty,basis,realized_pnl,fees,equity,peak_equity,drawdown,last_bar_ts,freshness", "strategy_id"}
	fills       = fleetTable{"fills", "strategy_id,fill_id,bar_ts,symbol,side,qty,price,fee_usd,slippage_usd", "strategy_id,fill_id"}
	points      = fleetTable{"equity_points", "strategy_id,bar_ts,equity,cash,drawdown,regime", "strategy_id,bar_ts"}
	receipts    = fleetTable{"lifecycle_receipts", "idempotency_key,seq,ts_utc,strategy_id,from_stage,to_stage,rule_digest,reason_code,metrics_json", "idempotency_key"}
	alerts      = fleetTable{"alerts", "alert_id,ts_utc,event_type,severity,strategy_id,message,decision", "alert_id"}
	fleetTables = []fleetTable{strategies, bars, books, fills, points, receipts, alerts}
)

func decimalColumn(col string) bool {
	switch col {
	case "open", "high", "low", "close", "volume", "cash", "qty", "basis", "realized_pnl", "fees", "equity", "peak_equity", "drawdown", "price", "fee_usd", "slippage_usd":
		return true
	}
	return false
}

func (t fleetTable) normalize(col string, val any) (any, error) {
	if val == nil {
		return nil, nil
	} // SQLite enforces NOT NULL
	if decimalColumn(col) {
		d, ok := val.(money.Decimal)
		if !ok {
			return nil, errors.New("expected decimal")
		}
		if _, err := money.Parse(d.String()); err != nil {
			return nil, err
		}
		if (t == fills && (col == "qty" || col == "price")) && d.Sign() <= 0 {
			return nil, errors.New("invalid fill")
		}
		if col != "realized_pnl" && d.Sign() < 0 {
			return nil, errors.New("negative amount")
		}
		return d.String(), nil
	}
	if col == "seq" {
		return val, nil
	}
	s, ok := val.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return nil, errors.New("empty field")
	}
	switch col {
	case "side":
		if s != "buy" && s != "sell" {
			return nil, errors.New("invalid side")
		}
	case "config_json", "metrics_json":
		if !json.Valid([]byte(s)) {
			return nil, errors.New("invalid JSON")
		}
	case "created_utc", "ts_utc", "bar_ts", "last_bar_ts":
		parsed, err := time.Parse(time.RFC3339Nano, s)
		if err != nil || timestamp(parsed) != s {
			return nil, errors.New("expected canonical UTC timestamp")
		}
	}
	return s, nil
}

func (t fleetTable) normalizeRow(args []any) error {
	cols := strings.Split(t.columns, ",")
	for i, col := range cols {
		value, err := t.normalize(col, args[i])
		if err != nil {
			return fmt.Errorf("%s.%s: %w", t.name, col, err)
		}
		args[i] = value
	}
	return nil
}

func (t fleetTable) insert(ctx context.Context, tx *sql.Tx, args ...any) error {
	if err := t.normalizeRow(args); err != nil {
		return err
	}
	return t.insertNormalized(ctx, tx, args)
}

// Only the fixed table descriptors above supply SQL identifiers. Compare
// every field on key collision, including nullable fields, without REPLACE.
func (t fleetTable) insertNormalized(ctx context.Context, tx *sql.Tx, args []any) error {
	cols := strings.Split(t.columns, ",")
	query := "INSERT INTO " + t.name + "(" + t.columns + ") VALUES(" + strings.Repeat("?,", len(cols)-1) + "?) ON CONFLICT DO NOTHING" //nolint:gosec // Only compile-time fleetTable identifiers, all data bound.
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 0 {
		return err
	}
	var same bool
	query = "SELECT EXISTS(SELECT 1 FROM " + t.name + " WHERE " + strings.Join(cols, " IS ? AND ") + " IS ?)"
	if err = tx.QueryRowContext(ctx, query, args...).Scan(&same); err != nil {
		return err
	}
	if same {
		return ErrDuplicate
	}
	return ErrConflict
}
