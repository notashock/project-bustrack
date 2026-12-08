package main

import (
	"strings"
	"testing"
	"time"
)

func TestTokens(t *testing.T) {
	tk := tokens{[]byte("secret")}
	now := time.Unix(1_800_000_000, 0)
	tok := tk.issue(now)
	dev, issued, ok := tk.verify(tok)
	if !ok || len(dev) != 64 || !issued.Equal(now) {
		t.Fatalf("verify(issue) = %q %v %v", dev, issued, ok)
	}
	if strings.Contains(tok, dev) {
		t.Error("token leaks the stored device hash")
	}
	for _, bad := range []string{"", "x", tok + "x", strings.Replace(tok, ".", "!", 1), tokens{[]byte("other")}.issue(now)} {
		if _, _, ok := tk.verify(bad); ok {
			t.Errorf("verify(%q) accepted a bad token", bad)
		}
	}
	// Changing the issue time must break the signature (no aging a fresh token).
	parts := strings.Split(tok, ".")
	if _, _, ok := tk.verify(parts[0] + ".1." + parts[2]); ok {
		t.Error("forged issue time accepted")
	}
}

func TestCheckText(t *testing.T) {
	ok := []string{"Bus 01004 left at 10:30", "ఈ బస్సు ఆలస్యం", "Seats available, 2 stops away", "Shitake? no"}
	for _, s := range ok {
		if r := checkText(s); r != "" {
			t.Errorf("checkText(%q) = %q, want allowed", s, r)
		}
	}
	bad := map[string]string{
		"":                       "empty",
		strings.Repeat("a", 201): "too_long",
		"call 98765 43210":       "no_phone_numbers",
		"call +91-987-654-3210":  "no_phone_numbers",
		"౯౮౭౬౫౪౩౨౧౦ ping":        "no_phone_numbers",
		"see https://x.co":       "no_links",
		"tickets at cheapbus.in": "no_links",
		"dm @ravi":               "no_handles",
		"you BITCH":              "language",
	}
	for s, want := range bad {
		if r := checkText(s); r != want {
			t.Errorf("checkText(%q) = %q, want %q", s, r, want)
		}
	}
}

func TestLimiter(t *testing.T) {
	l := &limiter{hits: map[string][]time.Time{}}
	t0 := time.Unix(0, 0)
	if !l.allow("k", 1, 10*time.Second, t0) || l.allow("k", 1, 10*time.Second, t0.Add(9*time.Second)) {
		t.Fatal("second hit inside window should be refused")
	}
	if !l.allow("k", 1, 10*time.Second, t0.Add(11*time.Second)) || !l.allow("other", 1, 10*time.Second, t0) {
		t.Fatal("hits after the window or on another key should pass")
	}
	l.sweep(t0.Add(time.Hour))
	if len(l.hits) != 0 {
		t.Fatalf("sweep left %d keys", len(l.hits))
	}
}

func TestHandleRotatesDaily(t *testing.T) {
	d := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	a, b := handleFor("dev", d), handleFor("dev", d.Add(time.Hour))
	if a != b || !strings.HasPrefix(a, "Rider ") || len(a) != 10 {
		t.Fatalf("same day handles %q %q", a, b)
	}
	if handleFor("dev", d.Add(24*time.Hour)) == a && handleFor("dev", d.Add(48*time.Hour)) == a {
		t.Fatal("handle never changes")
	}
}
