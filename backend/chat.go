package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	chatTTL       = "48 hours" // Postgres interval
	chatKeep      = 50
	maxTextRunes  = 200
	reportsToHide = 3
	// shortcut: device age stands in for "1 verified trip" until trip detection exists (step 3).
	minAgeForText = time.Hour
)

// Chips are the one-tap messages; clients translate the keys.
var chips = map[string]bool{"left": true, "crowded": true, "not_came": true, "where": true, "seats": true}

// ---- anonymous device tokens: "<id>.<issuedUnix>.<hmac>", verified without a DB lookup ----

type tokens struct{ secret []byte }

func (t tokens) sign(p string) string {
	m := hmac.New(sha256.New, t.secret)
	m.Write([]byte(p))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (t tokens) issue(now time.Time) string {
	id := make([]byte, 16)
	rand.Read(id)
	p := base64.RawURLEncoding.EncodeToString(id) + "." + strconv.FormatInt(now.Unix(), 10)
	return p + "." + t.sign(p)
}

// verify returns sha256(device id) (never store the raw id) and when the token was issued.
func (t tokens) verify(tok string) (string, time.Time, bool) {
	i := strings.LastIndexByte(tok, '.')
	if i < 0 || !hmac.Equal([]byte(tok[i+1:]), []byte(t.sign(tok[:i]))) {
		return "", time.Time{}, false
	}
	id, ts, ok := strings.Cut(tok[:i], ".")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if !ok || err != nil {
		return "", time.Time{}, false
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:]), time.Unix(sec, 0), true
}

// ---- rate limiting ----

