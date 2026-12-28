package lending

import "testing"

func TestParseDate(t *testing.T) {
	for in, valid := range map[string]bool{
		"2026-03-10": true,
		"2028-02-29": true,
		"2026-02-29": false,
		"2026-3-1":   false,
		"10/03/2026": false,
		"":           false,
	} {
		got, err := ParseDate(in)
		if (err == nil) != valid {
			t.Errorf("ParseDate(%q) error = %v, want valid = %v", in, err, valid)
		}
		if valid && got != Date(in) {
			t.Errorf("ParseDate(%q) = %q", in, got)
		}
	}
}

func TestDaysUntil(t *testing.T) {
	for _, tc := range []struct {
		from, to Date
		want     int
	}{
		{"2026-03-10", "2026-03-10", 0},
		{"2026-03-10", "2026-03-09", -1},
		{"2026-03-28", "2026-03-30", 2}, // spans a daylight saving change in Europe
		{"2026-12-31", "2027-01-01", 1},
	} {
		if got := tc.from.DaysUntil(tc.to); got != tc.want {
			t.Errorf("%s.DaysUntil(%s) = %d, want %d", tc.from, tc.to, got, tc.want)
		}
		if got := tc.from.AddDays(tc.want); got != tc.to {
			t.Errorf("%s.AddDays(%d) = %s, want %s", tc.from, tc.want, got, tc.to)
		}
	}
}
