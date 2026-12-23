package window

import "testing"

// A cost just under a dollar reads as a dollar with its cents, and never as
// $1.000.
func TestAmountsAtTheirEdges(t *testing.T) {
	readsAs(t, "money", money, map[float64]string{12.345: "$12.35", 1: "$1.00", 0.9996: "$1.00", 0.9994: "$0.999", 0.0424: "$0.042", 0.001: "$0.001", 0.0004: "<$0.001", 0: "$0.000"})
	readsAs(t, "moneyTick", moneyTick, map[float64]string{0: "$0", 0.05: "$0.05", 0.15000000000000002: "$0.15", 0.125: "$0.125", 0.002: "$0.002", 1.5: "$1.50", 5: "$5.00", 20: "$20", 12.5: "$12.50"})
	readsAs(t, "price", price, map[float64]string{2: "$2", 0.3: "$0.30", 0.075: "$0.075", 3.75: "$3.75"})
}
