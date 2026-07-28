package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// SecretTokenHeader is the header Telegram sends on webhook calls when a
// secret token was registered via SetWebhook.
const SecretTokenHeader = "x-telegram-bot-api-secret-token"

// Update is the subset of a Telegram webhook update the chat agent needs.
type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

type Message struct {
	Text string `json:"text"`
	Chat Chat   `json:"chat"`
}

type Chat struct {
	ID int64 `json:"id"`
}

// ParseUpdate decodes a webhook body.
func ParseUpdate(body []byte) (Update, error) {
	var u Update
	if err := json.Unmarshal(body, &u); err != nil {
		return Update{}, fmt.Errorf("parse telegram update: %w", err)
	}
	return u, nil
}

// FromConfiguredChat reports whether the update came from the one chat this
// agent serves.
func (u Update) FromConfiguredChat(chatID string) bool {
	return u.Message != nil && strconv.FormatInt(u.Message.Chat.ID, 10) == chatID
}

// SetWebhook registers webhookURL for this bot with a secret token that
// Telegram will echo back in the SecretTokenHeader on every delivery.
func (c *Client) SetWebhook(ctx context.Context, webhookURL, secretToken string) error {
	form := url.Values{
		"url":             {webhookURL},
		"secret_token":    {secretToken},
		"allowed_updates": {`["message"]`},
	}
	if err := c.postForm(ctx, "setWebhook", form); err != nil {
		return fmt.Errorf("telegram setWebhook: %w", err)
	}
	return nil
}

// DeleteWebhook removes the bot's webhook registration.
func (c *Client) DeleteWebhook(ctx context.Context) error {
	if err := c.postForm(ctx, "deleteWebhook", url.Values{}); err != nil {
		return fmt.Errorf("telegram deleteWebhook: %w", err)
	}
	return nil
}
