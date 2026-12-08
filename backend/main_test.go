package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestParseGTFSTime(t *testing.T) {
	ok := map[string]int{"00:00:00": 0, "16:00:00": 57600, "25:30:15": 91815, " 7:05:00": 25500}
	for in, want := range ok {
		if got, err := parseGTFSTime(in); err != nil || got != want {
			t.Errorf("parseGTFSTime(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "12:00", "12:60:00", "ab:00:00", "-1:00:00"} {
		if _, err := parseGTFSTime(in); err == nil {
			t.Errorf("parseGTFSTime(%q) accepted bad input", in)
		}
	}
}

func TestBundleRoutes(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "latest.json"), []byte(`{}`), 0o644)
	os.WriteFile(filepath.Join(dir, "bundle-abc.json.gz"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("x"), 0o644)
	mux := newMux(nil, dir, "")
	cases := []struct {
		path, cache string
		code        int
	}{
		{"/v1/bundles/latest.json", "public, max-age=60, s-maxage=300", 200},
		{"/v1/bundles/bundle-abc.json.gz", "public, max-age=31536000, immutable", 200},
		{"/v1/bundles/secret.txt", "", 404},
		{"/v1/bundles/", "", 404},
		{"/v1/bundles/../main.go", "", 3}, // mux cleans the path and redirects (301 or 307 by Go version); never served
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if (rec.Code != c.code && rec.Code/100 != c.code) || rec.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s: got %d %q, want %d %q", c.path, rec.Code, rec.Header().Get("Cache-Control"), c.code, c.cache)
		}
	}
}
