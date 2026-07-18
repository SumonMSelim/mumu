// Package googleapi reads today's calendar and relevant Gmail messages.
package googleapi

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"golang.org/x/oauth2"
	googleoauth "golang.org/x/oauth2/google"
	calendar "google.golang.org/api/calendar/v3"
	gmail "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"

	"github.com/sumonmselim/mumu/internal/vault"
)

// Scopes requested during setup; the agent itself is read-only.
var Scopes = []string{calendar.CalendarReadonlyScope, gmail.GmailReadonlyScope}

type Event struct {
	Summary  string
	Start    string
	End      string
	Location string
	AllDay   bool
}

type Email struct {
	From    string
	Subject string
	Date    string
	Snippet string
	Body    string
}

type Client struct {
	cal  *calendar.Service
	mail *gmail.Service
}

func New(ctx context.Context, creds vault.GoogleOAuth) (*Client, error) {
	conf := &oauth2.Config{
		ClientID:     creds.ClientID,
		ClientSecret: creds.ClientSecret,
		Endpoint:     googleoauth.Endpoint,
		Scopes:       Scopes,
	}
	ts := conf.TokenSource(ctx, &oauth2.Token{RefreshToken: creds.RefreshToken})
	calSvc, err := calendar.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, fmt.Errorf("calendar service: %w", err)
	}
	mailSvc, err := gmail.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, fmt.Errorf("gmail service: %w", err)
	}
	return &Client{cal: calSvc, mail: mailSvc}, nil
}

// EventsBetween lists single events on the primary calendar in [from, to).
func (c *Client) EventsBetween(ctx context.Context, from, to time.Time) ([]Event, error) {
	res, err := c.cal.Events.List("primary").
		Context(ctx).
		TimeMin(from.Format(time.RFC3339)).
		TimeMax(to.Format(time.RFC3339)).
		SingleEvents(true).
		OrderBy("startTime").
		MaxResults(50).
		Do()
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	events := make([]Event, 0, len(res.Items))
	for _, it := range res.Items {
		if it.Status == "cancelled" {
			continue
		}
		e := Event{Summary: it.Summary, Location: it.Location}
		if it.Start != nil {
			if it.Start.DateTime != "" {
				e.Start = it.Start.DateTime
			} else {
				e.Start, e.AllDay = it.Start.Date, true
			}
		}
		if it.End != nil {
			if it.End.DateTime != "" {
				e.End = it.End.DateTime
			} else {
				e.End = it.End.Date
			}
		}
		events = append(events, e)
	}
	return events, nil
}

// Search returns up to max messages matching a Gmail query, bodies truncated.
func (c *Client) Search(ctx context.Context, query string, max int64, includeBody bool) ([]Email, error) {
	list, err := c.mail.Users.Messages.List("me").Context(ctx).Q(query).MaxResults(max).Do()
	if err != nil {
		return nil, fmt.Errorf("gmail search %q: %w", query, err)
	}
	emails := make([]Email, 0, len(list.Messages))
	for _, m := range list.Messages {
		format := "metadata"
		if includeBody {
			format = "full"
		}
		msg, err := c.mail.Users.Messages.Get("me", m.Id).Context(ctx).Format(format).Do()
		if err != nil {
			return nil, fmt.Errorf("gmail get %s: %w", m.Id, err)
		}
		e := Email{Snippet: msg.Snippet}
		for _, h := range msg.Payload.Headers {
			switch h.Name {
			case "From":
				e.From = h.Value
			case "Subject":
				e.Subject = h.Value
			case "Date":
				e.Date = h.Value
			}
		}
		if includeBody {
			e.Body = truncate(plainText(msg.Payload), 1500)
		}
		emails = append(emails, e)
	}
	return emails, nil
}

func plainText(p *gmail.MessagePart) string {
	if p == nil {
		return ""
	}
	if p.MimeType == "text/plain" && p.Body != nil && p.Body.Data != "" {
		b, err := base64.URLEncoding.DecodeString(p.Body.Data)
		if err != nil {
			return ""
		}
		return string(b)
	}
	for _, part := range p.Parts {
		if s := plainText(part); s != "" {
			return s
		}
	}
	return ""
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
