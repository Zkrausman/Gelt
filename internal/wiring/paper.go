//go:build linux

package wiring

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

// PaperFixture is an in-process responder and virtual clock. No http.Client,
// credentials, endpoint configuration or submission capability is available.
type PaperFixture struct {
	Respond func(http.ResponseWriter, *http.Request, router.PaperIntent)
	Wait    func(context.Context, time.Duration) error
	Log     *slog.Logger
}

var ErrPaperDisabled = errors.New("paper execution disabled: offline fixture required, owner activation locked")

func ForwardPaper(ctx context.Context, o shadowfleet.Options, fixture *PaperFixture) (Result, error) {
	if fixture == nil || fixture.Respond == nil || fixture.Wait == nil || fixture.Log == nil {
		return Result{}, ErrPaperDisabled
	}
	return runForward(ctx, o, fixture)
}

func (m *PaperFixture) lookup(ctx context.Context, intent router.PaperIntent) router.PaperFill {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	remaining := 12 * time.Second
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/fixture/settlement?client_order_id="+intent.ClientID, nil)
		rec := httptest.NewRecorder()
		m.Respond(rec, req, intent)
		if ctx.Err() != nil {
			break
		}
		if rec.Code == http.StatusOK {
			var f router.PaperFill
			if rec.Body.Len() <= 4096 && lifecycle.DecodeSimulationInput(rec.Body.Bytes(), &f) == nil && f.PaperIntent == intent {
				return f
			}
			m.Log.Warn("mock paper invalid evidence")
			break
		}
		m.Log.Warn("mock paper lookup failed", "status", rec.Code, "attempt", attempt+1)
		if attempt == 2 || rec.Code != 429 && rec.Code != 408 && (rec.Code < 500 || rec.Code >= 600) {
			break
		}
		// Stable per-intent jitter keeps fixture replays reproducible.
		delay := (100 * time.Millisecond << attempt) + time.Duration(intent.ClientID[5+attempt]%31)*time.Millisecond
		if v := rec.Header().Get("Retry-After"); v != "" && (rec.Code == 429 || rec.Code == 503) {
			sec, err := strconv.ParseUint(v, 10, 8)
			if err != nil {
				break
			}
			delay = max(delay, time.Duration(sec)*time.Second)
		}
		if delay >= remaining || m.Wait(ctx, delay) != nil {
			break
		}
		remaining -= delay
	}
	m.Log.Warn("mock paper reconciliation held")
	return router.PaperFill{}
}

func (f *forward) paperClose(c *checkpoint, snap lifecycle.Snapshot, frame map[string]shadowfleet.Bar) error {
	marks := map[string]router.PaperMark{}
	for _, s := range f.states {
		symbols := f.books[s.ID].handle.Symbols()
		if len(symbols) != 1 {
			return errors.New("mock paper requires one USD pair per sleeve")
		}
		price, err := money.Parse(frame[symbols[0]].C)
		if err != nil {
			return errTape
		}
		marks[s.ID] = router.PaperMark{Symbol: symbols[0], Price: price}
	}
	close, err := f.paperBook.Advance(snap, marks, func(intent router.PaperIntent) router.PaperFill {
		if c.Paper != nil {
			return c.Paper.Fills[intent.ClientID]
		}
		return f.fixture.lookup(f.ctx, intent)
	})
	if err != nil {
		return err
	}
	c.Paper = &close
	f.plan.MockPaper = c.Paper
	return nil
}
