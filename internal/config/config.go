// Package config loads agent configuration from the Lambda environment.
package config

import (
	"fmt"
	"os"
)

type Config struct {
	TableName         string
	GoogleSecretARN   string
	TelegramSecretARN string
	ModelID           string
	FallbackModelID   string
	Timezone          string
}

func Load() (Config, error) {
	c := Config{
		TableName:         os.Getenv("TABLE_NAME"),
		GoogleSecretARN:   os.Getenv("GOOGLE_SECRET_ARN"),
		TelegramSecretARN: os.Getenv("TELEGRAM_SECRET_ARN"),
		ModelID:           os.Getenv("BEDROCK_MODEL_ID"),
		FallbackModelID:   os.Getenv("BEDROCK_FALLBACK_MODEL_ID"),
		Timezone:          os.Getenv("AGENT_TIMEZONE"),
	}
	if c.ModelID == "" {
		c.ModelID = "amazon.nova-pro-v1:0"
	}
	if c.FallbackModelID == "" {
		c.FallbackModelID = "amazon.nova-lite-v1:0"
	}
	if c.Timezone == "" {
		c.Timezone = "Europe/Amsterdam"
	}
	for name, v := range map[string]string{
		"TABLE_NAME":          c.TableName,
		"GOOGLE_SECRET_ARN":   c.GoogleSecretARN,
		"TELEGRAM_SECRET_ARN": c.TelegramSecretARN,
	} {
		if v == "" {
			return Config{}, fmt.Errorf("config: required env var %s is empty", name)
		}
	}
	return c, nil
}
