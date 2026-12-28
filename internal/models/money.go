package models

import "fmt"

// CurrencyINR is the only currency GoPay supports for now.
const CurrencyINR = "INR"

// Money is an exact amount in one currency.
type Money struct {
	Amount   int64 // Minor units, such as paise.
	Currency string
}

// minorPerMajor is the number of paise in a rupee. Some currencies differ
// (JPY has no minor unit), so revisit this before supporting others.
const minorPerMajor = 100

// FormatMinor writes an amount in minor units as a decimal string for display:
// 125050 becomes "1250.50". It uses only integer arithmetic.
func FormatMinor(amount int64) string {
	sign := ""
	magnitude := uint64(amount)
	if amount < 0 {
		sign = "-"
		magnitude = -magnitude // Safe even for the smallest int64.
	}
	return fmt.Sprintf("%s%d.%02d", sign, magnitude/minorPerMajor, magnitude%minorPerMajor)
}
