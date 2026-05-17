package goal

import "testing"

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		g       Goal
		wantErr bool
	}{
		{"valid monthly savings", Goal{Kind: MonthlySavings, TargetPaise: 2_000_000, Description: "save ₹20K/month"}, false},
		{"valid emergency fund", Goal{Kind: EmergencyFund, TargetPaise: 30_000_000, Description: "6 months of expenses"}, false},
		{"zero target", Goal{Kind: MonthlySavings, TargetPaise: 0, Description: "x"}, true},
		{"bad kind", Goal{Kind: "yolo", TargetPaise: 1, Description: "x"}, true},
	}
	for _, tc := range cases {
		err := tc.g.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidKind(t *testing.T) {
	if !ValidKind("monthly_savings") || !ValidKind("MONTHLY_SAVINGS") {
		t.Error("monthly_savings should be valid")
	}
	if ValidKind("nope") {
		t.Error("nope should not be valid")
	}
}
