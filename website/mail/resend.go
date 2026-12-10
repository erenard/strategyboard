// The Resend Email API transport: POST https://api.resend.com/emails with the api key as a Bearer
// credential. Production uses it because Resend has no SMTP endpoint at all — there is no host:port to
// point mail.SMTP at, so the API call is the only way through.
//
// Message maps onto the request body field by field: From and FromName become the `Name <email>` form Resend
// documents, To becomes the recipient array, Subject and Body become subject and text, ReplyTo becomes
// reply_to. ReplyToName has no counterpart — reply_to carries an address only — so the display name is
// dropped here rather than smuggled into a custom header. Tag becomes a name/value tag, which is what makes
// the two notifications separable in Resend's log.
//
// Every send carries an Idempotency-Key header, so a retried request cannot become two mails: Resend expires
// a key after 24 hours and caps it at 256 characters, and a 32-character hex id satisfies both. Nothing is
// retried inside Send, because the caller's flash is the failure surface and one attempt keeps a signup POST
// bounded; the key is there for whoever retries above it.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	resendURL     = "https://api.resend.com/emails"
	resendTimeout = 5 * time.Second
	// A failed answer is quoted into the app log; only the beginning of it is useful.
	resendAnswerLimit = 4 << 10
	resendErrorLimit  = 200
)

// resendRequest is the body POST /emails accepts. omitempty keeps reply_to and tags out of a request that
// has nothing to say with them.
type resendRequest struct {
	From    string      `json:"from"`
	To      []string    `json:"to"`
	Subject string      `json:"subject"`
	Text    string      `json:"text"`
	ReplyTo string      `json:"reply_to,omitempty"`
	Tags    []resendTag `json:"tags,omitempty"`
}

type resendTag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Resend sends through the API. URL and Client exist so a test can point the transport at an httptest
// server; an empty one is the live endpoint with a 5s budget.
type Resend struct {
	APIKey string
	URL    string
	Client *http.Client
}

func (r Resend) Send(ctx context.Context, msg Message) error {
	if r.APIKey == "" {
		return fmt.Errorf("mail: resend: no api key (mail.api.key)")
	}
	url := r.URL
	if url == "" {
		url = resendURL
	}
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: resendTimeout}
	}

	var body = resendRequest{
		From:    resendAddress(msg.FromName, msg.From),
		To:      []string{msg.To},
		Subject: msg.Subject,
		Text:    msg.Body,
	}
	if msg.ReplyTo != "" {
		body.ReplyTo = msg.ReplyTo
	}
	if msg.Tag != "" {
		body.Tags = []resendTag{{Name: "kind", Value: msg.Tag}}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("mail: resend: encoding %s: %w", msg.Tag, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("mail: resend: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", idempotencyKey())

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("mail: resend: %w", err)
	}
	// The answer is read below; a failed close of an already read body is nothing
	// the caller can act on.
	defer func() { _ = resp.Body.Close() }()

	answer, err := io.ReadAll(io.LimitReader(resp.Body, resendAnswerLimit))
	if err != nil {
		return fmt.Errorf("mail: resend: reading the answer: %w", err)
	}
	// 200 carries {"id": "..."}; 201 is what some deployments answer, and both mean accepted.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("mail: resend: %s: %s", resp.Status, quoted(answer))
	}
	return nil
}

// resendAddress is Resend's `Name <email>` form. A notifier without a display name sends the bare address,
// which is what the SMTP headers did with an empty InternetAddress name.
func resendAddress(name, email string) string {
	if name == "" {
		return email
	}
	return name + " <" + email + ">"
}

// idempotencyKey is 16 random bytes as hex: unique per request, well under the 256-character cap.
func idempotencyKey() string {
	var raw = make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand cannot fail in practice, and a mail without an idempotency key is still a valid
		// request — worse than a duplicate mail would be refusing to send at all.
		return fmt.Sprintf("strategyboard-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}

// quoted is the answer an operator needs to read: Resend's message field when the body is JSON, the raw
// text otherwise, cut at resendErrorLimit.
func quoted(answer []byte) string {
	var parsed struct {
		Message any `json:"message"`
	}
	if err := json.Unmarshal(answer, &parsed); err == nil && parsed.Message != nil {
		if text, ok := parsed.Message.(string); ok {
			return truncate(text)
		}
		// A validation failure carries the messages as an array.
		marshalled, err := json.Marshal(parsed.Message)
		if err == nil {
			return truncate(string(marshalled))
		}
	}
	return truncate(string(answer))
}

func truncate(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > resendErrorLimit {
		return text[:resendErrorLimit] + "..."
	}
	if text == "" {
		return "(no answer)"
	}
	return text
}
