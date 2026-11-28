package ui

import "testing"

func TestFormatters(t *testing.T) {
	if got := FormatTokens(0); got != "0" {
		t.Errorf("FormatTokens(0) = %q", got)
	}
	if got := FormatTokens(950); got != "950" {
		t.Errorf("FormatTokens(950) = %q", got)
	}
	if got := FormatTokens(258_820_000); got != "258.8M" {
		t.Errorf("FormatTokens(258.82M) = %q", got)
	}
	if got := FormatTokens(15_330_000_000); got != "15.33B" {
		t.Errorf("FormatTokens(15.33B) = %q", got)
	}

	if got := FormatUSD(0); got != "$0.00" {
		t.Errorf("FormatUSD(0) = %q", got)
	}
	if got := FormatUSD(62.22); got != "$62.22" {
		t.Errorf("FormatUSD(62.22) = %q", got)
	}
	if got := FormatUSD(9115.23); got != "$9,115.23" {
		t.Errorf("FormatUSD(9115.23) = %q", got)
	}
	if got := FormatUSD(1234567.89); got != "$1,234,567.89" {
		t.Errorf("FormatUSD(1234567.89) = %q", got)
	}

	if got := FormatPercent(0.9494); got != "94.9%" {
		t.Errorf("FormatPercent = %q", got)
	}
	if got := FormatCount(42152); got != "42,152" {
		t.Errorf("FormatCount = %q", got)
	}
}
