package agents

// Output structures produced by Nova via forced tool use, plus the JSON
// Schemas that constrain them. Rendering to Telegram Markdown stays in Go so
// formatting is deterministic.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type MorningBriefing struct {
	Greeting       string   `json:"greeting"`
	ScheduleLines  []string `json:"schedule_lines"`
	AttentionItems []string `json:"attention_items"`
	TravelNotes    []string `json:"travel_notes"`
	Suggestions    []string `json:"suggestions"`
}

type ExpenseItem struct {
	Merchant string  `json:"merchant"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Category string  `json:"category"`
	Note     string  `json:"note"`
}

type ExpenseReport struct {
	Total      float64            `json:"total"`
	Currency   string             `json:"currency"`
	Items      []ExpenseItem      `json:"items"`
	ByCategory map[string]float64 `json:"by_category"`
	Anomalies  []string           `json:"anomalies"`
	Comment    string             `json:"comment"`
}

// flexNumber tolerates Nova emitting numbers as JSON strings (e.g. "12.50",
// "€1.234,56") despite the schema saying "number".
type flexNumber float64

func (f *flexNumber) UnmarshalJSON(b []byte) error {
	var v float64
	if err := json.Unmarshal(b, &v); err == nil {
		*f = flexNumber(v)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("number or numeric string expected, got %s", b)
	}
	s = strings.Trim(strings.TrimSpace(s), "€$£ ")
	// Whichever of '.' / ',' appears last is the decimal separator;
	// the other is a thousands separator: 1.234,56 and 1,234.56 both work.
	lastDot, lastComma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case lastDot >= 0 && lastComma >= 0 && lastComma > lastDot:
		s = strings.ReplaceAll(s, ".", "")
		s = strings.Replace(s, ",", ".", 1)
	case lastDot >= 0 && lastComma >= 0:
		s = strings.ReplaceAll(s, ",", "")
	case lastComma >= 0:
		s = strings.ReplaceAll(s, ",", ".")
	}
	if s == "" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("parse number %q: %w", s, err)
	}
	*f = flexNumber(v)
	return nil
}

func (e *ExpenseItem) UnmarshalJSON(b []byte) error {
	var raw struct {
		Merchant string     `json:"merchant"`
		Amount   flexNumber `json:"amount"`
		Currency string     `json:"currency"`
		Category string     `json:"category"`
		Note     string     `json:"note"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*e = ExpenseItem{
		Merchant: raw.Merchant,
		Amount:   float64(raw.Amount),
		Currency: raw.Currency,
		Category: raw.Category,
		Note:     raw.Note,
	}
	return nil
}

func (e *ExpenseReport) UnmarshalJSON(b []byte) error {
	var raw struct {
		Total      flexNumber            `json:"total"`
		Currency   string                `json:"currency"`
		Items      []ExpenseItem         `json:"items"`
		ByCategory map[string]flexNumber `json:"by_category"`
		Anomalies  []string              `json:"anomalies"`
		Comment    string                `json:"comment"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	byCat := make(map[string]float64, len(raw.ByCategory))
	for k, v := range raw.ByCategory {
		byCat[k] = float64(v)
	}
	*e = ExpenseReport{
		Total:      float64(raw.Total),
		Currency:   raw.Currency,
		Items:      raw.Items,
		ByCategory: byCat,
		Anomalies:  raw.Anomalies,
		Comment:    raw.Comment,
	}
	return nil
}

func stringArray(desc string) map[string]any {
	return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}}
}

var morningSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"greeting":        map[string]any{"type": "string", "description": "One warm, specific opening line for today"},
		"schedule_lines":  stringArray("Today's meetings/events, one line each: time, title, prep hint if useful"),
		"attention_items": stringArray("Emails or tasks that genuinely need action today, with why"),
		"travel_notes":    stringArray("Upcoming trips or travel context in the next few days; empty if none"),
		"suggestions":     stringArray("2-4 smart, actionable suggestions: prep time, conflicts, gaps, travel logistics"),
	},
	"required": []string{"greeting", "schedule_lines", "attention_items", "travel_notes", "suggestions"},
}

var expenseSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"total":    map[string]any{"type": "number", "description": "Sum of today's expenses in the main currency"},
		"currency": map[string]any{"type": "string", "description": "ISO code of the dominant currency, e.g. EUR"},
		"items": map[string]any{
			"type":        "array",
			"description": "One entry per distinct expense found in the emails",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"merchant": map[string]any{"type": "string"},
					"amount":   map[string]any{"type": "number"},
					"currency": map[string]any{"type": "string"},
					"category": map[string]any{"type": "string", "description": "One of: food, transport, subscriptions, shopping, travel, utilities, other"},
					"note":     map[string]any{"type": "string"},
				},
				"required": []string{"merchant", "amount", "currency", "category"},
			},
		},
		"by_category": map[string]any{
			"type":                 "object",
			"description":          "Category name to summed amount in the main currency",
			"additionalProperties": map[string]any{"type": "number"},
		},
		"anomalies": stringArray("Unusual charges: duplicates, spikes vs the weekly history, unknown merchants"),
		"comment":   map[string]any{"type": "string", "description": "One-line observation about today's spending"},
	},
	"required": []string{"total", "currency", "items", "by_category", "anomalies", "comment"},
}
