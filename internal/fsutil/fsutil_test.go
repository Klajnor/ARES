package fsutil

import "testing"

func TestFormatCostUSD(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "$0.0000"},
		{0.0000001, "<$0.0001"},
		{0.00005, "<$0.0001"},
		{0.00009999, "<$0.0001"},
		{0.0001, "$0.0001"},
		{0.0123, "$0.0123"},
		{1.5, "$1.5000"},
	}
	for _, tc := range cases {
		if got := FormatCostUSD(tc.in); got != tc.want {
			t.Errorf("FormatCostUSD(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
