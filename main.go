package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed static/*
var ui embed.FS

type problem struct {
	code   int
	reason string
}

func (p problem) Error() string           { return p.reason }
func fault(code int, reason string) error { return problem{code, reason} }
func env(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}

func (t *tv) api(r *http.Request) (any, error) {
	operation := strings.TrimPrefix(r.URL.Path, "/api/")
	var body struct {
		Code   string
		Action string
	}
	if operation == "command" || operation == "pair-finish" {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, fault(413, "Request is too large.")
		}
		if err = json.Unmarshal(data, &body); err != nil {
			return nil, fault(400, "Expected a JSON object.")
		}
	}
	t.Lock()
	defer t.Unlock()
	switch {
	case operation == "status" && r.Method == "GET":
		t.connect()
	case operation == "pair-start" && r.Method == "POST":
		if err := t.start(); err != nil {
			return nil, fault(503, "Could not start pairing. Turn on the TV and check its IP address.")
		}
	case operation == "pair-finish" && r.Method == "POST":
		if err := t.finish(body.Code); err != nil {
			return nil, err
		}
	case operation == "pair-cancel" && r.Method == "POST":
		t.endPair()
	case operation == "command" && r.Method == "POST":
		if err := t.command(body.Action); err != nil {
			return nil, err
		}
	default:
		return nil, fault(404, "Unknown operation.")
	}
	return t.status(), nil
}
func (t *tv) handler(host, port string) http.Handler {
	hosts := map[string]bool{}
	for _, h := range []string{host, "127.0.0.1", "localhost"} {
		hosts[net.JoinHostPort(h, port)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if !hosts[r.Host] || (r.Method == "POST" && r.Header.Get("Origin") != "http://"+r.Host) {
			http.Error(w, "Open the remote at its configured LAN address.", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			r.Body = http.MaxBytesReader(w, r.Body, 1024)
			result, err := t.api(r)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				p := problem{500, "The remote could not complete the request."}
				errors.As(err, &p)
				w.WriteHeader(p.code)
				result = map[string]string{"error": p.reason}
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "static/index.html"
		}
		if !strings.HasPrefix(path, "static/") {
			http.NotFound(w, r)
			return
		}
		file, err := ui.ReadFile(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasSuffix(path, ".js"):
			w.Header().Set("Content-Type", "text/javascript")
		case strings.HasSuffix(path, ".css"):
			w.Header().Set("Content-Type", "text/css")
		case strings.HasSuffix(path, ".html"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case strings.HasSuffix(path, ".svg"):
			w.Header().Set("Content-Type", "image/svg+xml")
		case strings.HasSuffix(path, ".png"):
			w.Header().Set("Content-Type", "image/png")
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(file)))
		if r.Method != "HEAD" {
			w.Write(file)
		}
	})
}
func main() {
	tvIP, host := os.Getenv("TV_IP"), os.Getenv("WEB_HOST")
	if net.ParseIP(tvIP).To4() == nil || net.ParseIP(host).To4() == nil {
		log.Fatal("Set TV_IP and WEB_HOST to IPv4 addresses")
	}
	t, err := newTV(tvIP, env("DATA_DIR", "data"))
	if err != nil {
		log.Fatal(err)
	}
	port := env("PORT", "8787")
	server := http.Server{Addr: net.JoinHostPort(env("BIND_HOST", "0.0.0.0"), port), Handler: t.handler(host, port), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	log.Fatal(server.ListenAndServe())
}
