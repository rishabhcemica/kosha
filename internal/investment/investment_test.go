package investment

import (
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		inv     Investment
		wantErr bool
	}{
		{"valid mutual fund", Investment{Kind: MutualFund, Name: "Axis Bluechip", Amount: 100000, Quantity: 12.34, OccurredAt: now}, false},
		{"valid stock", Investment{Kind: Stock, Name: "INFY", Amount: 100000, Quantity: 10, OccurredAt: now}, false},
		{"zero amount", Investment{Kind: Stock, Name: "X", Amount: 0, OccurredAt: now}, true},
		{"negative quantity", Investment{Kind: Stock, Name: "X", Amount: 1, Quantity: -1, OccurredAt: now}, true},
		{"empty name", Investment{Kind: Stock, Name: "", Amount: 1, OccurredAt: now}, true},
		{"bad kind", Investment{Kind: "moonbeams", Name: "x", Amount: 1, OccurredAt: now}, true},
		{"zero time", Investment{Kind: Stock, Name: "x", Amount: 1}, true},
	}
	for _, tc := range cases {
		err := tc.inv.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValidKind(t *testing.T) {
	if !ValidKind("mutual_fund") || !ValidKind("MUTUAL_FUND") {
		t.Error("mutual_fund should be valid (case insensitive)")
	}
	if ValidKind("nope") {
		t.Error("nope should not be valid")
	}
}
