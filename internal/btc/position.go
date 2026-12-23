package btc

import "fmt"

const Floor int64 = 207247 // billionths of BTC

func Decimal(n int64) string { return fmt.Sprintf("%d.%09d", n/1e9, n%1e9) }

type Position struct {
	Account           string
	Total, Available  int64
	OpenOrdersChecked bool
	OpenBTCOrders     int
}

type Intent struct {
	Account, Slot, ClientID, Symbol, Side, Type, TimeInForce, Notional, Qty string
}
