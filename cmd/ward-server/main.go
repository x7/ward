package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/x7/ward/server"
)

func main() {
	addr := flag.String("addr", ":8743", "address to listen on")
	db := flag.String("db", "ward-server.db", "path to the database file")
	signups := flag.Bool("signups", false, "allow new accounts to be created")
	proxy := flag.Bool("behind-proxy", false, "take the client IP from X-Forwarded-For (only when a reverse proxy sets it)")
	cert := flag.String("tls-cert", "", "TLS certificate file (leave empty when behind a reverse proxy)")
	key := flag.String("tls-key", "", "TLS key file")
	flag.Parse()

	srv, err := server.New(server.Options{DB: *db, Signups: *signups, TrustProxy: *proxy})
	if err != nil {
		log.Fatalf("open database: %v", err)
	}

	defer srv.Close()

	hs := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
	}

	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(ctx)
	}()

	log.Printf("ward-server listening on %s (signups %v)", *addr, *signups)
	if *cert != "" {
		err = hs.ListenAndServeTLS(*cert, *key)
	}

	if *cert == "" {
		err = hs.ListenAndServe()
	}

	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
