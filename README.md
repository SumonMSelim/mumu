# Personal Daily Intelligence Agent

An always-on personal agent on AWS. Twice a day it reads your Google Calendar
and Gmail, reasons over them with Amazon Bedrock (Nova), and sends you a
Telegram briefing — automatically, on schedule, with persistent memory.

Built for the AWS "Always-On Agent" weekend challenge.

## What it does

**☀️ Morning agent — 07:00 (Europe/Amsterdam)**
- Today's calendar with prep hints, plus a 6-day lookahead for travel context
- Unread emails that actually need attention (and why)
- Smart suggestions: conflicts, prep time, travel logistics

**🌙 Evening agent — 22:00 (Europe/Amsterdam)**
- Scans Gmail for today's receipts, invoices, and order confirmations
- Total spent, breakdown by category, notable expenses and anomalies
- 7-day trend computed from DynamoDB history

Both summaries are LLM-reasoned (not raw data dumps) and delivered as
Markdown-formatted Telegram messages. Failures are never silent: any error is
logged to CloudWatch **and** reported to your Telegram chat.

## Architecture

```
EventBridge Scheduler (timezone-aware cron, Europe/Amsterdam)
  ├── cron(0 7 * * ? *)  → payload {"agent":"morning"}
  └── cron(0 22 * * ? *) → payload {"agent":"evening"}
              │   retry ×2, SQS dead-letter queue
              ▼
      AWS Lambda (Go, provided.al2023, arm64, 256 MB)
        ├── Google Calendar + Gmail   (readonly OAuth2, refresh token)
        ├── Amazon Bedrock Converse   (nova-pro → nova-lite fallback,
        │                              forced Tool Use ⇒ strict JSON)
        ├── DynamoDB                  (preferences, daily expense history)
        └── Telegram Bot API          (Markdown message)

      Secrets Manager: personal-agent/google-oauth, personal-agent/telegram
```

Design choices:
- **One Lambda, two schedules** — the Scheduler payload picks the agent; one
  binary, one least-privilege role, less infrastructure.
- **Forced tool use on the Converse API** — Nova must answer by "calling" a
  JSON-schema tool, so output is always parseable; Go renders the Telegram
  Markdown deterministically.
- **Timezone-aware scheduling** — `schedule_expression_timezone` handles DST;
  no UTC cron math.
- **Memory** — single DynamoDB table (`pk`/`sk`). Evening runs store daily
  totals; the weekly trend is computed in Go from real history, not
  hallucinated by the model.
- **Cost** — 2 invocations/day, on-demand DynamoDB, Nova pricing: well under
  $1/month.

## Setup

Prerequisites: AWS account + credentials, Terraform ≥ 1.7, Docker (builds run
in a `golang:1.25` container — no local Go needed), a Google account, Telegram.

### 1. Telegram bot

1. Message [@BotFather](https://t.me/BotFather) → `/newbot` → follow prompts →
   copy the **bot token**.
2. Message your new bot (any text), then get your **chat id**:
   `https://api.telegram.org/bot<TOKEN>/getUpdates` → `result[0].message.chat.id`.

### 2. Google OAuth client

1. [Google Cloud Console](https://console.cloud.google.com/) → new project →
   enable **Google Calendar API** and **Gmail API**.
2. OAuth consent screen: External, add yourself as a test user.
3. Credentials → Create credentials → OAuth client ID → **Desktop app** →
   note client ID and secret.

### 3. Deploy infrastructure

```sh
make deploy          # builds the Lambda in Docker, then terraform apply
```

Region defaults to `us-east-1` (Nova Pro directly invokable as
`amazon.nova-pro-v1:0`). For an EU deployment set
`-var region=eu-central-1 -var bedrock_model_id=eu.amazon.nova-pro-v1:0`
(cross-region inference profile). Also make sure Nova model access is enabled
in the Bedrock console for your region.

### 4. Store credentials (out-of-band — never in Terraform state)

Copy `env.example` to `.env` and fill in the four values, then:

```sh
go run ./cmd/setup      # pushes Telegram creds, then runs Google browser consent
```

The `.env` file is only read by this CLI on your machine; the values are stored
in Secrets Manager and the Lambda fetches them from there at runtime. Flags
(`-client-id`, `-bot-token`, …) override `.env`; `-skip-google` /
`-skip-telegram` run one step alone. See `go run ./cmd/setup -h`.

### 5. Test end-to-end

```sh
aws lambda invoke --function-name personal-agent \
    --payload '{"agent":"morning"}' --cli-binary-format raw-in-base64-out /dev/null
aws lambda invoke --function-name personal-agent \
    --payload '{"agent":"evening"}' --cli-binary-format raw-in-base64-out /dev/null
```

Both should land in your Telegram within ~15 seconds.

Unit tests (no network, table-driven):

```sh
make test
```

### Optional: preferences memory

Seed free-form context the agent injects into prompts:

```sh
aws dynamodb put-item --table-name personal-agent-memory --item \
  '{"pk":{"S":"USER#me"},"sk":{"S":"PREFS"},"notes":{"S":"I bike to meetings; flag anything >30min away. Currency: EUR."}}'
```

## Repository layout

```
cmd/agent/        Lambda entrypoint (mode switch)
cmd/setup/        one-time Google OAuth CLI → Secrets Manager
internal/agents/  morning & evening orchestration, prompts, schemas, rendering
internal/llm/     Bedrock Converse + forced tool use + model fallback
internal/googleapi, internal/telegram, internal/memory, internal/vault, internal/config
terraform/        Lambda, Scheduler, DynamoDB, Secrets, IAM, DLQ, log retention
```

## Contest notes

- **Always-on**: EventBridge Scheduler fires the agent with no human trigger;
  retries + DLQ cover transient failures; error notifications close the loop.
- **1P models only**: `amazon.nova-pro-v1:0` primary, `amazon.nova-lite-v1:0`
  automatic fallback, both via the Converse API with Tool Use.
- **Security**: least-privilege IAM (two secret ARNs, one table, two model
  ARNs, own log group), readonly Google scopes, no credentials in code, env
  vars, or Terraform state; log retention capped at 14 days.
- **Extensible**: add an agent = one Go function + one schedule resource.
