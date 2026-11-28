package ui

import (
	"fmt"
	"math"
	"strings"
)

// FormatTokens formats token counts compactly with consistent decimal precision.
func FormatTokens(n int64) string {
	if n < 0 {
		return "-" + FormatTokens(-n)
	}
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 100_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.2fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// FormatAxisTokens formats compact Y-axis labels without noisy trailing zeros.
func FormatAxisTokens(v float64) string {
	if v <= 0 {
		return "0"
	}
	switch {
	case v >= 1e9:
		return trimDotZero(fmt.Sprintf("%.1f", v/1e9)) + "B"
	case v >= 1e6:
		return trimDotZero(fmt.Sprintf("%.1f", v/1e6)) + "M"
	case v >= 1e3:
		return trimDotZero(fmt.Sprintf("%.0f", v/1e3)) + "K"
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

// FormatUSD formats a USD dollar value with thousands separators and 2 decimals.
func FormatUSD(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) < 0.005 {
		return "$0.00"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	raw := fmt.Sprintf("%.2f", v)
	parts := strings.SplitN(raw, ".", 2)
	intPart := addCommas(parts[0])
	if neg {
		return "-$" + intPart + "." + parts[1]
	}
	return "$" + intPart + "." + parts[1]
}

// FormatPercent formats a [0..1] ratio as a percentage string.
func FormatPercent(ratio float64) string {
	if ratio <= 0 || math.IsNaN(ratio) {
		return "0.0%"
	}
	if ratio > 1 {
		ratio = 1
	}
	return fmt.Sprintf("%.1f%%", ratio*100)
}

// FormatCount formats an integer with thousands separators.
func FormatCount(n int64) string {
	if n < 0 {
		return "-" + addCommas(fmt.Sprintf("%d", -n))
	}
	return addCommas(fmt.Sprintf("%d", n))
}

func addCommas(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	var b strings.Builder
	rem := n % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < n; i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func trimDotZero(s string) string {
	return strings.TrimSuffix(s, ".0")
}
