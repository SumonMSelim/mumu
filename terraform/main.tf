terraform {
  required_version = ">= 1.7"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.60"
    }
  }
}

provider "aws" {
  region = var.region
  default_tags {
    tags = var.tags
  }
}

data "aws_caller_identity" "current" {}

locals {
  lambda_zip = "${path.module}/../build/agent.zip"
}

# --- State & memory -----------------------------------------------------------

resource "aws_dynamodb_table" "memory" {
  name         = "${var.project}-memory"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"
  range_key    = "sk"

  attribute {
    name = "pk"
    type = "S"
  }
  attribute {
    name = "sk"
    type = "S"
  }

  point_in_time_recovery {
    enabled = true
  }

  ttl {
    attribute_name = "expires_at"
    enabled        = true
  }
}

# --- Credentials (values are set out-of-band, never in IaC) -------------------

resource "aws_secretsmanager_secret" "google_oauth" {
  name        = "${var.project}/google-oauth"
  description = "Google OAuth client + refresh token; populated by cmd/setup"
}

resource "aws_secretsmanager_secret" "telegram" {
  name        = "${var.project}/telegram"
  description = "Telegram bot token + chat id; populated via aws secretsmanager put-secret-value"
}

# --- Lambda -------------------------------------------------------------------

resource "aws_cloudwatch_log_group" "agent" {
  name              = "/aws/lambda/${var.project}"
  retention_in_days = 14
}

resource "aws_lambda_function" "agent" {
  function_name = var.project
  role          = aws_iam_role.lambda.arn
  runtime       = "provided.al2023"
  architectures = ["arm64"]
  handler       = "bootstrap"

  filename         = local.lambda_zip
  source_code_hash = filebase64sha256(local.lambda_zip)

  timeout     = 120
  memory_size = 256

  environment {
    variables = {
      TABLE_NAME                = aws_dynamodb_table.memory.name
      GOOGLE_SECRET_ARN         = aws_secretsmanager_secret.google_oauth.arn
      TELEGRAM_SECRET_ARN       = aws_secretsmanager_secret.telegram.arn
      BEDROCK_MODEL_ID          = var.bedrock_model_id
      BEDROCK_FALLBACK_MODEL_ID = var.bedrock_fallback_model_id
      AGENT_TIMEZONE            = var.timezone
    }
  }

  depends_on = [aws_cloudwatch_log_group.agent]
}

# Telegram chat webhook endpoint. Auth type NONE is intentional: requests are
# authenticated in-code via the Telegram secret token header plus a chat-id
# allowlist, and update-id dedup makes retries idempotent.
resource "aws_lambda_function_url" "chat" {
  function_name      = aws_lambda_function.agent.function_name
  authorization_type = "NONE"
}
