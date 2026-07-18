// Lambda entrypoint: one binary serves the two scheduled agents (EventBridge
// Scheduler selects the mode via the event payload) and the Telegram chat
// webhook (delivered through the Lambda Function URL).
package main

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // provided.al2023 has no tzdata; embed it

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"

	"github.com/sumonmselim/mumu/internal/agents"
	"github.com/sumonmselim/mumu/internal/config"
	"github.com/sumonmselim/mumu/internal/googleapi"
	"github.com/sumonmselim/mumu/internal/llm"
	"github.com/sumonmselim/mumu/internal/memory"
	"github.com/sumonmselim/mumu/internal/telegram"
	"github.com/sumonmselim/mumu/internal/vault"
)

type scheduledEvent struct {
	Agent string `json:"agent"` // "morning" | "evening"
}

// deps is everything a single invocation needs, built once per event.
type deps struct {
	cfg      config.Config
	awsCfg   aws.Config
	vc       *vault.Client
	tg       vault.Telegram
	notifier *telegram.Client
	now      time.Time
}

func buildDeps(ctx context.Context) (deps, error) {
	cfg, err := config.Load()
	if err != nil {
		return deps{}, err
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return deps{}, fmt.Errorf("aws config: %w", err)
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return deps{}, fmt.Errorf("load timezone %s: %w", cfg.Timezone, err)
	}
	vc := vault.New(awsCfg)
	tg, err := vc.Telegram(ctx, cfg.TelegramSecretARN)
	if err != nil {
		return deps{}, err
	}
	return deps{
		cfg:      cfg,
		awsCfg:   awsCfg,
		vc:       vc,
		tg:       tg,
		notifier: telegram.New(tg.BotToken, tg.ChatID),
		now:      time.Now().In(loc),
	}, nil
}

func (d deps) google(ctx context.Context) (*googleapi.Client, error) {
	creds, err := d.vc.GoogleOAuth(ctx, d.cfg.GoogleSecretARN)
	if err != nil {
		return nil, err
	}
	return googleapi.New(ctx, creds)
}

// handler receives either a Scheduler payload or a Function URL request;
// the request-context shape tells them apart.
func handler(ctx context.Context, raw json.RawMessage) (any, error) {
	var probe struct {
		RequestContext *struct {
			HTTP *struct {
				Method string `json:"method"`
			} `json:"http"`
		} `json:"requestContext"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil && probe.RequestContext != nil && probe.RequestContext.HTTP != nil {
		var req events.LambdaFunctionURLRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, fmt.Errorf("decode function url request: %w", err)
		}
		return handleWebhook(ctx, req), nil
	}

	var ev scheduledEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, fmt.Errorf("decode scheduled event: %w", err)
	}
	return nil, handleScheduled(ctx, ev)
}

func handleScheduled(ctx context.Context, ev scheduledEvent) error {
	d, err := buildDeps(ctx)
	if err != nil {
		return err
	}
	// From here on, failures are reported to Telegram too — never fail silently.
	if err := runScheduled(ctx, d, ev.Agent); err != nil {
		slog.Error("agent run failed", "agent", ev.Agent, "error", err)
		notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if nerr := d.notifier.Send(notifyCtx, fmt.Sprintf("⚠️ %s agent failed: %v", ev.Agent, err)); nerr != nil {
			slog.Error("failure notification also failed", "error", nerr)
		}
		return err
	}
	return nil
}

func runScheduled(ctx context.Context, d deps, agent string) error {
	gc, err := d.google(ctx)
	if err != nil {
		return err
	}
	runDeps := agents.Deps{
		Google: gc,
		LLM:    llm.New(d.awsCfg, d.cfg.ModelID, d.cfg.FallbackModelID),
		Memory: memory.New(d.awsCfg, d.cfg.TableName),
		Now:    d.now,
	}

	var msg string
	switch agent {
	case "morning":
		msg, err = agents.Morning(ctx, runDeps)
	case "evening":
		msg, err = agents.Evening(ctx, runDeps)
	default:
		return fmt.Errorf("unknown agent %q (want morning|evening)", agent)
	}
	if err != nil {
		return fmt.Errorf("%s agent: %w", agent, err)
	}
	if err := d.notifier.Send(ctx, msg); err != nil {
		return err
	}
	slog.Info("summary delivered", "agent", agent, "chars", len(msg))
	return nil
}

// handleWebhook serves Telegram chat messages. It always returns 200 so
// Telegram does not retry: duplicates are handled via update-id dedup, and
// real failures are reported to the user in the chat itself.
func handleWebhook(ctx context.Context, req events.LambdaFunctionURLRequest) events.LambdaFunctionURLResponse {
	ok := events.LambdaFunctionURLResponse{StatusCode: 200, Body: "ok"}

	d, err := buildDeps(ctx)
	if err != nil {
		slog.Error("webhook: deps", "error", err)
		return events.LambdaFunctionURLResponse{StatusCode: 500, Body: "error"}
	}
	if d.tg.WebhookSecret == "" ||
		subtle.ConstantTimeCompare([]byte(req.Headers[telegram.SecretTokenHeader]), []byte(d.tg.WebhookSecret)) != 1 {
		slog.Warn("webhook: bad or missing secret token")
		return events.LambdaFunctionURLResponse{StatusCode: 401, Body: "unauthorized"}
	}

	body := []byte(req.Body)
	if req.IsBase64Encoded {
		body, err = base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			slog.Warn("webhook: bad base64 body", "error", err)
			return ok
		}
	}
	update, err := telegram.ParseUpdate(body)
	if err != nil {
		slog.Warn("webhook: unparseable update", "error", err)
		return ok
	}
	if !update.FromConfiguredChat(d.tg.ChatID) || strings.TrimSpace(update.Message.Text) == "" {
		return ok // not our user, or no text — ignore silently
	}

	mem := memory.New(d.awsCfg, d.cfg.TableName)
	fresh, err := mem.MarkUpdateProcessed(ctx, update.UpdateID)
	if err != nil {
		slog.Error("webhook: dedup", "error", err)
		return ok
	}
	if !fresh {
		slog.Info("webhook: duplicate update skipped", "update_id", update.UpdateID)
		return ok
	}

	question := strings.TrimSpace(update.Message.Text)
	if question == "/start" || question == "/help" {
		_ = d.notifier.Send(ctx, "Hi! Ask me about your email or calendar, e.g. *find my invoices from last week* or *what's on my agenda tomorrow?*")
		return ok
	}

	answer, err := answerQuestion(ctx, d, question)
	if err != nil {
		slog.Error("webhook: chat failed", "error", err)
		answer = "⚠️ Sorry, I couldn't process that: " + err.Error()
	}
	if err := d.notifier.Send(ctx, answer); err != nil {
		slog.Error("webhook: telegram send failed", "error", err)
	}
	slog.Info("chat answered", "chars", len(answer))
	return ok
}

func answerQuestion(ctx context.Context, d deps, question string) (string, error) {
	gc, err := d.google(ctx)
	if err != nil {
		return "", err
	}
	return agents.Chat(ctx, agents.ChatDeps{
		Google: gc,
		LLM:    llm.New(d.awsCfg, d.cfg.ModelID, d.cfg.FallbackModelID),
		Now:    d.now,
	}, question)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	lambda.Start(handler)
}
