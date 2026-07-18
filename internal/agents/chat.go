package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sumonmselim/mumu/internal/llm"
)

// ChatLLM is the slice of llm.Client the chat agent needs.
type ChatLLM interface {
	Chat(ctx context.Context, system, user string, tools []llm.Tool, handle llm.ToolHandler, maxTurns int) (string, error)
}

type ChatDeps struct {
	Google Google
	LLM    ChatLLM
	Now    time.Time // already in the user's timezone
}

const chatMaxTurns = 6

const chatSystemTmpl = `You are a personal assistant replying in Telegram. Today is %s (%s).
You can search the user's Gmail and read their Google Calendar via tools.
Gmail search supports the normal query operators: from:, to:, subject:,
newer_than:7d, older_than:, after:YYYY/MM/DD, before:, has:attachment,
label:, OR, and "quoted phrases".

Rules:
- Ground every answer in tool results; never invent emails or events.
- Prefer one well-built query over many; refine once if the first returns nothing.
- Answer short and skimmable. Telegram legacy Markdown only: *bold*, - lists. No tables, no headers.
- If nothing matches, say so plainly and suggest a better phrasing.
- ` + SafetyRules

var chatTools = []llm.Tool{
	{
		Name:        "search_gmail",
		Description: "Search the user's Gmail with a Gmail query string and return matching messages (from, subject, date, snippet).",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":       map[string]any{"type": "string", "description": "Gmail search query, e.g. newer_than:7d (invoice OR receipt)"},
				"max_results": map[string]any{"type": "integer", "description": "Max messages to return, 1-20, default 10"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "get_calendar_events",
		Description: "List the user's calendar events between two day offsets relative to today (0 = today).",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"start_offset_days": map[string]any{"type": "integer", "description": "First day to include, relative to today. -7 = a week ago, 0 = today"},
				"end_offset_days":   map[string]any{"type": "integer", "description": "Last day to include (inclusive), relative to today. 0 = today, 7 = a week ahead"},
			},
			"required": []string{"start_offset_days", "end_offset_days"},
		},
	},
}

// Chat answers a free-form user question by letting the model drive the
// Gmail/Calendar tools, and returns the final Telegram-ready text.
func Chat(ctx context.Context, d ChatDeps, question string) (string, error) {
	system := fmt.Sprintf(chatSystemTmpl, d.Now.Format("Monday, 2 January 2006"), d.Now.Location())
	answer, err := d.LLM.Chat(ctx, system, question, chatTools, chatToolHandler(d), chatMaxTurns)
	if err != nil {
		return "", fmt.Errorf("chat agent: %w", err)
	}
	return answer, nil
}

func chatToolHandler(d ChatDeps) llm.ToolHandler {
	return func(ctx context.Context, name string, input json.RawMessage) (string, error) {
		switch name {
		case "search_gmail":
			return runGmailSearch(ctx, d, input)
		case "get_calendar_events":
			return runCalendarLookup(ctx, d, input)
		default:
			return "", fmt.Errorf("unknown tool %q", name)
		}
	}
}

func runGmailSearch(ctx context.Context, d ChatDeps, input json.RawMessage) (string, error) {
	var args struct {
		Query      string `json:"query"`
		MaxResults int64  `json:"max_results"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", fmt.Errorf("search_gmail args: %w", err)
	}
	if strings.TrimSpace(args.Query) == "" {
		return "", fmt.Errorf("search_gmail: empty query")
	}
	if args.MaxResults < 1 || args.MaxResults > 20 {
		args.MaxResults = 10
	}
	emails, err := d.Google.Search(ctx, args.Query, args.MaxResults, false)
	if err != nil {
		return "", err
	}
	emails = filterSensitive(emails)
	if len(emails) == 0 {
		return "No matching emails.", nil
	}
	var b strings.Builder
	for i, e := range emails {
		fmt.Fprintf(&b, "%d. From: %s | Subject: %s | Date: %s | %s\n", i+1, e.From, e.Subject, e.Date, e.Snippet)
	}
	return b.String(), nil
}

func runCalendarLookup(ctx context.Context, d ChatDeps, input json.RawMessage) (string, error) {
	var args struct {
		StartOffsetDays int `json:"start_offset_days"`
		EndOffsetDays   int `json:"end_offset_days"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return "", fmt.Errorf("get_calendar_events args: %w", err)
	}
	if args.EndOffsetDays < args.StartOffsetDays {
		args.StartOffsetDays, args.EndOffsetDays = args.EndOffsetDays, args.StartOffsetDays
	}
	if args.EndOffsetDays-args.StartOffsetDays > 31 {
		return "", fmt.Errorf("get_calendar_events: window larger than 31 days")
	}
	dayStart := time.Date(d.Now.Year(), d.Now.Month(), d.Now.Day(), 0, 0, 0, 0, d.Now.Location())
	from := dayStart.AddDate(0, 0, args.StartOffsetDays)
	to := dayStart.AddDate(0, 0, args.EndOffsetDays+1)
	events, err := d.Google.EventsBetween(ctx, from, to)
	if err != nil {
		return "", err
	}
	if len(events) == 0 {
		return "No events in that window.", nil
	}
	var b strings.Builder
	writeEvents(&b, events)
	return b.String(), nil
}
