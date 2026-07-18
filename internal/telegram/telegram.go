// Package telegram delivers messages via the Telegram Bot API.
package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.telegram.org"

// Telegram hard-caps message length at 4096 chars.
const maxMessageLen = 4000

type Client struct {
	http    *http.Client
	baseURL string
	token   string
	chatID  string
}

func New(token, chatID string) *Client {
	return &Client{
		http:    &http.Client{Timeout: 30 * time.Second},
		baseURL: defaultBaseURL,
		token:   token,
		chatID:  chatID,
	}
}

// NewWithBaseURL exists for tests against httptest servers.
func NewWithBaseURL(token, chatID, baseURL string) *Client {
	c := New(token, chatID)
	c.baseURL = baseURL
	return c
}

type apiResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
}

// Send posts a Markdown-formatted message to the configured chat.
func (c *Client) Send(ctx context.Context, text string) error {
	if len(text) > maxMessageLen {
		text = text[:maxMessageLen] + "\n… (truncated)"
	}
	form := url.Values{
		"chat_id":    {c.chatID},
		"text":       {text},
		"parse_mode": {"Markdown"},
	}
	err := c.postForm(ctx, "sendMessage", form)
	if err != nil && strings.Contains(err.Error(), "parse") {
		// Malformed Markdown makes Telegram reject the whole message;
		// retry without parse_mode so the briefing still arrives.
		form.Del("parse_mode")
		if plainErr := c.postForm(ctx, "sendMessage", form); plainErr == nil {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("telegram send: %w", err)
	}
	return nil
}

func (c *Client) postForm(ctx context.Context, method string, form url.Values) error {
	endpoint := fmt.Sprintf("%s/bot%s/%s", c.baseURL, c.token, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if err != nil {
		return err
	}
	var api apiResponse
	if err := json.Unmarshal(body, &api); err != nil {
		return fmt.Errorf("telegram: status %d, unparseable body", res.StatusCode)
	}
	if !api.OK {
		return fmt.Errorf("telegram: status %d: %s", res.StatusCode, api.Description)
	}
	return nil
}

// Escape neutralizes legacy-Markdown control characters in dynamic text.
func Escape(s string) string {
	r := strings.NewReplacer("_", "\\_", "*", "\\*", "`", "\\`", "[", "\\[")
	return r.Replace(s)
}
