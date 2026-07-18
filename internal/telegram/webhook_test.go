package telegram

import "testing"

func TestParseUpdateAndChatCheck(t *testing.T) {
	t.Parallel()
	body := []byte(`{"update_id":42,"message":{"text":"find invoices","chat":{"id":123456789}}}`)
	u, err := ParseUpdate(body)
	if err != nil {
		t.Fatal(err)
	}
	if u.UpdateID != 42 || u.Message == nil || u.Message.Text != "find invoices" {
		t.Fatalf("unexpected update: %+v", u)
	}
	if !u.FromConfiguredChat("123456789") {
		t.Fatal("configured chat rejected")
	}
	if u.FromConfiguredChat("999") {
		t.Fatal("foreign chat accepted")
	}
}

func TestParseUpdateNoMessage(t *testing.T) {
	t.Parallel()
	u, err := ParseUpdate([]byte(`{"update_id":7}`))
	if err != nil {
		t.Fatal(err)
	}
	if u.FromConfiguredChat("123") {
		t.Fatal("update without message accepted")
	}
	if _, err := ParseUpdate([]byte(`not json`)); err == nil {
		t.Fatal("garbage accepted")
	}
}
