// Package brk150 compares already qualified native daily closes.
package brk150

import "gelt/internal/btc"

const Count = btc.Count

func Maximum(prior []string) string      { return btc.Maximum(prior) }
func Decision(high, close string) string { return btc.Decision(high, close) }
