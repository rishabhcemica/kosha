package category

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"food", true},
		{"FOOD", true},
		{"  food  ", true},
		{"medical", true},
		{"investment", true},
		{"unknown", false},
		{"", false},
	}
	for _, tc := range cases {
		got := Valid(tc.in)
		if got != tc.want {
			t.Errorf("Valid(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize("  Food "); got != "food" {
		t.Errorf("Normalize = %q, want food", got)
	}
}
