package agents

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sumonmselim/mumu/internal/memory"
	"github.com/sumonmselim/mumu/internal/telegram"
)

// RenderMorning turns the briefing into Telegram legacy-Markdown.
func RenderMorning(b MorningBriefing, now time.Time) string {
	var s strings.Builder
	fmt.Fprintf(&s, "☀️ *Morning Briefing — %s*\n\n", now.Format("Mon, 2 Jan"))
	if b.Greeting != "" {
		s.WriteString(telegram.Escape(b.Greeting) + "\n\n")
	}
	section(&s, "🗓 *Today*", b.ScheduleLines, "Nothing on the calendar — deep work day?")
	section(&s, "📬 *Needs attention*", b.AttentionItems, "")
	section(&s, "✈️ *Travel*", b.TravelNotes, "")
	section(&s, "💡 *Suggestions*", b.Suggestions, "")
	return strings.TrimSpace(s.String())
}

// RenderEvening turns the expense report plus history into Telegram Markdown.
func RenderEvening(r ExpenseReport, history []memory.DayExpenses, now time.Time) string {
	var s strings.Builder
	fmt.Fprintf(&s, "🌙 *Daily Expenses — %s*\n\n", now.Format("Mon, 2 Jan"))
	fmt.Fprintf(&s, "*Total:* %.2f %s\n", r.Total, telegram.Escape(r.Currency))

	if len(r.ByCategory) > 0 {
		s.WriteString("\n*By category:*\n")
		for _, cat := range sortedKeys(r.ByCategory) {
			fmt.Fprintf(&s, "  • %s: %.2f\n", telegram.Escape(cat), r.ByCategory[cat])
		}
	}
	if len(r.Items) > 0 {
		s.WriteString("\n*Expenses:*\n")
		for _, it := range r.Items {
			note := ""
			if it.Note != "" {
				note = " — " + it.Note
			}
			fmt.Fprintf(&s, "  • %s: %.2f %s (%s)%s\n",
				telegram.Escape(it.Merchant), it.Amount, telegram.Escape(it.Currency), telegram.Escape(it.Category), telegram.Escape(note))
		}
	}
	section(&s, "\n⚠️ *Anomalies*", r.Anomalies, "")

	// Weekly trend is computed in Go from stored history, not by the model.
	if len(history) > 0 {
		var sum float64
		for _, h := range history {
			sum += h.Total
		}
		weekTotal := sum + r.Total
		fmt.Fprintf(&s, "\n📈 *7-day total:* %.2f %s (avg %.2f/day over %d days)\n",
			weekTotal, telegram.Escape(r.Currency), weekTotal/float64(len(history)+1), len(history)+1)
	}
	if r.Comment != "" {
		s.WriteString("\n_" + telegram.Escape(r.Comment) + "_\n")
	}
	return strings.TrimSpace(s.String())
}

func section(s *strings.Builder, title string, lines []string, emptyLine string) {
	if len(lines) == 0 && emptyLine == "" {
		return
	}
	s.WriteString("\n" + title + "\n")
	if len(lines) == 0 {
		s.WriteString(telegram.Escape(emptyLine) + "\n")
		return
	}
	for _, l := range lines {
		s.WriteString("  • " + telegram.Escape(l) + "\n")
	}
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
