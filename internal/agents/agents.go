// Package agents implements the morning briefing and evening expense runs.
package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sumonmselim/mumu/internal/googleapi"
	"github.com/sumonmselim/mumu/internal/llm"
	"github.com/sumonmselim/mumu/internal/memory"
)

// Google is the slice of googleapi.Client the agents need.
type Google interface {
	EventsBetween(ctx context.Context, from, to time.Time) ([]googleapi.Event, error)
	Search(ctx context.Context, query string, max int64, includeBody bool) ([]googleapi.Email, error)
}

// LLM is the slice of llm.Client the agents need.
type LLM interface {
	Generate(ctx context.Context, system, user string, tool llm.Tool) (json.RawMessage, error)
}

// Memory is the slice of memory.Store the agents need.
type Memory interface {
	Preferences(ctx context.Context) (string, error)
	PutDayExpenses(ctx context.Context, d memory.DayExpenses) error
	RecentExpenses(ctx context.Context, endDate time.Time) ([]memory.DayExpenses, error)
}

type Deps struct {
	Google Google
	LLM    LLM
	Memory Memory
	Now    time.Time // already in the user's timezone
}

const morningSystem = `You are a sharp personal chief-of-staff writing a morning briefing.
Be concise, concrete, and proactive: surface conflicts, prep time, travel logistics.
Never invent events or emails that are not in the provided data. If a section has
nothing relevant, return an empty array for it.
` + SafetyRules

// Morning builds the briefing data, asks the model to reason over it, and
// returns the rendered Telegram Markdown.
func Morning(ctx context.Context, d Deps) (string, error) {
	dayStart := time.Date(d.Now.Year(), d.Now.Month(), d.Now.Day(), 0, 0, 0, 0, d.Now.Location())
	today, err := d.Google.EventsBetween(ctx, dayStart, dayStart.AddDate(0, 0, 1))
	if err != nil {
		return "", err
	}
	week, err := d.Google.EventsBetween(ctx, dayStart.AddDate(0, 0, 1), dayStart.AddDate(0, 0, 7))
	if err != nil {
		return "", err
	}
	emails, err := d.Google.Search(ctx, "is:unread newer_than:2d category:primary", 15, false)
	if err != nil {
		return "", err
	}
	emails = filterSensitive(emails)
	prefs, err := d.Memory.Preferences(ctx)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Date: %s (%s)\n", d.Now.Format("Monday, 2 January 2006"), d.Now.Location())
	if prefs != "" {
		fmt.Fprintf(&b, "\nUser preferences/context:\n%s\n", prefs)
	}
	b.WriteString("\nToday's calendar:\n")
	writeEvents(&b, today)
	b.WriteString("\nNext 6 days (for travel/prep context):\n")
	writeEvents(&b, week)
	b.WriteString("\nRecent unread emails:\n")
	if len(emails) == 0 {
		b.WriteString("- none\n")
	}
	for _, e := range emails {
		fmt.Fprintf(&b, "- From %s | %s | %s\n", e.From, e.Subject, e.Snippet)
	}

	raw, err := d.LLM.Generate(ctx, morningSystem, b.String(), llm.Tool{
		Name:        "morning_briefing",
		Description: "Deliver the structured morning briefing",
		Schema:      morningSchema,
	})
	if err != nil {
		return "", err
	}
	var br MorningBriefing
	if err := json.Unmarshal(raw, &br); err != nil {
		return "", fmt.Errorf("decode morning briefing: %w", err)
	}
	return RenderMorning(br, d.Now), nil
}

const eveningSystem = `You are a meticulous personal finance assistant. Extract real expenses
from the provided receipt/invoice emails. Ignore marketing, quotes, and refunds unless
clearly charged today. Convert obvious duplicates into a single item. Categories:
food, transport, subscriptions, shopping, travel, utilities, other. If there are no
expenses, return total 0 with empty items. Use the weekly history to spot anomalies.
` + SafetyRules

// Evening scans receipts, produces the expense report, stores today's totals,
// and returns the rendered Telegram Markdown.
func Evening(ctx context.Context, d Deps) (string, error) {
	query := `newer_than:1d (receipt OR invoice OR "order confirmation" OR "payment" OR "your purchase")`
	emails, err := d.Google.Search(ctx, query, 20, true)
	if err != nil {
		return "", err
	}
	emails = filterSensitive(emails)
	history, err := d.Memory.RecentExpenses(ctx, d.Now)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Date: %s\n", d.Now.Format("2006-01-02"))
	b.WriteString("\nWeekly history (previous evening totals):\n")
	if len(history) == 0 {
		b.WriteString("- none yet\n")
	}
	for _, h := range history {
		fmt.Fprintf(&b, "- %s: %.2f %s\n", h.Date, h.Total, h.Currency)
	}
	b.WriteString("\nToday's receipt/expense emails:\n")
	if len(emails) == 0 {
		b.WriteString("- none\n")
	}
	for i, e := range emails {
		fmt.Fprintf(&b, "--- email %d ---\nFrom: %s\nSubject: %s\nDate: %s\nBody: %s\n", i+1, e.From, e.Subject, e.Date, firstNonEmpty(e.Body, e.Snippet))
	}

	raw, err := d.LLM.Generate(ctx, eveningSystem, b.String(), llm.Tool{
		Name:        "expense_report",
		Description: "Deliver the structured daily expense report",
		Schema:      expenseSchema,
	})
	if err != nil {
		return "", err
	}
	var rep ExpenseReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return "", fmt.Errorf("decode expense report: %w", err)
	}

	if err := d.Memory.PutDayExpenses(ctx, memory.DayExpenses{
		Date:       d.Now.Format("2006-01-02"),
		Total:      rep.Total,
		Currency:   rep.Currency,
		ByCategory: rep.ByCategory,
	}); err != nil {
		return "", err
	}
	return RenderEvening(rep, history, d.Now), nil
}

func writeEvents(b *strings.Builder, events []googleapi.Event) {
	if len(events) == 0 {
		b.WriteString("- none\n")
		return
	}
	for _, e := range events {
		when := e.Start
		if !e.AllDay {
			if t, err := time.Parse(time.RFC3339, e.Start); err == nil {
				when = t.Format("Mon 15:04")
			}
		}
		loc := ""
		if e.Location != "" {
			loc = " @ " + e.Location
		}
		fmt.Fprintf(b, "- %s | %s%s\n", when, e.Summary, loc)
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
