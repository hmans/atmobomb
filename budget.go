package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// All stored amounts are integer billionths of a US dollar.
const dollar = 1_000_000_000
const maxTokenPrice = 20 // $0.02 per million input tokens
const router = "https://openrouter.ai/api/v1/"
const decisions = router + "decisions"

type limits struct {
	Run   float64 `toml:"max_per_run_usd"`
	Day   float64 `toml:"max_per_day_usd"`
	Month float64 `toml:"max_per_month_usd"`
}

type rate struct {
	Provider string                     `json:"tag"`
	Context  int64                      `json:"context_length"`
	Pricing  map[string]json.RawMessage `json:"pricing"`
}

var modelName = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)

func quote(ctx context.Context, model string) (rate, error) {
	var res struct{ Data struct{ Endpoints []rate } }
	if !modelName.MatchString(model) {
		return rate{}, fmt.Errorf("unsupported model name")
	}
	if err := request(ctx, router+"models/"+model+"/endpoints", "", nil, &res); err != nil {
		return rate{}, err
	}
	if model == embeddingModel {
		var pinned []rate
		for _, r := range res.Data.Endpoints {
			if r.Provider == "openai" && r.Context == 8192 {
				pinned = append(pinned, r)
			}
		}
		res.Data.Endpoints = pinned
	}
	if len(res.Data.Endpoints) != 1 {
		return rate{}, fmt.Errorf("need one unambiguous provider")
	}
	r := res.Data.Endpoints[0]
	if r.Provider == "" || r.Context <= 0 || r.Context > 10_000_000 {
		return rate{}, fmt.Errorf("missing provider or context size")
	}
	for name, raw := range r.Pricing {
		s := string(raw)
		if len(s) > 0 && s[0] == '"' {
			if err := json.Unmarshal(raw, &s); err != nil {
				return rate{}, err
			}
		}
		v, err := nano(s)
		if err != nil || name != "prompt" && v != 0 || v > maxTokenPrice {
			return rate{}, fmt.Errorf("unsupported price for %s", name)
		}
	}
	if r.Pricing["prompt"] == nil || r.Pricing["completion"] == nil {
		return rate{}, fmt.Errorf("missing token price")
	}
	return r, nil
}

// Round usage up even for costs smaller than one nanodollar.
func nano(s string) (int64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || v > 100000 || math.IsNaN(v) || len(s) > 48 {
		return 0, fmt.Errorf("invalid cost")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, fmt.Errorf("invalid amount")
	}
	r.Mul(r, big.NewRat(dollar, 1))
	n := new(big.Int).Quo(r.Num(), r.Denom()).Int64()
	if !r.IsInt() {
		n++
	}
	return n, nil
}

type spending struct {
	Run, Day, Month, Images, Held int64
	Hits, Manual                  int
	Stop                          string
}

func usd(n int64) string { return fmt.Sprintf("$%.7f", float64(n)/dollar) }

type meter struct {
	group  singleflight.Group
	prices singleflight.Group
	mu     sync.Mutex
	db     *sql.DB
	run    string
	limits limits
	rates  map[string]rate
	stats  spending
}

