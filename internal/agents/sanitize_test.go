package agents

import (
	"testing"

	"github.com/sumonmselim/mumu/internal/googleapi"
)

func TestFilterSensitive(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		mail googleapi.Email
		keep bool
	}{
		{"otp subject", googleapi.Email{Subject: "Your OTP is inside"}, false},
		{"verification code snippet", googleapi.Email{Subject: "ING", Snippet: "Your verification code is 482913"}, false},
		{"2fa body", googleapi.Email{Subject: "Sign-in", Body: "your 2FA code: 123456"}, false},
		{"password reset", googleapi.Email{Subject: "Reset your password"}, false},
		{"one-time passcode", googleapi.Email{Subject: "Here is your one-time passcode"}, false},
		{"magic link", googleapi.Email{Snippet: "Click this magic link to sign in"}, false},
		{"invoice kept", googleapi.Email{Subject: "Invoice #4821 from Mollie", Snippet: "Total €209.90"}, true},
		{"newsletter kept", googleapi.Email{Subject: "Weekly digest", Snippet: "top stories"}, true},
		{"otp inside word not matched", googleapi.Email{Subject: "Photograph options"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := filterSensitive([]googleapi.Email{tc.mail})
			if kept := len(got) == 1; kept != tc.keep {
				t.Fatalf("keep = %v, want %v (subject %q)", kept, tc.keep, tc.mail.Subject)
			}
		})
	}
}
