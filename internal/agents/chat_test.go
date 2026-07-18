package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sumonmselim/mumu/internal/googleapi"
	"github.com/sumonmselim/mumu/internal/llm"
)

// scriptedChatLLM calls the tool handler with a fixed sequence, then answers.
type scriptedChatLLM struct {
	calls  []struct{ name, input string }
	answer string
	// captured
	toolResults []string
	gotSystem   string
}

func (s *scriptedChatLLM) Chat(ctx context.Context, system, user string, tools []llm.Tool, handle llm.ToolHandler, maxTurns int) (string, error) {
	s.gotSystem = system
	for _, c := range s.calls {
		out, err := handle(ctx, c.name, json.RawMessage(c.input))
		if err != nil {
			out = "tool error: " + err.Error()
		}
		s.toolResults = append(s.toolResults, out)
	}
	return s.answer, nil
}

func TestChatGmailToolFiltersSensitive(t *testing.T) {
	t.Parallel()
	g := &fakeGoogle{emails: []googleapi.Email{
		{From: "mollie", Subject: "Invoice #42", Date: "Fri", Snippet: "€209.90"},
		{From: "bank", Subject: "Your verification code", Date: "Fri", Snippet: "code 12345"},
	}}
	sllm := &scriptedChatLLM{
		calls: []struct{ name, input string }{
			{"search_gmail", `{"query":"newer_than:7d invoice","max_results":50}`},
		},
		answer: "Found 1 invoice.",
	}
	got, err := Chat(context.Background(), ChatDeps{Google: g, LLM: sllm, Now: testNow(t)}, "find my invoices from last week")
	if err != nil {
		t.Fatal(err)
	}
	if got != "Found 1 invoice." {
		t.Fatalf("answer = %q", got)
	}
	if len(sllm.toolResults) != 1 {
		t.Fatalf("tool calls = %d", len(sllm.toolResults))
	}
	res := sllm.toolResults[0]
	if !strings.Contains(res, "Invoice #42") {
		t.Fatalf("invoice missing from tool result: %q", res)
	}
	if strings.Contains(res, "verification") || strings.Contains(res, "12345") {
		t.Fatalf("sensitive email leaked into tool result: %q", res)
	}
	if !strings.Contains(sllm.gotSystem, "Never include OTPs") {
		t.Fatal("safety rules missing from chat system prompt")
	}
}

func TestChatCalendarTool(t *testing.T) {
	t.Parallel()
	g := &fakeGoogle{events: []googleapi.Event{{Summary: "Standup", Start: "2026-07-18T09:00:00+02:00"}}}
	sllm := &scriptedChatLLM{
		calls: []struct{ name, input string }{
			{"get_calendar_events", `{"start_offset_days":0,"end_offset_days":1}`},
		},
		answer: "One event.",
	}
	if _, err := Chat(context.Background(), ChatDeps{Google: g, LLM: sllm, Now: testNow(t)}, "agenda?"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sllm.toolResults[0], "Standup") {
		t.Fatalf("event missing: %q", sllm.toolResults[0])
	}
}

func TestChatUnknownToolAndBadWindow(t *testing.T) {
	t.Parallel()
	sllm := &scriptedChatLLM{
		calls: []struct{ name, input string }{
			{"delete_everything", `{}`},
			{"get_calendar_events", `{"start_offset_days":0,"end_offset_days":90}`},
		},
		answer: "ok",
	}
	if _, err := Chat(context.Background(), ChatDeps{Google: &fakeGoogle{}, LLM: sllm, Now: testNow(t)}, "hi"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sllm.toolResults[0], "unknown tool") {
		t.Fatalf("unknown tool not rejected: %q", sllm.toolResults[0])
	}
	if !strings.Contains(sllm.toolResults[1], "larger than 31 days") {
		t.Fatalf("oversized window not rejected: %q", sllm.toolResults[1])
	}
}
