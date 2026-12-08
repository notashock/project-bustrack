// busapi: backend for the crowdsourced APSRTC bus tracker.
//
//	busapi serve           HTTP API (health + timetable bundles)
//	busapi import <zip>    load a GTFS zip into Postgres (replaces timetable)
//	busapi export          write bundle-<hash>.json.gz + latest.json (+ default config.json) to BUNDLE_DIR
//	busapi learn           recompute learned.json from observed arrivals (also runs daily inside serve)
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: busapi serve | import <gtfs.zip> | export")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := pgxpool.New(ctx, env("DATABASE_URL", "postgres://bus:bus@localhost:5432/bus"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	dir := env("BUNDLE_DIR", "/data/bundles")

	switch os.Args[1] {
	case "serve":
		err = serve(ctx, db, dir, os.Getenv("WEB_DIR"), env("ADDR", ":8080"))
	case "import":
		if len(os.Args) < 3 {
			log.Fatal("usage: busapi import <gtfs.zip>")
		}
		err = importGTFS(ctx, db, os.Args[2])
	case "export":
		if err = exportBundle(ctx, db, dir); err == nil {
			err = ensureConfig(dir)
		}
	case "learn":
		err = learn(ctx, db, dir)
	default:
		err = errors.New("unknown command " + os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

func newMux(db *pgxpool.Pool, bundleDir, webDir string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	files := http.StripPrefix("/v1/bundles/", http.FileServer(http.Dir(bundleDir)))
	mux.HandleFunc("GET /v1/bundles/{file}", func(w http.ResponseWriter, r *http.Request) {
		f := r.PathValue("file")
		switch {
		case f == "learned.json" || f == "config.json":
			w.Header().Set("Cache-Control", "public, max-age=300, s-maxage=300")
		case f == "latest.json":
			// Short cache: the CDN absorbs polling, the app sees a new bundle within minutes.
			w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=300")
		case strings.HasPrefix(f, "bundle-") && strings.HasSuffix(f, ".json.gz"):
			// Content-addressed name, so it never changes.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("Content-Type", "application/gzip")
		default:
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	if webDir != "" {
		// Same origin as the API, so the web app needs no CORS.
		web := http.FileServer(http.Dir(webDir))
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-cache") // revalidate (cheap 304) so app updates reach everyone at once
			web.ServeHTTP(w, r)
		})
	}
	return mux
}

func serve(ctx context.Context, db *pgxpool.Pool, bundleDir, webDir, addr string) error {
	mux := newMux(db, bundleDir, webDir)
	c := newChat(db, env("CHAT_DIR", "/data/chat"))
	c.register(mux)
	go c.cleanup(ctx)
	tr := &ridesAPI{c}
	tr.register(mux)
	go tr.cleanup(ctx)
	lv := &live{db: db, dir: env("LIVE_DIR", "/data/chat")}
	lv.register(mux)
	go lv.run(ctx)
	go learnDaily(ctx, db, bundleDir)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("listening on %s, bundles from %s", addr, bundleDir)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
