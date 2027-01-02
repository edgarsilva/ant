package valuer

import (
	"strconv"
	"strings"
)

// SignificantDigits returns how many significant digits the decimal text has, or 0
// for a whole number that int64 holds, which is stored exactly.
func SignificantDigits(text string) int {
	whole, fraction, _ := strings.Cut(text, ".")
	fraction = strings.TrimRight(fraction, "0")

	if fraction == "" {
		if _, err := strconv.ParseInt(whole, 10, 64); err == nil {
			return 0
		}
	}

	whole = strings.TrimLeft(strings.TrimLeft(whole, "+-"), "0")
	digits := whole + fraction

	if whole == "" {
		digits = strings.TrimLeft(fraction, "0")
	}

	return len(digits)
}
