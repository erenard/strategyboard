// Package mail replaces play.libs.Mailer and app/notifiers/Notifier.
//
// Play's Mailer derived the template name from the calling method (Notifier/welcome.txt,
// Notifier/sendPassword.txt) and rendered it with the locals of that call, then handed the body to
// javax.mail through org.apache.commons.mail. The two templates are short enough to be written here as
// format strings, and their text is pinned by test/NotifierTemplatesTest.java:
//
//	"Hey Bob, \n\nPlease confirm your registration by clicking on http://localhost/signup/abc-123\n\nThank !"
//	"Hey Moderator, \n\nHere is your new password aNewPassword\n\nThank !"
//
// Note the trailing space after the name and the absence of a trailing newline: the templates carry them,
// and these strings reproduce that byte for byte.
//
// conf/application.conf sets mail.smtp=mock, so Play used LegacyMockMailSystem, which logs the message
// and reports success without sending anything. Go has three transports behind one Sender: mock keeps the
// messages in memory (dev, staging, every gate), smtp talks to a host:port, and resend posts to the Resend
// Email API, which is what production uses because Resend offers no SMTP endpoint at all. mail.provider
// picks between them (website/config), and a config that only names mail.smtp keeps Play's behaviour.
package mail

import (
	"context"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"
)

// Message is one mail: the four addresses Play's Notifier set, and the rendered body.
type Message struct {
	From        string
	FromName    string
	ReplyTo     string
	ReplyToName string
	To          string
	ToName      string
	Subject     string
	Body        string

	// Tag names the mail in the provider's log: "welcome" or "password-reset". Only the Resend transport
	// reads it; SMTP has no place for it, and Mock keeps it so a suite can assert which action sent.
	Tag string
}

// Sender delivers a message. Send returns an error when the message cannot be delivered, which is what
// makes forum.Users.register() answer "Oops ... (the email cannot be sent)".
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// ~~~~~~~~~~~~ mock

// Mock keeps the messages in memory instead of sending them, which is what dev and the tests need.
// Play's mock system also logged the message; the log line is not reproduced.
type Mock struct {
	mu    sync.Mutex
	sent  []Message
	Sleep time.Duration // Play awaits the send Future; a mock resolves immediately.
}

func NewMock() *Mock { return &Mock{} }

func (m *Mock) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return nil
}

// Sent returns the messages kept so far, oldest first.
func (m *Mock) Sent() []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Message, len(m.sent))
	copy(out, m.sent)
	return out
}

// Reset empties the kept messages, the mock's reset().
func (m *Mock) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = nil
}

// ~~~~~~~~~~~~ smtp

// SMTP talks to a real server with net/smtp. Play used javax.mail through commons-mail; the transport is
// the same protocol, and only the plain text body matters here. It never issues STARTTLS, so credentials
// are only usable against a loopback host (net/smtp's PlainAuth refuses to send them over a cleartext
// connection to any other name) — an authenticated provider needs the resend provider instead.
type SMTP struct {
	Host     string
	Port     int
	User     string
	Password string
}

func (s SMTP) Send(ctx context.Context, msg Message) error {
	addr := fmt.Sprintf("%s:%d", s.Host, s.Port)
	var conn net.Conn
	var err error
	dialer := &net.Dialer{}
	conn, err = dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("mail: dial %s: %w", addr, err)
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return fmt.Errorf("mail: handshake: %w", err)
	}
	// The client is left after the message is handed over; a failed close is a
	// broken connection, which the caller learns from the next write.
	defer func() { _ = client.Close() }()

	if s.User != "" {
		if err := client.Auth(smtp.PlainAuth(s.User, s.User, s.Password, s.Host)); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}
	if err := client.Mail(msg.From); err != nil {
		return fmt.Errorf("mail: from: %w", err)
	}
	if err := client.Rcpt(msg.To); err != nil {
		return fmt.Errorf("mail: recipient: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("mail: data: %w", err)
	}
	if _, err := w.Write(headers(msg)); err != nil {
		return fmt.Errorf("mail: body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: close: %w", err)
	}
	return client.Quit()
}

// headers builds the RFC 822 head. The display names are the ones Notifier passed to InternetAddress.
func headers(m Message) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s <%s>\r\n", m.FromName, m.From)
	fmt.Fprintf(&b, "Reply-To: %s <%s>\r\n", m.ReplyToName, m.ReplyTo)
	fmt.Fprintf(&b, "To: %s <%s>\r\n", m.ToName, m.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", m.Subject)
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n\r\n")
	b.WriteString(m.Body)
	return []byte(b.String())
}

// ~~~~~~~~~~~~ the notifier

// Notifier is app/notifiers/Notifier. The addresses are Play's literals: root@strategyboard.net as the
// sender, "Strategy Board Notifier" as its name, "Do not reply" for the reply-to, and "New users notice"
// for the recipient's name.
type Notifier struct {
	Sender      Sender
	From        string
	FromName    string
	ReplyTo     string
	ReplyToName string
}

func New(sender Sender, from, fromName, replyTo, replyToName string) *Notifier {
	return &Notifier{Sender: sender, From: from, FromName: fromName, ReplyTo: replyTo, ReplyToName: replyToName}
}

// Welcome is Notifier.welcome(user): the confirmation mail. link is @@{forum.Users.confirmRegistration(uuid)},
// the absolute url of GET /signup/{uuid}, so it carries the host of the request that triggered the mail.
func (n *Notifier) Welcome(ctx context.Context, name, email, uuid, link string) error {
	return n.Sender.Send(ctx, Message{
		From:        n.From,
		FromName:    n.FromName,
		ReplyTo:     n.ReplyTo,
		ReplyToName: "Do not reply",
		To:          email,
		ToName:      "New users notice",
		Subject:     "Welcome " + name,
		Body:        fmt.Sprintf("Hey %s, \n\nPlease confirm your registration by clicking on %s\n\nThank !", name, link),
		Tag:         "welcome",
	})
}

// SendPassword is Notifier.sendPassword(user, password).
func (n *Notifier) SendPassword(ctx context.Context, name, email, password string) error {
	return n.Sender.Send(ctx, Message{
		From:        n.From,
		FromName:    n.FromName,
		ReplyTo:     n.ReplyTo,
		ReplyToName: "Do not reply",
		To:          email,
		ToName:      "New users notice",
		Subject:     "Reset password " + name,
		Body:        fmt.Sprintf("Hey %s, \n\nHere is your new password %s\n\nThank !", name, password),
		Tag:         "password-reset",
	})
}
