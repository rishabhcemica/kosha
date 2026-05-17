package recurring

import (
	"testing"

	"github.com/rishabh/kosha/internal/investment"
)

func TestValidate(t *testing.T) {
	mfKind := investment.MutualFund
	cases := []struct {
		name    string
		r       Rule
		wantErr bool
	}{
		{"valid sip", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "Axis Bluechip", Amount: 500000, Quantity: 0, DayOfMonth: 5, Active: true}, false},
		{"investment requires kind", Rule{EntityKind: EntityInvestment, Name: "x", Amount: 1, DayOfMonth: 1, Active: true}, true},
		{"bad day", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 1, DayOfMonth: 32, Active: true}, true},
		{"zero day", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 1, DayOfMonth: 0, Active: true}, true},
		{"empty name", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "", Amount: 1, DayOfMonth: 1, Active: true}, true},
		{"zero amount", Rule{EntityKind: EntityInvestment, InvestmentKind: mfKind, Name: "x", Amount: 0, DayOfMonth: 1, Active: true}, true},
	}
	for _, tc := range cases {
		err := tc.r.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}
