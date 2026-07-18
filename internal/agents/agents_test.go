package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sumonmselim/mumu/internal/googleapi"
	"github.com/sumonmselim/mumu/internal/llm"
	"github.com/sumonmselim/mumu/internal/memory"
)

type fakeGoogle struct {
	events []googleapi.Event
	emails []googleapi.Email
}

func (f *fakeGoogle) EventsBetween(context.Context, time.Time, time.Time) ([]googleapi.Event, error) {
	return f.events, nil
}
func (f *fakeGoogle) Search(context.Context, string, int64, bool) ([]googleapi.Email, error) {
	return f.emails, nil
}

type fakeLLM struct {
	gotSystem string
	gotUser   string
	gotTool   string
	out       string
}

func (f *fakeLLM) Generate(_ context.Context, system, user string, tool llm.Tool) (json.RawMessage, error) {
	f.gotSystem, f.gotUser, f.gotTool = system, user, tool.Name
	return json.RawMessage(f.out), nil
}

type fakeMemory struct {
	prefs  string
	recent []memory.DayExpenses
	put    *memory.DayExpenses
}

func (f *fakeMemory) Preferences(context.Context) (string, error) { return f.prefs, nil }
func (f *fakeMemory) PutDayExpenses(_ context.Context, d memory.DayExpenses) error {
	f.put = &d
	return nil
}
func (f *fakeMemory) RecentExpenses(context.Context, time.Time) ([]memory.DayExpenses, error) {
	return f.recent, nil
}

func testNow(t *testing.T) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 7, 18, 7, 0, 0, 0, loc)
}

func TestMorning(t *testing.T) {
	t.Parallel()
	g := &fakeGoogle{
		events: []googleapi.Event{{Summary: "Standup", Start: "2026-07-18T09:30:00+02:00", Location: "Zoom"}},
		emails: []googleapi.Email{{From: "boss@work", Subject: "Q3 numbers", Snippet: "please review"}},
	}
	l := &fakeLLM{out: `{"greeting":"Good morning!","schedule_lines":["09:30 Standup"],"attention_items":["Reply to Q3 numbers"],"travel_notes":[],"suggestions":["Block 10:00-12:00 for review"]}`}
	m := &fakeMemory{prefs: "prefers metric units"}

	msg, err := Morning(context.Background(), Deps{Google: g, LLM: l, Memory: m, Now: testNow(t)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Standup", "boss@work", "prefers metric units"} {
		if !strings.Contains(l.gotUser, want) {
			t.Errorf("LLM prompt missing %q", want)
		}
	}
	if l.gotTool != "morning_briefing" {
		t.Errorf("tool = %q, want morning_briefing", l.gotTool)
	}
	for _, want := range []string{"Morning Briefing", "Good morning!", "09:30 Standup", "Block 10:00-12:00"} {
		if !strings.Contains(msg, want) {
			t.Errorf("rendered message missing %q\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "Travel") {
		t.Errorf("empty travel section should be omitted:\n%s", msg)
	}
}

func TestEveningStoresTotalsAndRendersTrend(t *testing.T) {
	t.Parallel()
	g := &fakeGoogle{emails: []googleapi.Email{{From: "no-reply@shop", Subject: "Receipt", Body: "You paid EUR 25.00"}}}
	l := &fakeLLM{out: `{"total":25,"currency":"EUR","items":[{"merchant":"Shop","amount":25,"currency":"EUR","category":"shopping","note":""}],"by_category":{"shopping":25},"anomalies":[],"comment":"quiet day"}`}
	m := &fakeMemory{recent: []memory.DayExpenses{
		{Date: "2026-07-16", Total: 10, Currency: "EUR"},
		{Date: "2026-07-17", Total: 15, Currency: "EUR"},
	}}

	msg, err := Evening(context.Background(), Deps{Google: g, LLM: l, Memory: m, Now: testNow(t)})
	if err != nil {
		t.Fatal(err)
	}
	if m.put == nil {
		t.Fatal("today's totals were not stored in memory")
	}
	if m.put.Date != "2026-07-18" || m.put.Total != 25 || m.put.Currency != "EUR" {
		t.Errorf("stored record = %+v", *m.put)
	}
	if !strings.Contains(l.gotUser, "2026-07-17: 15.00 EUR") {
		t.Errorf("prompt missing weekly history:\n%s", l.gotUser)
	}
	// trend: 10 + 15 + 25 = 50 over 3 days
	for _, want := range []string{"Total:* 25.00 EUR", "7-day total:* 50.00 EUR", "quiet day"} {
		if !strings.Contains(msg, want) {
			t.Errorf("rendered message missing %q\n%s", want, msg)
		}
	}
}

func TestEveningBadLLMJSON(t *testing.T) {
	t.Parallel()
	g := &fakeGoogle{}
	l := &fakeLLM{out: `not json`}
	m := &fakeMemory{}
	if _, err := Evening(context.Background(), Deps{Google: g, LLM: l, Memory: m, Now: testNow(t)}); err == nil {
		t.Fatal("want decode error, got nil")
	}
	if m.put != nil {
		t.Fatal("must not store totals when the report failed to decode")
	}
}
