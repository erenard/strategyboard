package captcha

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"
)

// clock is the injected time source: tests move it instead of waiting.
type clock struct {
	t time.Time
}

func (cl *clock) Now() time.Time { return cl.t }

func (cl *clock) advance(d time.Duration) { cl.t = cl.t.Add(d) }

func newTestCaptcha(t *testing.T) (*Captcha, *clock) {
	t.Helper()
	cl := &clock{t: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}
	c := New()
	c.Now = cl.Now
	return c, cl
}

func TestCodeRoundTrip(t *testing.T) {
	c, _ := newTestCaptcha(t)

	code := c.Generate("uuid-1")
	if len(code) != CodeLen {
		t.Fatalf("Generate returned %q, want %d characters", code, CodeLen)
	}
	for _, ch := range code {
		if !strings.ContainsRune(charset, ch) {
			t.Fatalf("code %q contains %q, outside the letter/digit charset", code, ch)
		}
	}

	if got := c.Code("uuid-1"); got != code {
		t.Fatalf("Code(uuid-1) = %q, want %q", got, code)
	}
	if got := c.Code("uuid-2"); got != "" {
		t.Fatalf("Code for an unknown uuid = %q, want \"\"", got)
	}
}

func TestCodeExpiresAfterTTL(t *testing.T) {
	c, cl := newTestCaptcha(t)

	code := c.Generate("uuid-1")
	cl.advance(TTL - time.Nanosecond)
	if got := c.Code("uuid-1"); got != code {
		t.Fatalf("Code just before the TTL = %q, want %q", got, code)
	}

	cl.advance(time.Nanosecond) // now exactly at the expiry instant
	if got := c.Code("uuid-1"); got != "" {
		t.Fatalf("Code at the TTL = %q, want \"\" once expired", got)
	}
	if len(c.entries) != 0 {
		t.Fatalf("expired entry was not evicted: %d entries left", len(c.entries))
	}

	// A code issued after expiry is valid again, independent of the old one.
	fresh := c.Generate("uuid-1")
	if fresh == "" {
		t.Fatal("Generate after expiry returned an empty code")
	}
	if got := c.Code("uuid-1"); got != fresh {
		t.Fatalf("Code(uuid-1) = %q, want the freshly generated %q", got, fresh)
	}
}

func TestMapIsBounded(t *testing.T) {
	c, _ := newTestCaptcha(t)

	over := MaxEntries + 50
	for i := 0; i < over; i++ {
		c.Generate(fmt.Sprintf("uuid-%d", i))
	}
	if len(c.entries) > MaxEntries {
		t.Fatalf("cache holds %d entries, want at most %d", len(c.entries), MaxEntries)
	}

	// The most recent entries survive; the first ones were trimmed.
	last := fmt.Sprintf("uuid-%d", over-1)
	if c.Code(last) == "" {
		t.Fatalf("Code(%s) = \"\", want the newest entry to survive eviction", last)
	}
	if c.Code("uuid-0") != "" {
		t.Fatal("Code(uuid-0) is still live, want the oldest entries evicted")
	}
}

func TestExpiredEntriesFreeRoom(t *testing.T) {
	c, cl := newTestCaptcha(t)

	for i := 0; i < MaxEntries; i++ {
		c.Generate(fmt.Sprintf("uuid-%d", i))
	}
	if len(c.entries) != MaxEntries {
		t.Fatalf("cache holds %d entries, want %d", len(c.entries), MaxEntries)
	}

	cl.advance(TTL + time.Second)
	code := c.Generate("fresh")
	if len(c.entries) != 1 {
		t.Fatalf("cache holds %d entries after expiry, want only the new one", len(c.entries))
	}
	if got := c.Code("fresh"); got != code {
		t.Fatalf("Code(fresh) = %q, want %q", got, code)
	}
}

func TestPNGDecodesAtExpectedSize(t *testing.T) {
	c, _ := newTestCaptcha(t)

	data, err := c.PNG("uuid-1")
	if err != nil {
		t.Fatalf("PNG: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("PNG returned no bytes")
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	b := img.Bounds()
	if b.Min.X != 0 || b.Min.Y != 0 {
		t.Fatalf("image origin = %v, want (0,0)", b.Min)
	}
	if b.Dx() != width || b.Dy() != height {
		t.Fatalf("image size = %dx%d, want %dx%d", b.Dx(), b.Dy(), width, height)
	}
}

func TestPNGGeneratesWhenAbsent(t *testing.T) {
	c, _ := newTestCaptcha(t)

	if got := c.Code("uuid-1"); got != "" {
		t.Fatalf("Code before any request = %q, want \"\"", got)
	}
	if _, err := c.PNG("uuid-1"); err != nil {
		t.Fatalf("PNG: %v", err)
	}
	code := c.Code("uuid-1")
	if code == "" {
		t.Fatal("PNG did not store a code for the uuid")
	}
	if len(code) != CodeLen {
		t.Fatalf("stored code %q, want %d characters", code, CodeLen)
	}
}

func TestPNGKeepsTheSameCodeForOneUUID(t *testing.T) {
	c, _ := newTestCaptcha(t)

	if _, err := c.PNG("uuid-1"); err != nil {
		t.Fatalf("first PNG: %v", err)
	}
	first := c.Code("uuid-1")
	if _, err := c.PNG("uuid-1"); err != nil {
		t.Fatalf("second PNG: %v", err)
	}
	second := c.Code("uuid-1")

	if first != second {
		t.Fatalf("code changed between two PNG requests: %q then %q", first, second)
	}
}

func TestGenerateWithoutUUIDUsesRandomKey(t *testing.T) {
	c, _ := newTestCaptcha(t)

	code := c.Generate("")
	if code == "" {
		t.Fatal("Generate(\"\") returned an empty code")
	}
	if len(code) != CodeLen {
		t.Fatalf("Generate(\"\") = %q, want %d characters", code, CodeLen)
	}
	if len(c.entries) != 1 {
		t.Fatalf("cache holds %d entries, want the code stored under a random key", len(c.entries))
	}
	// The random key is not the empty uuid, so Code("") stays a miss.
	if got := c.Code(""); got != "" {
		t.Fatalf("Code(\"\") = %q, want \"\"", got)
	}

	// Two uuid-less requests get distinct keys, so both codes stay retrievable.
	c.Generate("")
	if len(c.entries) != 2 {
		t.Fatalf("cache holds %d entries after a second uuid-less request, want 2", len(c.entries))
	}
}

func TestConcurrentUse(t *testing.T) {
	c, _ := newTestCaptcha(t)

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			uuid := fmt.Sprintf("uuid-%d", i%8)
			c.Generate(uuid)
			c.Code(uuid)
			if _, err := c.PNG(uuid); err != nil {
				t.Errorf("PNG(%s): %v", uuid, err)
			}
		}(i)
	}
	wg.Wait()

	if len(c.entries) > MaxEntries {
		t.Fatalf("cache holds %d entries, want at most %d", len(c.entries), MaxEntries)
	}
	for i := 0; i < 8; i++ {
		uuid := fmt.Sprintf("uuid-%d", i)
		if c.Code(uuid) == "" {
			t.Fatalf("Code(%s) = \"\", want a live code after concurrent use", uuid)
		}
	}
}
