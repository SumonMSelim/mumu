package agents

import (
	"encoding/json"
	"testing"
)

func TestExpenseReportLenientNumbers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want ExpenseReport
	}{
		{
			name: "string amounts with currency symbols and separators",
			in: `{"total":"€1.234,56","currency":"EUR",
			     "items":[{"merchant":"NS","amount":"12,50","currency":"EUR","category":"transport"}],
			     "by_category":{"transport":"12.50","food":"1,222.06"},
			     "anomalies":[],"comment":"ok"}`,
			want: ExpenseReport{
				Total:    1234.56,
				Currency: "EUR",
				Items:    []ExpenseItem{{Merchant: "NS", Amount: 12.5, Currency: "EUR", Category: "transport"}},
				ByCategory: map[string]float64{
					"transport": 12.5,
					"food":      1222.06,
				},
				Anomalies: []string{},
				Comment:   "ok",
			},
		},
		{
			name: "plain numbers still work",
			in:   `{"total":9.99,"currency":"EUR","items":[],"by_category":{"food":9.99},"anomalies":[],"comment":""}`,
			want: ExpenseReport{
				Total: 9.99, Currency: "EUR", Items: []ExpenseItem{},
				ByCategory: map[string]float64{"food": 9.99},
				Anomalies:  []string{},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got ExpenseReport
			if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(tc.want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("got %s\nwant %s", gotJSON, wantJSON)
			}
		})
	}
}

func TestFlexNumberRejectsGarbage(t *testing.T) {
	t.Parallel()
	var f flexNumber
	if err := json.Unmarshal([]byte(`"abc"`), &f); err == nil {
		t.Fatal("expected error for non-numeric string")
	}
	if err := json.Unmarshal([]byte(`true`), &f); err == nil {
		t.Fatal("expected error for boolean")
	}
}
