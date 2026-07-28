// setup populates the AWS Secrets Manager secrets the agent needs:
//
//   - Google: runs the one-time OAuth authorization (browser consent via a
//     localhost loopback listener) and stores client credentials + refresh token.
//   - Telegram: stores the bot token and chat id.
//
// Credentials are read from a .env file in the working directory (or real
// environment variables); flags override both.
//
//	GOOGLE_CLIENT_ID=...        # Desktop app OAuth client
//	GOOGLE_CLIENT_SECRET=...
//	TELEGRAM_BOT_TOKEN=...
//	TELEGRAM_CHAT_ID=...
//
// Usage:
//
//	go run ./cmd/setup                 # push everything found in .env
//	go run ./cmd/setup -skip-google    # telegram only
//	go run ./cmd/setup -skip-telegram  # google only
//
// Each step is skipped with a notice when its credentials are absent.
// Secrets go straight to Secrets Manager; nothing is written to disk.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"golang.org/x/oauth2"
	googleoauth "golang.org/x/oauth2/google"

	"github.com/sumonmselim/mumu/internal/googleapi"
	"github.com/sumonmselim/mumu/internal/telegram"
	"github.com/sumonmselim/mumu/internal/vault"
)

func main() {
	envFile := flag.String("env-file", ".env", "path to .env file with credentials (missing file is fine)")
	clientID := flag.String("client-id", "", "Google OAuth client ID (overrides GOOGLE_CLIENT_ID)")
	clientSecret := flag.String("client-secret", "", "Google OAuth client secret (overrides GOOGLE_CLIENT_SECRET)")
	botToken := flag.String("bot-token", "", "Telegram bot token (overrides TELEGRAM_BOT_TOKEN)")
	chatID := flag.String("chat-id", "", "Telegram chat id (overrides TELEGRAM_CHAT_ID)")
	webhookURL := flag.String("webhook-url", "", "Lambda Function URL; when set, registers the Telegram chat webhook with a fresh secret token")
	googleSecretID := flag.String("google-secret-id", "personal-agent/google-oauth", "Secrets Manager secret for Google OAuth")
	telegramSecretID := flag.String("telegram-secret-id", "personal-agent/telegram", "Secrets Manager secret for Telegram")
	skipGoogle := flag.Bool("skip-google", false, "skip the Google OAuth step")
	skipTelegram := flag.Bool("skip-telegram", false, "skip the Telegram step")
	deleteWebhook := flag.Bool("delete-webhook", false, "delete the bot's Telegram webhook registration and exit")
	flag.Parse()

	if err := loadDotEnv(*envFile); err != nil {
		log.Fatalf("load %s: %v", *envFile, err)
	}
	fallback := func(flagVal, envKey string) string {
		if flagVal != "" {
			return flagVal
		}
		return os.Getenv(envKey)
	}
	gID := fallback(*clientID, "GOOGLE_CLIENT_ID")
	gSecret := fallback(*clientSecret, "GOOGLE_CLIENT_SECRET")
	tToken := fallback(*botToken, "TELEGRAM_BOT_TOKEN")
	tChat := fallback(*chatID, "TELEGRAM_CHAT_ID")

	ctx := context.Background()

	if *deleteWebhook {
		if tToken == "" {
			log.Fatal("delete-webhook: TELEGRAM_BOT_TOKEN not set")
		}
		if err := telegram.New(tToken, tChat).DeleteWebhook(ctx); err != nil {
			log.Fatalf("telegram: %v", err)
		}
		fmt.Println("Telegram webhook deleted.")
		return
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("aws config: %v", err)
	}
	sm := secretsmanager.NewFromConfig(awsCfg)

	ran := false
	if !*skipTelegram {
		switch {
		case tToken == "" || tChat == "":
			fmt.Println("Telegram: TELEGRAM_BOT_TOKEN / TELEGRAM_CHAT_ID not set — skipped.")
		default:
			creds := vault.Telegram{BotToken: tToken, ChatID: tChat}
			if *webhookURL != "" {
				secretBytes := make([]byte, 32)
				if _, err := rand.Read(secretBytes); err != nil {
					log.Fatalf("telegram webhook secret: %v", err)
				}
				creds.WebhookSecret = hex.EncodeToString(secretBytes)
			} else {
				fmt.Println("Telegram: no -webhook-url given — chat webhook not registered (any previous webhook secret is cleared).")
			}
			if err := putJSONSecret(ctx, sm, *telegramSecretID, creds); err != nil {
				log.Fatalf("telegram: %v", err)
			}
			fmt.Printf("Telegram credentials stored in secret %q.\n", *telegramSecretID)
			if *webhookURL != "" {
				if err := telegram.New(tToken, tChat).SetWebhook(ctx, *webhookURL, creds.WebhookSecret); err != nil {
					log.Fatalf("telegram: %v", err)
				}
				fmt.Printf("Telegram webhook registered: %s\n", *webhookURL)
			}
			ran = true
		}
	}

	if !*skipGoogle {
		switch {
		case gID == "" || gSecret == "":
			fmt.Println("Google: GOOGLE_CLIENT_ID / GOOGLE_CLIENT_SECRET not set — skipped.")
		default:
			if err := googleFlow(ctx, sm, gID, gSecret, *googleSecretID); err != nil {
				log.Fatalf("google: %v", err)
			}
			ran = true
		}
	}

	if !ran {
		log.Fatal("nothing to do: no credentials found in flags, environment, or .env")
	}
}

