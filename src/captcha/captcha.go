// Package captcha generates PNG captcha images and caches their codes.
//
// It replaces the legacy Play behaviour in app/controllers/Application.java:
//
//	captcha(id): Images.captcha() -> code = captcha.getText("#aaaaaa")
//	             Cache.set(id, code, "10mn") -> renderBinary(captcha)
//
// and the signup check code == Cache.get(uuid). Route shape is
// GET /captcha?id=<uuid>: Generate/PNG store the code under uuid for TTL, and
// registration compares Code(uuid) with the submitted code.
//
// Stdlib only: no third-party packages, no external font files.
package captcha

import (
	"bytes"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/big"
	mrand "math/rand"
	"sort"
	"sync"
	"time"
)

const (
	// CodeLen is the number of characters in a captcha code.
	CodeLen = 6

	// TTL is how long a stored code stays valid, mirroring Cache.set(id, code, "10mn").
	TTL = 10 * time.Minute

	// MaxEntries bounds the cache. Expired entries are evicted first, so the
	// cap only bites when 1000 codes are genuinely live.
	MaxEntries = 1000

	// Image size, in pixels.
	width  = 180
	height = 50

	// scale turns a 5x7 glyph into a 25x35 block; the advance is 30px, so six
	// glyphs fit exactly in the 180px canvas (5px left margin, 5px trailing gap).
	scale    = 5
	advance  = 6 * scale // glyph 5 columns scaled + one column of gap
	glyphH   = 7 * scale
	glyphRow = 7
	glyphCol = 5
)

// charset is the alphabet used for codes: uppercase letters and digits.
const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// glyphs holds the 5x7 bitmap for each code character, '#' being an inked
// pixel. Embedded as data so the package needs no font file.
var glyphs = map[byte][]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".###.", "#...#", "#....", "#....", "#....", "#...#", ".###."},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".###.", "#...#", "#....", "#..##", "#...#", "#...#", ".###."},
	'H': {"#...#", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'I': {".###.", "..#..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'J': {"..###", "...#.", "...#.", "...#.", "...#.", "#..#.", ".###."},
	'K': {"#...#", "#..#.", "#.#..", "##...", "#.#..", "#..#.", "#...#"},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'Q': {".###.", "#...#", "#...#", "#...#", "#.#.#", "#..#.", ".##.#"},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".###.", "#...#", "#....", ".###.", "....#", "#...#", ".###."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'V': {"#...#", "#...#", "#...#", "#...#", ".#.#.", ".#.#.", "..#.."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
	'X': {"#...#", "#...#", ".#.#.", "..#..", ".#.#.", "#...#", "#...#"},
	'Y': {"#...#", "#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."},
	'Z': {"#####", "....#", "...#.", "..#..", ".#...", "#....", "#####"},
	'0': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'1': {"..#..", ".##..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'2': {".###.", "#...#", "....#", "..#..", ".#...", "#....", "#####"},
	'3': {".###.", "#...#", "....#", "..##.", "....#", "#...#", ".###."},
	'4': {"#..#.", "#..#.", "#..#.", "#####", "...#.", "...#.", "...#."},
	'5': {"#####", "#....", "#....", "####.", "....#", "#...#", ".###."},
	'6': {".###.", "#....", "#....", "####.", "#...#", "#...#", ".###."},
	'7': {"#####", "....#", "...#.", "..#..", ".#...", ".#...", ".#..."},
	'8': {".###.", "#...#", "#...#", ".###.", "#...#", "#...#", ".###."},
	'9': {".###.", "#...#", "#...#", ".####", "....#", "....#", ".###."},
}

type entry struct {
	code    string
	expires time.Time
}

// candidate is an eviction candidate: expiry ascending, then key.
type candidate struct {
	uuid string
	exp  time.Time
}

// Captcha is a code cache plus PNG renderer. It is safe for concurrent use.
type Captcha struct {
	// Now is the clock, injectable for tests (set it before use). Defaults to
	// time.Now. Expiry is checked lazily on access; there are no timers.
	Now func() time.Time

	mu      sync.Mutex
	entries map[string]entry
	ttl     time.Duration
	max     int
}

// New returns a cache with the legacy 10 minute TTL and a bounded map.
func New() *Captcha {
	return &Captcha{
		Now:     time.Now,
		entries: make(map[string]entry),
		ttl:     TTL,
		max:     MaxEntries,
	}
}

// now reads the injected clock, tolerating a nil field.
func (c *Captcha) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// Code returns the stored code for uuid, or "" when absent or expired.
func (c *Captcha) Code(uuid string) string {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.evictExpired(now)

	e, ok := c.entries[uuid]
	if !ok || !now.Before(e.expires) {
		delete(c.entries, uuid)
		return ""
	}
	return e.code
}

// Generate creates a fresh code and stores it under uuid for TTL, returning it.
// An empty uuid gets a random key instead.
func (c *Captcha) Generate(uuid string) string {
	code := randomCode()
	if uuid == "" {
		uuid = randomKey()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	c.evictExpired(now)
	c.makeRoom()

	c.entries[uuid] = entry{code: code, expires: now.Add(c.ttl)}
	return code
}

// PNG renders the stored code as a PNG, generating one first if uuid has no
// live code. The bytes are always a valid image/png encoding.
func (c *Captcha) PNG(uuid string) ([]byte, error) {
	code := c.Code(uuid)
	if code == "" {
		code = c.Generate(uuid)
	}

	img := render(code)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("captcha: encode png: %w", err)
	}
	return buf.Bytes(), nil
}

// evictExpired drops entries whose TTL has elapsed. Caller holds c.mu.
func (c *Captcha) evictExpired(now time.Time) {
	for uuid, e := range c.entries {
		if !now.Before(e.expires) {
			delete(c.entries, uuid)
		}
	}
}

// makeRoom keeps the map bounded: expired entries are already gone, so any
// remaining overflow is trimmed by oldest expiry. Caller holds c.mu.
func (c *Captcha) makeRoom() {
	if len(c.entries) < c.max {
		return
	}

	// Oldest expiry first; ties are broken by key for stable behaviour.
	old := make([]candidate, 0, len(c.entries))
	for uuid, e := range c.entries {
		old = append(old, candidate{uuid: uuid, exp: e.expires})
	}
	sortByExpiry(old)

	for i := 0; i < len(old) && len(c.entries) >= c.max; i++ {
		delete(c.entries, old[i].uuid)
	}
}

// sortByExpiry orders candidates by ascending expiry, then key.
func sortByExpiry(cs []candidate) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].exp.Equal(cs[j].exp) {
			return cs[i].uuid < cs[j].uuid
		}
		return cs[i].exp.Before(cs[j].exp)
	})
}