// shortcut: in-memory, resets on restart and assumes one API process; move to Redis when running more than one.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (l *limiter) allow(key string, n int, per time.Duration, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < per {
			kept = append(kept, t)
		}
	}
	if len(kept) >= n {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

func (l *limiter) sweep(olderThan time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, ts := range l.hits {
		if len(ts) == 0 || ts[len(ts)-1].Before(olderThan) {
			delete(l.hits, k)
		}
	}
}

// ---- message filter ----

//go:embed blocklist.txt
var blocklistTxt string

var (
	blocklist = func() map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.Fields(blocklistTxt) {
			if !strings.HasPrefix(w, "#") {
				m[strings.ToLower(w)] = true
			}
		}
		return m
	}()
	reLink   = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]+\.(com|in|net|org|co|ly|me|io|xyz|app|link|info|biz)\b)`)
	reHandle = regexp.MustCompile(`(^|\s)@\w`)
)

// phoneLike: 7+ digits in a row, allowing the separators people use to dodge filters.
func phoneLike(s string) bool {
	run := 0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			if run++; run >= 7 {
				return true
			}
		case strings.ContainsRune(" -.+()", r):
		default:
			run = 0
		}
	}
	return false
}

// checkText returns a reason code the app can show, or "" if the text is allowed.
func checkText(s string) string {
	switch {
	case s == "":
		return "empty"
	case utf8.RuneCountInString(s) > maxTextRunes:
		return "too_long"
	case reLink.MatchString(s):
		return "no_links"
	case phoneLike(s):
		return "no_phone_numbers"
	case reHandle.MatchString(s):
		return "no_handles"
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
		if blocklist[w] {
			return "language"
		}
	}
	return ""
}

// handleFor gives a device a "Rider 1234" name that changes every day.
func handleFor(deviceHash string, day time.Time) string {
	h := sha256.Sum256([]byte(deviceHash + day.UTC().Format("2006-01-02")))
	return fmt.Sprintf("Rider %04d", binary.BigEndian.Uint32(h[:4])%10000)
}

var reRouteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ---- HTTP ----

type chat struct {
	db       *pgxpool.Pool
	tok      tokens
	lim      *limiter
	dir      string
	ipHeader string // e.g. CF-Connecting-IP; only set when behind that proxy, or clients can spoof it
}

func newChat(db *pgxpool.Pool, dir string) *chat {
	secret := os.Getenv("TOKEN_SECRET")
	if secret == "" {
		b := make([]byte, 32)
		rand.Read(b)
		secret = string(b)
		log.Print("WARNING: TOKEN_SECRET not set; device tokens stop working on restart")
	}
	return &chat{db: db, tok: tokens{[]byte(secret)}, lim: &limiter{hits: map[string][]time.Time{}}, dir: dir,
		ipHeader: os.Getenv("CLIENT_IP_HEADER")}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, reason string) {
	writeJSON(w, code, map[string]string{"error": reason})
}

func (c *chat) clientIP(r *http.Request) string {
	if c.ipHeader != "" {
		if v := r.Header.Get(c.ipHeader); v != "" {
			return v
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (c *chat) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/device", c.newDevice)
	mux.HandleFunc("GET /v1/chat/{file}", c.read)
	mux.HandleFunc("POST /v1/chat/{route}", c.post)
	mux.HandleFunc("POST /v1/chat/{route}/report", c.report)
}

// auth reads the bearer token. Reading chat needs no token; posting and reporting do.
func (c *chat) auth(w http.ResponseWriter, r *http.Request) (string, time.Time, bool) {
	dev, issued, ok := c.tok.verify(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !ok {
		fail(w, http.StatusUnauthorized, "bad_token")
	}
	return dev, issued, ok
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

func (c *chat) newDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Adult bool `json:"adult"`
	}
	if !decode(w, r, &in) {
		return
	}
	// Self-declared 18+ (DPDP Act: no data from minors without parental consent). Minors can still read.
	if !in.Adult {
		fail(w, http.StatusForbidden, "adult_only")
		return
	}
	if !c.lim.allow("dev:"+c.clientIP(r), 5, time.Hour, time.Now()) {
		fail(w, http.StatusTooManyRequests, "slow_down")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"token": c.tok.issue(time.Now())})
}

func (c *chat) read(w http.ResponseWriter, r *http.Request) {
	route, ok := strings.CutSuffix(r.PathValue("file"), ".json")
	if !ok || !reRouteID.MatchString(route) {
		http.NotFound(w, r)
		return
	}
	// The CDN absorbs polling: everyone watching a route shares one origin hit per 5 s.
	w.Header().Set("Cache-Control", "public, max-age=5, s-maxage=5")
	w.Header().Set("Content-Type", "application/json")
	b, err := os.ReadFile(filepath.Join(c.dir, route+".json"))
	if errors.Is(err, os.ErrNotExist) {
		w.Write([]byte(`{"messages":[]}`))
		return
	}
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write(b)
}

func (c *chat) post(w http.ResponseWriter, r *http.Request) {
	dev, issued, ok := c.auth(w, r)
	if !ok {
		return
	}
	route := r.PathValue("route")
	if !reRouteID.MatchString(route) {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Chip string `json:"chip"`
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	kind, body := "chip", in.Chip
	if in.Chip == "" {
		kind, body = "text", strings.Join(strings.Fields(in.Text), " ")
		if time.Since(issued) < minAgeForText {
			fail(w, http.StatusForbidden, "chips_only_for_new_devices")
			return
		}
		if reason := checkText(body); reason != "" {
			fail(w, http.StatusUnprocessableEntity, reason)
			return
		}
	} else if !chips[in.Chip] {
		fail(w, http.StatusBadRequest, "unknown_chip")
		return
	}
	if !c.lim.allow("post:"+dev, 1, 10*time.Second, time.Now()) {
		fail(w, http.StatusTooManyRequests, "slow_down")
		return
	}
	var id int64
	err := c.db.QueryRow(r.Context(), `
		INSERT INTO chat_messages (route_id, device_hash, handle, kind, body)
		SELECT $1, $2, $3, $4, $5 WHERE EXISTS (SELECT 1 FROM routes WHERE route_id = $1)
		RETURNING id`, route, dev, handleFor(dev, time.Now()), kind, body).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("chat insert: %v", err)
		fail(w, http.StatusInternalServerError, "server")
		return
	}
	if err := c.publish(r.Context(), route); err != nil {
		log.Printf("chat publish %s: %v", route, err)
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (c *chat) report(w http.ResponseWriter, r *http.Request) {
	dev, issued, ok := c.auth(w, r)
	if !ok {
		return
	}
	var in struct {
		ID int64 `json:"id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if time.Since(issued) < minAgeForText {
		fail(w, http.StatusForbidden, "chips_only_for_new_devices") // fresh tokens can't mass-hide messages
		return
	}
	if !c.lim.allow("report:"+dev, 20, time.Hour, time.Now()) {
		fail(w, http.StatusTooManyRequests, "slow_down")
		return
	}
	route := r.PathValue("route")
	tag, err := c.db.Exec(r.Context(), `
		INSERT INTO chat_reports (message_id, device_hash)
		SELECT id, $2 FROM chat_messages WHERE id = $1 AND route_id = $3 AND device_hash <> $2
		ON CONFLICT DO NOTHING`, in.ID, dev, route)
	if err != nil {
		log.Printf("chat report: %v", err)
		fail(w, http.StatusInternalServerError, "server")
		return
	}
	if tag.RowsAffected() > 0 {
		hid, err := c.db.Exec(r.Context(), `
			UPDATE chat_messages SET hidden = true
			WHERE id = $1 AND NOT hidden AND (SELECT count(*) FROM chat_reports WHERE message_id = $1) >= $2`,
			in.ID, reportsToHide)
		if err == nil && hid.RowsAffected() > 0 {
			err = c.publish(r.Context(), route)
		}
		if err != nil {
			log.Printf("chat hide %d: %v", in.ID, err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

type chatMsg struct {
	ID     int64  `json:"id"`
	Handle string `json:"handle"`
	Kind   string `json:"kind"`
	Body   string `json:"body"`
	At     int64  `json:"at"` // unix seconds
}

// publish rewrites the route's cached chat file: the newest messages, oldest first.
func (c *chat) publish(ctx context.Context, route string) error {
	rows, err := c.db.Query(ctx, `
		SELECT id, handle, kind, body, extract(epoch FROM created_at)::bigint FROM (
			SELECT * FROM chat_messages
			WHERE route_id = $1 AND NOT hidden AND created_at > now() - $2::interval
			ORDER BY created_at DESC LIMIT $3) m
		ORDER BY created_at`, route, chatTTL, chatKeep)
	if err != nil {
		return err
	}
	msgs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[chatMsg])
	if err != nil {
		return err
	}
	b, err := json.Marshal(map[string]any{"route": route, "messages": msgs})
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(c.dir, route+".json"), b)
}

// cleanup deletes expired messages hourly. Stale files of quiet routes are filtered by clients using "at".
func (c *chat) cleanup(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if _, err := c.db.Exec(ctx, "DELETE FROM chat_messages WHERE created_at < now() - $1::interval", chatTTL); err != nil && ctx.Err() == nil {
			log.Printf("chat cleanup: %v", err)
		}
		c.lim.sweep(time.Now().Add(-time.Hour))
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
