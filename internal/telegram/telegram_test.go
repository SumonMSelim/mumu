package telegram

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSend(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		text       string
		wantErr    bool
		wantCalls  int
		wantPlains int // calls without parse_mode (fallback path)
	}{
		{
			name: "success first try",
			handler: func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"ok":true}`)
			},
			text:      "hello *world*",
			wantCalls: 1,
		},
		{
			name: "markdown rejected, plain fallback succeeds",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				if r.Form.Get("parse_mode") == "Markdown" {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"ok":false,"description":"can't parse entities"}`)
					return
				}
				fmt.Fprint(w, `{"ok":true}`)
			},
			text:       "broken *markdown",
			wantCalls:  2,
			wantPlains: 1,
		},
		{
			name: "hard failure",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"ok":false,"description":"unauthorized"}`)
			},
			text:    "x",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var calls, plains int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if err := r.ParseForm(); err == nil && r.Form.Get("parse_mode") == "" {
					plains++
				}
				tt.handler(w, r)
			}))
			defer srv.Close()

			c := NewWithBaseURL("tok", "42", srv.URL)
			err := c.Send(context.Background(), tt.text)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Send() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantCalls != 0 && calls != tt.wantCalls {
				t.Fatalf("calls = %d, want %d", calls, tt.wantCalls)
			}
			if plains != tt.wantPlains {
				t.Fatalf("plain calls = %d, want %d", plains, tt.wantPlains)
			}
		})
	}
}

func TestSendTruncates(t *testing.T) {
	t.Parallel()
	var gotLen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		gotLen = len(r.Form.Get("text"))
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()

	c := NewWithBaseURL("tok", "42", srv.URL)
	if err := c.Send(context.Background(), strings.Repeat("a", 5000)); err != nil {
		t.Fatal(err)
	}
	if gotLen > 4096 {
		t.Fatalf("sent %d chars, above Telegram's 4096 limit", gotLen)
	}
}

func TestEscape(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{"a_b", `a\_b`},
		{"a*b*c", `a\*b\*c`},
		{"`code`", "\\`code\\`"},
		{"[link", `\[link`},
	}
	for _, tt := range tests {
		if got := Escape(tt.in); got != tt.want {
			t.Errorf("Escape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
