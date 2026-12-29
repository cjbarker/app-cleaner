// Package duration parses human durations such as "90d", "12w", "6m", "1y".
package duration

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const day = 24 * time.Hour

var units = map[string]time.Duration{
	"d": day,
	"w": 7 * day,
	"m": 30 * day,
	"y": 365 * day,
}

// Parse accepts a positive integer followed by d, w, m or y.
func Parse(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if len(s) < 2 {
		return 0, fmt.Errorf("invalid duration %q: want e.g. 90d, 12w, 6m, 1y", s)
	}
	unit, ok := units[s[len(s)-1:]]
	if !ok {
		return 0, fmt.Errorf("invalid duration %q: unit must be d, w, m or y", s)
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid duration %q: want a positive whole number", s)
	}
	return time.Duration(n) * unit, nil
}

// Days formats d as a whole number of days, e.g. "412d".
func Days(d time.Duration) string {
	return fmt.Sprintf("%dd", int(d/day))
}
