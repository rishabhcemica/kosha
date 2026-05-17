package transaction

import (
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		tx      Transaction
		wantErr bool
	}{
		{"valid debit", Transaction{Amount: 100, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, false},
		{"valid credit", Transaction{Amount: 5000, Direction: Credit, Category: "income", OccurredAt: now, Source: SourceTelegram}, false},
		{"zero amount", Transaction{Amount: 0, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"negative amount", Transaction{Amount: -1, Direction: Debit, Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"bad direction", Transaction{Amount: 1, Direction: "sideways", Category: "food", OccurredAt: now, Source: SourceTelegram}, true},
		{"bad category", Transaction{Amount: 1, Direction: Debit, Category: "moon", OccurredAt: now, Source: SourceTelegram}, true},
		{"zero time", Transaction{Amount: 1, Direction: Debit, Category: "food", Source: SourceTelegram}, true},
		{"bad source", Transaction{Amount: 1, Direction: Debit, Category: "food", OccurredAt: now, Source: "carrier-pigeon"}, true},
	}
	for _, tc := range cases {
		err := tc.tx.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr = %v", tc.name, err, tc.wantErr)
		}
	}
}
