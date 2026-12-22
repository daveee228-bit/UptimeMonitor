package domain

import "testing"

func TestShouldAlert(t *testing.T) {
	cases := []struct {
		from, to Status
		want     bool
	}{
		{StatusUp, StatusDown, true},
		{StatusDown, StatusUp, true},
		{StatusUp, StatusUp, false},
		{StatusDown, StatusDown, false},
		{StatusUnknown, StatusUp, false},
		{StatusUnknown, StatusDown, false},
		{StatusUnknown, StatusUnknown, false},
	}
	for _, tc := range cases {
		if got := ShouldAlert(tc.from, tc.to); got != tc.want {
			t.Errorf("ShouldAlert(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestValidateURL(t *testing.T) {
	if err := ValidateURL("https://example.com"); err != nil {
		t.Fatalf("valid url: %v", err)
	}
	for _, raw := range []string{"", "not-a-url", "ftp://example.com", "http://"} {
		if err := ValidateURL(raw); err == nil {
			t.Errorf("%q: want error", raw)
		}
	}
}