func newMeter(ctx context.Context, db *sql.DB, l limits) (*meter, error) {
	b := &meter{db: db, limits: l, run: rand.Text(), rates: map[string]rate{}}
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS charges(
 id INTEGER PRIMARY KEY, run TEXT NOT NULL, stamp INTEGER NOT NULL,
 image INTEGER NOT NULL, amount INTEGER NOT NULL, pending INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS charge_stamp ON charges(stamp); CREATE INDEX IF NOT EXISTS charge_run ON charges(run);`)
	if err != nil {
		return nil, err
	}
	return b, b.refresh(ctx)
}

func (b *meter) refresh(ctx context.Context) error {
	s := &b.stats
	return b.db.QueryRowContext(ctx, `SELECT
 COALESCE(SUM(amount) FILTER (WHERE run=?),0),
 COALESCE(SUM(amount) FILTER (WHERE stamp>=unixepoch('now','start of day')),0),
 COALESCE(SUM(amount) FILTER (WHERE stamp>=unixepoch('now','start of month')),0),
 COALESCE(SUM(amount) FILTER (WHERE run=? AND image=1),0),
 COALESCE(SUM(amount) FILTER (WHERE run=? AND pending=1),0)
 FROM charges WHERE stamp>=unixepoch('now','start of month') OR run=?`, b.run, b.run, b.run, b.run).Scan(&s.Run, &s.Day, &s.Month, &s.Images, &s.Held)
}
func (b *meter) read() spending { b.mu.Lock(); defer b.mu.Unlock(); return b.stats }
func (b *meter) hit()           { b.mu.Lock(); defer b.mu.Unlock(); b.stats.Hits++ }
func (b *meter) manual()        { b.mu.Lock(); defer b.mu.Unlock(); b.stats.Manual++ }

type reservation struct {
	id, max  int64
	provider string
}

// A single conditional INSERT serializes admission across processes. Reserve
// the whole context at the local price ceiling, including for image inputs.
func (b *meter) reserve(ctx context.Context, model string, image bool) (reservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ticket reservation
	if b.limits.Run == 0 || b.limits.Day == 0 || b.limits.Month == 0 {
		b.stats.Stop = "Budget disabled"
	}
	if b.stats.Stop != "" {
		return ticket, fmt.Errorf("%s", b.stats.Stop)
	}
	r, ok := b.rates[model]
	if !ok {
		// Network I/O must not block the TUI or accounting for in-flight work.
		b.mu.Unlock()
		result, err, _ := b.prices.Do(model, func() (any, error) { return quote(ctx, model) })
		b.mu.Lock()
		if b.stats.Stop != "" {
			return ticket, fmt.Errorf("%s", b.stats.Stop)
		}
		r = result.(rate)
		if err != nil {
			b.stats.Stop = "Price unavailable or unsupported"
			return ticket, err
		}
		b.rates[model] = r
	}
	return b.reserveLocked(ctx, image, reservation{provider: r.Provider, max: r.Context * maxTokenPrice})
}

// Caller holds b.mu. All paid requests share the same atomic limits.
func (b *meter) reserveLocked(ctx context.Context, image bool, ticket reservation) (reservation, error) {
	if b.stats.Stop != "" {
		return reservation{}, fmt.Errorf("%s", b.stats.Stop)
	}
	l := b.limits
	result, err := b.db.ExecContext(ctx, `INSERT INTO charges(run,stamp,image,amount,pending)
 SELECT ?,unixepoch(),?,?,1 WHERE
 (SELECT COALESCE(SUM(amount),0) FROM charges WHERE run=?)<=? AND
 (SELECT COALESCE(SUM(amount),0) FROM charges WHERE stamp>=unixepoch('now','start of day'))<=? AND
 (SELECT COALESCE(SUM(amount),0) FROM charges WHERE stamp>=unixepoch('now','start of month'))<=?`,
		b.run, image, ticket.max, b.run, int64(l.Run*dollar)-ticket.max, int64(l.Day*dollar)-ticket.max, int64(l.Month*dollar)-ticket.max)
	if err != nil {
		b.stats.Stop = "Budget database error"
		return ticket, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		b.stats.Stop = "Budget limit reached"
		return ticket, fmt.Errorf("budget limit reached")
	}
	ticket.id, err = result.LastInsertId()
	if err != nil {
		b.stats.Stop = "Could not reserve budget"
		return ticket, err
	}
	return ticket, b.refresh(ctx)
}

func (b *meter) settle(t reservation, cost json.Number) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	amount, err := nano(cost.String())
	if err != nil {
		b.stats.Stop = "Unconfirmed cost · reservation retained"
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = b.db.ExecContext(ctx, "UPDATE charges SET amount=?,pending=0 WHERE id=? AND run=?", amount, t.id, b.run)
	if err == nil {
		err = b.refresh(ctx)
	}
	if err != nil {
		b.stats.Stop = "Budget database error"
		return err
	}
	if amount > t.max {
		b.stats.Stop = "Unexpected charge · analysis stopped"
		return fmt.Errorf("unexpected charge")
	}
	return nil
}
