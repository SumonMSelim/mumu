# Two schedules, one Lambda: the payload picks the agent. Timezone-aware
# cron means DST in Europe/Amsterdam is handled by EventBridge, not by us.

resource "aws_sqs_queue" "dlq" {
  name                      = "${var.project}-dlq"
  message_retention_seconds = 1209600 # 14 days
}

locals {
  schedules = {
    morning = var.morning_cron
    evening = var.evening_cron
  }
}

resource "aws_scheduler_schedule" "agent" {
  for_each = local.schedules

  name                         = "${var.project}-${each.key}"
  schedule_expression          = each.value
  schedule_expression_timezone = var.timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_lambda_function.agent.arn
    role_arn = aws_iam_role.scheduler.arn
    input    = jsonencode({ agent = each.key })

    retry_policy {
      maximum_retry_attempts       = 2
      maximum_event_age_in_seconds = 3600
    }

    dead_letter_config {
      arn = aws_sqs_queue.dlq.arn
    }
  }
}

resource "aws_lambda_permission" "scheduler" {
  for_each = local.schedules

  statement_id  = "AllowScheduler${title(each.key)}"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.agent.function_name
  principal     = "scheduler.amazonaws.com"
  source_arn    = aws_scheduler_schedule.agent[each.key].arn
}
