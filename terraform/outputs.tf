output "lambda_function_name" {
  value = aws_lambda_function.agent.function_name
}

output "google_oauth_secret_name" {
  value = aws_secretsmanager_secret.google_oauth.name
}

output "telegram_secret_name" {
  value = aws_secretsmanager_secret.telegram.name
}

output "dynamodb_table" {
  value = aws_dynamodb_table.memory.name
}

output "dlq_url" {
  value = aws_sqs_queue.dlq.url
}

output "chat_webhook_url" {
  description = "Register this with cmd/setup -webhook-url"
  value       = aws_lambda_function_url.chat.function_url
}
