// The Resend transport: the request the API endpoint must receive, and the three ways a send can fail.
//
// The notifier bodies themselves are pinned by website/test/suites/notifierpages_test.go against mail.Mock; what
// is pinned here is the wire form: the Bearer credential, the field mapping of Message, the Idempotency-Key
// that keeps a retry from becoming a second mail, and the error an app action turns into its
// "Oops ... (the email cannot be sent)" flash.
package mail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// welcomeMessage is Notifier.Welcome's Message as main.go wires the addresses: the sender is the notifier's
// own name and address, the recipient is the new user, and the reply-to is the same address with Play's
// "Do not reply" name.
func welcomeMessage() Message {
	return Message{
		From:        "noreply@account.strategyboard.net",
		FromName:    "Strategy Board Notifier",
		ReplyTo:     "noreply@account.strategyboard.net",
		ReplyToName: "Do not reply",
		To:          "bob@domain.com",
		ToName:      "New users notice",
		Subject:     "Welcome Bob",
		Body:        "Hey Bob, \n\nPlease confirm your registration by clicking on http://localhost/signup/abc-123\n\nThank !",
		Tag:         "welcome",
	}
}

// captureServer answers 200 with an id and keeps what it received: the decoded body of the last request,
// its headers, and every Idempotency-Key in arrival order.
func captureServer(t *testing.T) (*httptest.Server, func() *resendRequest, func(string) string, func() []string) {
	t.Helper()
	var last *resendRequest
	var lastHeader http.Header
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("reading the request: %v", err)
		}
		var body resendRequest
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatalf("decoding the request: %v", err)
		}
		last, lastHeader = &body, r.Header
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"}`))
	}))
	t.Cleanup(server.Close)
	return server, func() *resendRequest { return last }, func(name string) string { return lastHeader.Get(name) }, func() []string { return keys }
}

func TestResendCarriesTheCredentialAndTheMappedFields(t *testing.T) {
	server, body, _, _ := captureServer(t)
	transport := Resend{APIKey: "re_test_key", URL: server.URL, Client: server.Client()}

	if err := transport.Send(context.Background(), welcomeMessage()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	got := body()
	if got == nil {
		t.Fatal("the endpoint never received a request")
	}
	if got.From != "Strategy Board Notifier <noreply@account.strategyboard.net>" {
		t.Errorf("from: got %q, expected the Name <email> form", got.From)
	}
	if len(got.To) != 1 || got.To[0] != "bob@domain.com" {
		t.Errorf("to: got %v", got.To)
	}
	if got.Subject != "Welcome Bob" {
		t.Errorf("subject: got %q", got.Subject)
	}
	// The body is byte-for-byte the notifier's string, trailing space and no final newline included.
	if got.Text != "Hey Bob, \n\nPlease confirm your registration by clicking on http://localhost/signup/abc-123\n\nThank !" {
		t.Errorf("text: got %q", got.Text)
	}
	if got.ReplyTo != "noreply@account.strategyboard.net" {
		t.Errorf("reply_to: got %q", got.ReplyTo)
	}
	if len(got.Tags) != 1 || got.Tags[0].Name != "kind" || got.Tags[0].Value != "welcome" {
		t.Errorf("tags: got %v", got.Tags)
	}
}

func TestResendSendsTheBearerCredentialAndOneIdempotencyKeyPerRequest(t *testing.T) {
	server, _, headerOf, keys := captureServer(t)
	transport := Resend{APIKey: "re_test_key", URL: server.URL, Client: server.Client()}

	if err := transport.Send(context.Background(), welcomeMessage()); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	if err := transport.Send(context.Background(), welcomeMessage()); err != nil {
		t.Fatalf("second Send: %v", err)
	}

	if got := headerOf("Authorization"); got != "Bearer re_test_key" {
		t.Errorf("authorization: got %q", got)
	}
	if got := headerOf("Content-Type"); got != "application/json" {
		t.Errorf("content-type: got %q", got)
	}
	sent := keys()
	if len(sent) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(sent))
	}
	for _, key := range sent {
		// Resend needs one key per request and caps it at 256 characters.
		if key == "" || len(key) > 256 {
			t.Errorf("idempotency-key: got %q", key)
		}
	}
	// Two sends of the same mail must not share a key: they are two requests, and a shared key would make
	// Resend drop the second as a duplicate.
	if sent[0] == sent[1] {
		t.Errorf("both sends carried the same Idempotency-Key %q", sent[0])
	}
}

func TestResendReportsAFailedAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"statusCode":400,"message":"no verified domain"}`))
	}))
	t.Cleanup(server.Close)

	err := (Resend{APIKey: "re_test_key", URL: server.URL, Client: server.Client()}).Send(context.Background(), welcomeMessage())
	if err == nil {
		t.Fatal("a 400 must be an error, not a delivered mail")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Errorf("the status must be in the error: %v", err)
	}
	if !strings.Contains(err.Error(), "no verified domain") {
		t.Errorf("the provider's reason must be in the error: %v", err)
	}
}

func TestResendWithoutAKeySendsNothing(t *testing.T) {
	server, body, _, _ := captureServer(t)
	if err := (Resend{URL: server.URL, Client: server.Client()}).Send(context.Background(), welcomeMessage()); err == nil {
		t.Fatal("an api key is required")
	}
	if body() != nil {
		t.Error("a transport with no key must not reach the endpoint")
	}
}

func TestResendHonoursTheRequestContext(t *testing.T) {
	server, _, _, _ := captureServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (Resend{APIKey: "re_test_key", URL: server.URL, Client: server.Client()}).Send(ctx, welcomeMessage()); err == nil {
		t.Fatal("a cancelled request must not report a delivered mail")
	}
}

// A mail with no tag carries no tags field at all, so a Message built by a caller that names nothing stays
// minimal on the wire.
func TestResendOmitsTheFieldsANotifierDidNotSet(t *testing.T) {
	server, body, _, _ := captureServer(t)
	msg := welcomeMessage()
	msg.Tag = ""
	msg.ReplyTo = ""

	if err := (Resend{APIKey: "re_test_key", URL: server.URL, Client: server.Client()}).Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	raw, err := json.Marshal(body())
	if err != nil {
		t.Fatalf("re-encoding the captured body: %v", err)
	}
	if strings.Contains(string(raw), "tags") || strings.Contains(string(raw), "reply_to") {
		t.Errorf("an unset field must be absent from the body: %s", raw)
	}
}
