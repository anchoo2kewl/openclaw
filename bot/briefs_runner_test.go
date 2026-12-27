package main

import "testing"

func TestPrice(t *testing.T) {
	for _, c := range []struct {
		price          float64
		currency, want string
	}{{1234.5, "USD", "$1234.50"}, {1, "", "$1.00"}, {3, "CAD", "3.00 CAD"}, {0, "USD", "—"}} {
		if got := fmtPrice(c.price, c.currency); got != c.want {
			t.Errorf("fmtPrice(%v, %q) = %q, want %q", c.price, c.currency, got, c.want)
		}
	}
}
