package money

import "testing"

func TestFromFloat(t *testing.T) {
	cases := []struct {
		v    float64
		exp  int
		want string
	}{
		{872.8, 2, "872.80"},
		{872.7999999, -1, "872.80"},
		{0.1 + 0.2, 2, "0.30"},
		{125000, 0, "125000"},
		{-12.5, 2, "-12.50"},
	}
	for _, c := range cases {
		if got := FromFloat(c.v, "AUD", c.exp).Decimal(); got != c.want {
			t.Errorf("FromFloat(%v, %d) = %s, want %s", c.v, c.exp, got, c.want)
		}
	}
	if got := FromFloat(872.8, "AUD", 2).String(); got != "872.80 AUD" {
		t.Errorf("String = %q", got)
	}
	if got := FromFloat(872.8, "AUD", 2).Float64(); got != 872.8 {
		t.Errorf("Float64 = %v", got)
	}
}
