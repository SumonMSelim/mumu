variable "region" {
  description = "AWS region. Nova Pro is directly invokable in us-east-1; EU regions need the eu. inference profile via bedrock_model_id."
  type        = string
  default     = "us-east-1"
}

variable "project" {
  description = "Name prefix for all resources"
  type        = string
  default     = "personal-agent"
}

variable "bedrock_model_id" {
  description = "Primary Bedrock model"
  type        = string
  default     = "amazon.nova-pro-v1:0"
}

variable "bedrock_fallback_model_id" {
  description = "Fallback Bedrock model"
  type        = string
  default     = "amazon.nova-lite-v1:0"
}

variable "timezone" {
  description = "IANA timezone for schedules and summaries"
  type        = string
  default     = "Europe/Amsterdam"
}

variable "morning_cron" {
  description = "EventBridge Scheduler cron for the morning agent (in var.timezone)"
  type        = string
  default     = "cron(0 7 * * ? *)"
}

variable "evening_cron" {
  description = "EventBridge Scheduler cron for the evening agent (in var.timezone)"
  type        = string
  default     = "cron(0 22 * * ? *)"
}

variable "tags" {
  description = "Tags applied to every resource"
  type        = map(string)
  default = {
    env     = "prod"
    team    = "personal"
    service = "personal-agent"
    owner   = "sumon"
  }
}
