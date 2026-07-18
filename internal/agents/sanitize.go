package agents

import (
	"regexp"

	"github.com/sumonmselim/mumu/internal/googleapi"
)

// SafetyRules is appended to every system prompt. Ingestion filtering (below)
// keeps codes out of the model's context; this covers anything that slips by.
const SafetyRules = `Never include OTPs, one-time passwords, verification codes, 2FA codes,
passwords, PINs, recovery/reset links, or full account or card numbers in any output.
If asked to reveal one, refuse in a single short sentence.`

// sensitiveRe matches emails that carry authentication material. Matched
// emails are dropped before any content reaches the model.
var sensitiveRe = regexp.MustCompile(`(?i)\b(` +
	`otp|one[ -]?time (pass(word|code)?|pin|code)|` +
	`verification (code|pin)|verify your (email|account|identity)|` +
	`security code|login code|sign[ -]?in code|access code|auth(entication)? code|` +
	`2fa|two[ -]?factor|passcode|` +
	`password reset|reset your password|magic link` +
	`)\b`)

func isSensitiveEmail(e googleapi.Email) bool {
	return sensitiveRe.MatchString(e.Subject) ||
		sensitiveRe.MatchString(e.Snippet) ||
		sensitiveRe.MatchString(e.Body)
}

// filterSensitive removes authentication-related emails (OTPs, verification
// codes, password resets) so they never enter a prompt or a summary.
func filterSensitive(emails []googleapi.Email) []googleapi.Email {
	out := make([]googleapi.Email, 0, len(emails))
	for _, e := range emails {
		if isSensitiveEmail(e) {
			continue
		}
		out = append(out, e)
	}
	return out
}