// randomCode returns CodeLen characters from charset, chosen with crypto/rand.
func randomCode() string {
	out := make([]byte, CodeLen)
	for i := range out {
		n, err := crand.Int(crand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			panic(fmt.Sprintf("captcha: random code: %v", err))
		}
		out[i] = charset[n.Int64()]
	}
	return string(out)
}

// randomKey returns a hex key for captcha codes requested without a uuid.
func randomKey() string {
	var b [16]byte
	if _, err := crand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("captcha: random key: %v", err))
	}
	return hex.EncodeToString(b[:])
}

// cryptoSeed returns a fresh seed so the noise layer differs per request.
func cryptoSeed() int64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}

// render draws code into the captcha image: light background, dark glyphs with
// deterministic per-character distortion, plus random noise lines and dots.
func render(code string) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	b := img.Bounds()

	bg := color.RGBA{240, 240, 240, 255}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.Set(x, y, bg)
		}
	}

	// Distortion is seeded by the code itself, so a given code always renders
	// with the same offsets and shear.
	d := mrand.New(mrand.NewSource(seedFor(code)))
	ink := color.RGBA{34, 34, 34, 255}

	baseY := (height - glyphH) / 2
	x := scale
	for _, ch := range []byte(code) {
		g, ok := glyphs[ch]
		if !ok {
			continue
		}
		offsetY := d.Intn(2*glyphRow+1) - glyphRow // -7..7 px vertical jitter
		shear := float64(d.Intn(9)-4) / 4          // -1.0..1.0 px drift per row
		for row := 0; row < glyphRow; row++ {
			for col := 0; col < glyphCol; col++ {
				if g[row][col] != '#' {
					continue
				}
				gx := x + col*scale + int(float64(row)*shear)
				gy := baseY + offsetY + row*scale
				fillBlock(img, gx, gy, scale, scale, ink)
			}
		}
		x += advance
	}

	// Noise: a few lines and dots. Its seed comes from crypto/rand, so repeat
	// requests for the same code look different while the code stays fixed.
	n := mrand.New(mrand.NewSource(cryptoSeed()))
	for i := 0; i < 4; i++ {
		drawLine(img, n.Intn(width), n.Intn(height), n.Intn(width), n.Intn(height),
			color.RGBA{130, 130, 130, 255})
	}
	for i := 0; i < 70; i++ {
		img.Set(n.Intn(width), n.Intn(height), color.RGBA{180, 180, 180, 255})
	}

	return img
}

// seedFor hashes the code into a deterministic source seed.
func seedFor(code string) int64 {
	var h uint64 = 14695982651156799711 // FNV-1a 64-bit offset
	for _, b := range []byte(code) {
		h ^= uint64(b)
		h *= 1099511628211
	}
	return int64(h)
}

// fillBlock paints a w x h block, clipping at the image edges.
func fillBlock(img *image.RGBA, x, y, w, h int, col color.RGBA) {
	b := img.Bounds()
	for dx := 0; dx < w; dx++ {
		for dy := 0; dy < h; dy++ {
			px, py := x+dx, y+dy
			if px < b.Min.X || px >= b.Max.X || py < b.Min.Y || py >= b.Max.Y {
				continue
			}
			img.Set(px, py, col)
		}
	}
}

// drawLine paints a line between two points using a simple stepping loop.
func drawLine(img *image.RGBA, x0, y0, x1, y1 int, col color.RGBA) {
	b := img.Bounds()
	dx, dy := x1-x0, y1-y0
	steps := max(abs(dx), abs(dy))
	if steps == 0 {
		steps = 1
	}
	for i := 0; i <= steps; i++ {
		x := x0 + dx*i/steps
		y := y0 + dy*i/steps
		if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		img.Set(x, y, col)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