// loadDotEnv reads KEY=VALUE lines into the process environment. Real
// environment variables take precedence. A missing file is not an error.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if key == "" || os.Getenv(key) != "" {
			continue
		}
		if err := os.Setenv(key, val); err != nil {
			return err
		}
	}
	return sc.Err()
}

func putJSONSecret(ctx context.Context, sm *secretsmanager.Client, secretID string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	value := string(payload)
	if _, err := sm.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
		SecretId:     &secretID,
		SecretString: &value,
	}); err != nil {
		return fmt.Errorf("store secret %s: %w", secretID, err)
	}
	return nil
}

func googleFlow(ctx context.Context, sm *secretsmanager.Client, clientID, clientSecret, secretID string) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("loopback listener: %w", err)
	}
	defer ln.Close()

	conf := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     googleoauth.Endpoint,
		Scopes:       googleapi.Scopes,
		RedirectURL:  fmt.Sprintf("http://%s/callback", ln.Addr().String()),
	}

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return fmt.Errorf("state nonce: %w", err)
	}
	state := hex.EncodeToString(stateBytes)

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	srv := &http.Server{
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/callback" {
				http.NotFound(w, r)
				return
			}
			if r.URL.Query().Get("state") != state {
				http.Error(w, "state mismatch", http.StatusBadRequest)
				errCh <- fmt.Errorf("oauth state mismatch")
				return
			}
			code := r.URL.Query().Get("code")
			if code == "" {
				http.Error(w, "missing code", http.StatusBadRequest)
				errCh <- fmt.Errorf("oauth callback without code: %s", r.URL.Query().Get("error"))
				return
			}
			fmt.Fprintln(w, "Authorization complete — you can close this tab.")
			codeCh <- code
		}),
	}
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			errCh <- serveErr
		}
	}()
	defer srv.Shutdown(context.Background()) //nolint:errcheck // best-effort cleanup

	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
	fmt.Println("Open this URL in your browser and approve access:")
	fmt.Println()
	fmt.Println("  " + authURL)
	fmt.Println()

	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return err
	case <-time.After(5 * time.Minute):
		return fmt.Errorf("timed out waiting for authorization")
	}

	tok, err := conf.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("code exchange: %w", err)
	}
	if tok.RefreshToken == "" {
		return fmt.Errorf("no refresh token returned; remove prior consent at myaccount.google.com/permissions and retry")
	}

	if err := putJSONSecret(ctx, sm, secretID, vault.GoogleOAuth{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: tok.RefreshToken,
	}); err != nil {
		return err
	}
	fmt.Printf("Refresh token stored in Secrets Manager secret %q.\n", secretID)
	return nil
}
