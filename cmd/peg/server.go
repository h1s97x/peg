package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	_ "embed"
)

//go:embed index.html
var indexHTML string

type Server struct {
	settings  Settings
	storage   *Storage
	logger    *Logger
	ratelimit *RateLimiter
	banlist   *IPList
	whitelist *IPList
	httpSrv   *http.Server
}

func NewServer(settings Settings, storage *Storage, logger *Logger, ratelimit *RateLimiter, banlist, whitelist *IPList) *Server {
	return &Server{
		settings:  settings,
		storage:   storage,
		logger:    logger,
		ratelimit: ratelimit,
		banlist:   banlist,
		whitelist: whitelist,
	}
}

func (s *Server) Run() error {
	addr := fmt.Sprintf("%s:%d", s.settings.ListenAddr, s.settings.Port)

	handler := http.Handler(http.HandlerFunc(s.handleRoot))

	if s.settings.BasePath != "" {
		bp := s.settings.BasePath
		if !strings.HasPrefix(bp, "/") {
			bp = "/" + bp
		}
		if strings.HasSuffix(bp, "/") {
			bp = strings.TrimSuffix(bp, "/")
		}
		handler = http.StripPrefix(bp, handler)
		s.settings.BasePath = bp
	}

	s.httpSrv = &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	return s.httpSrv.ListenAndServe()
}

func (s *Server) Shutdown() {
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.httpSrv.Shutdown(ctx)
	}
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	ip := s.resolvePeer(r)

	if s.whitelist != nil && len(s.whitelist.ips)+len(s.whitelist.cidrs) > 0 {
		if !s.whitelist.Contains(ip) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}

	if s.banlist != nil && s.banlist.Contains(ip) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	if s.ratelimit != nil && !s.ratelimit.Allow(ip, r.Method) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}

	switch r.Method {
	case http.MethodPut, http.MethodPost:
		s.handleUpload(w, r)
	case http.MethodGet:
		s.handleView(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	ip := s.resolvePeer(r)

	r.Body = http.MaxBytesReader(w, r.Body, s.settings.BufferLen)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		s.logger.Error("[ERROR] Failed to read request body from %s: %v", ip, err)
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}

	if len(data) == 0 {
		s.logger.Error("[ERROR] No data received from %s", ip)
		http.Error(w, "no data received", http.StatusBadRequest)
		return
	}

	slug, err := s.storage.Save(data)
	if err != nil {
		s.logger.Error("[ERROR] Failed to save paste: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	scheme := "http"
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	url := fmt.Sprintf("%s://%s%s/%s\n", scheme, host, s.settings.BasePath, slug)

	s.logger.Status("[STATUS] Received %d bytes from %s, saved to: %s", len(data), ip, slug)
	s.logger.Status("============================================================")

	s.logger.Log(ip, slug)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	if _, err := fmt.Fprint(w, url); err != nil {
		s.logger.Error("[ERROR] Failed to write response: %v", err)
	}
}

func (s *Server) handleView(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/")
	slug = strings.TrimSpace(slug)

	if slug == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		scheme := "http"
		if r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		baseURL := scheme + "://" + r.Host + s.settings.BasePath
		html := strings.ReplaceAll(indexHTML, "{{BASE_URL}}", baseURL)
		if _, err := w.Write([]byte(html)); err != nil {
			s.logger.Error("[ERROR] Failed to write response: %v", err)
		}
		return
	}

	if len(slug) > 64 || !isValidSlug(slug) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	data, err := s.storage.Load(slug)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := w.Write(data); err != nil {
		s.logger.Error("[ERROR] Failed to write response: %v", err)
	}
}

func (s *Server) resolvePeer(r *http.Request) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}

	if s.settings.RealIPHeader != "" {
		if val := r.Header.Get(s.settings.RealIPHeader); val != "" {
			if s.settings.RealIPHeader == "X-Forwarded-For" {
				parts := strings.SplitN(val, ",", 2)
				ip = strings.TrimSpace(parts[0])
			} else {
				ip = strings.TrimSpace(val)
			}
		}
	}

	return ip
}

func isValidSlug(slug string) bool {
	for _, c := range slug {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
