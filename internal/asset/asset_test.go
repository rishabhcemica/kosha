package asset

import (
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		a       Asset
		wantErr bool
	}{
		{"valid mutual fund", Asset{Kind: MutualFund, Name: "Axis Bluechip", ExternalID: "120503", Quantity: 12.34}, false},
		{"valid stock", Asset{Kind: Stock, Name: "INFY", ExternalID: "INFY.NS", Quantity: 100}, false},
		{"valid property with manual value", Asset{Kind: Property, Name: "Bangalore flat", Quantity: 1, ManualValuePaise: ptrI64(500000000)}, false},
		{"empty name", Asset{Kind: Stock, Name: "", Quantity: 1}, true},
		{"bad kind", Asset{Kind: "moonbeams", Name: "x", Quantity: 1}, true},
		{"negative quantity", Asset{Kind: Stock, Name: "x", Quantity: -1}, true},
		{"zero quantity allowed (deferred)", Asset{Kind: Property, Name: "Land", Quantity: 0, ManualValuePaise: ptrI64(100000)}, false},
	}
	for _, tc := range cases {
		err := tc.a.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestValueRupees_PriceTimesQuantity(t *testing.T) {
	a := Asset{
		Kind:           MutualFund,
		Quantity:       10,
		LastPricePaise: ptrI64(50000), // ₹500 per unit
	}
	got := a.ValueRupees()
	want := 5000.0
	if got != want {
		t.Errorf("ValueRupees = %v, want %v", got, want)
	}
}

func TestValueRupees_ManualOverridesPrice(t *testing.T) {
	a := Asset{
		Kind:             Property,
		Quantity:         1,
		ManualValuePaise: ptrI64(50000000), // ₹5,00,000
		LastPricePaise:   ptrI64(1),        // would be ignored
	}
	got := a.ValueRupees()
	want := 500000.0
	if got != want {
		t.Errorf("ValueRupees = %v, want %v", got, want)
	}
}

func TestValueRupees_NoPriceNoManual(t *testing.T) {
	a := Asset{Kind: Stock, Quantity: 100}
	if got := a.ValueRupees(); got != 0 {
		t.Errorf("ValueRupees with no price = %v, want 0", got)
	}
}

func ptrI64(v int64) *int64 { return &v }
