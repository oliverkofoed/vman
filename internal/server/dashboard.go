package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
)

type Endpoint func(http.ResponseWriter, *http.Request, func(*http.Request) string)

type Dashboard struct {
	Files         fs.FS
	API, Terminal Endpoint
	Active        func(string) bool
	OnDisconnect  func(func(string))
}

func Reject(w http.ResponseWriter, status int, reason string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": reason})
}

func (s Dashboard) Handler(scheme, site string, login func(*http.Request) string, requirePeer bool) http.Handler {
	mux := http.NewServeMux()
	d, _ := fs.Sub(s.Files, "static/dist")
	mux.Handle("/", http.FileServer(http.FS(d)))
	mux.HandleFunc("/v1/terminal", func(w http.ResponseWriter, r *http.Request) { s.Terminal(w, r, login) })
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) { s.API(w, r, login) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != site || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != scheme+"://"+site || requirePeer && login(r) == "" {
			http.Error(w, "access denied", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
