package money

import "testing"

func TestPercent(t *testing.T) {
	for _, test := range []struct{ cents, percent, want int64 }{
		{1000, 21, 210},
		{5, 90, 5},   // 4.5 cents
		{5, 10, 1},   // 0.5 cent
		{4, 10, 0},   // 0.4 cent
		{-5, 10, -1}, // a refund is rounded just as the payment was
		{999, 100, 999},
		{999, 0, 0},
	} {
		if got := Percent(test.cents, test.percent); got != test.want {
			t.Errorf("%d%% of %d cents: got %d, want %d", test.percent, test.cents, got, test.want)
		}
	}
}
