package auth

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

// Audit appends one synced record per call. The owner supplies a private path.
type Audit struct{ Path string }

// Append takes stable application codes only. Never pass input text or errors.
func (a Audit) Append(ctx context.Context, what, strategyID, outcome, reason string) error {
	who := Actor(ctx)
	for _, s := range []string{who, what, strategyID, outcome, reason} {
		if !identifier.MatchString(s) {
			return errors.New("invalid audit identifier")
		}
	}
	line, err := json.Marshal(map[string]string{
		"who": who, "what": what, "strategy_id": strategyID, "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "outcome": outcome, "reason": reason,
	})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("audit open failed")
	}
	_, err = f.Write(append(line, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.New("audit append failed")
	}
	return nil
}
