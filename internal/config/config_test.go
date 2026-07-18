package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	base := map[string]string{
		"TABLE_NAME":          "tbl",
		"GOOGLE_SECRET_ARN":   "arn:g",
		"TELEGRAM_SECRET_ARN": "arn:t",
	}
	tests := []struct {
		name    string
		unset   string
		extra   map[string]string
		wantErr string
		check   func(t *testing.T, c Config)
	}{
		{
			name: "defaults applied",
			check: func(t *testing.T, c Config) {
				if c.ModelID != "amazon.nova-pro-v1:0" {
					t.Errorf("ModelID = %q", c.ModelID)
				}
				if c.FallbackModelID != "amazon.nova-lite-v1:0" {
					t.Errorf("FallbackModelID = %q", c.FallbackModelID)
				}
				if c.Timezone != "Europe/Amsterdam" {
					t.Errorf("Timezone = %q", c.Timezone)
				}
			},
		},
		{
			name:  "overrides win",
			extra: map[string]string{"BEDROCK_MODEL_ID": "amazon.nova-lite-v1:0", "AGENT_TIMEZONE": "UTC"},
			check: func(t *testing.T, c Config) {
				if c.ModelID != "amazon.nova-lite-v1:0" || c.Timezone != "UTC" {
					t.Errorf("got %+v", c)
				}
			},
		},
		{name: "missing table", unset: "TABLE_NAME", wantErr: "TABLE_NAME"},
		{name: "missing google arn", unset: "GOOGLE_SECRET_ARN", wantErr: "GOOGLE_SECRET_ARN"},
		{name: "missing telegram arn", unset: "TELEGRAM_SECRET_ARN", wantErr: "TELEGRAM_SECRET_ARN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range base {
				if k == tt.unset {
					continue
				}
				t.Setenv(k, v)
			}
			for k, v := range tt.extra {
				t.Setenv(k, v)
			}
			c, err := Load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want mention of %s", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, c)
		})
	}
}
