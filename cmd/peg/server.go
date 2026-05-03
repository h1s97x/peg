package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"path/filepath"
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

	srv := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	return srv.ListenAndServe()
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	ip, _ := s.resolvePeer(r)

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
	ip, hostname := s.resolvePeer(r)

	r.Body = http.MaxBytesReader(w, r.Body, s.settings.BufferLen)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		log.Printf("[ERROR] Failed to read request body from %s: %v", ip, err)
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}

	if len(data) == 0 {
		log.Printf("[ERROR] No data received from %s", ip)
		http.Error(w, "no data received", http.StatusBadRequest)
		return
	}

	slug, err := s.storage.Save(data)
	if err != nil {
		log.Printf("[ERROR] Failed to save paste: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	scheme := "http"
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	url := fmt.Sprintf("%s://%s%s/%s\n", scheme, host, s.settings.BasePath, slug)

	log.Printf("[STATUS] Received %d bytes from %s (%s), saved to: %s", len(data), ip, hostname, slug)
	log.Println("============================================================")

	s.logger.Log(ip, hostname, slug)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	fmt.Fprint(w, url)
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
		w.Write([]byte(html))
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

	ext := filepath.Ext(slug)
	if ext == "" {
		ext = ".txt"
	}
	contentType := mimeByExtension(ext)

	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}

func (s *Server) resolvePeer(r *http.Request) (ip, hostname string) {
	ip = r.RemoteAddr
	if idx := strings.LastIndex(ip, ":"); idx != -1 {
		ip = ip[:idx]
	}

	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.SplitN(xff, ",", 2)
		ip = strings.TrimSpace(parts[0])
	}

	names, err := net.LookupAddr(ip)
	if err != nil || len(names) == 0 {
		hostname = "n/a"
	} else {
		hostname = names[0]
	}

	return ip, hostname
}

func isValidSlug(slug string) bool {
	for _, c := range slug {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func mimeByExtension(ext string) string {
	switch strings.ToLower(ext) {
	case ".html", ".htm":
		return "text/html"
	case ".json":
		return "application/json"
	case ".xml":
		return "application/xml"
	case ".css":
		return "text/css"
	case ".js":
		return "text/javascript"
	case ".py":
		return "text/x-python"
	case ".go":
		return "text/x-go"
	case ".c", ".h":
		return "text/x-c"
	case ".cpp", ".cc", ".cxx":
		return "text/x-c++"
	case ".java":
		return "text/x-java"
	case ".rs":
		return "text/x-rust"
	case ".rb":
		return "text/x-ruby"
	case ".sh", ".bash":
		return "text/x-shellscript"
	case ".md":
		return "text/markdown"
	case ".yaml", ".yml":
		return "text/yaml"
	case ".toml":
		return "text/x-toml"
	case ".ini", ".cfg":
		return "text/x-ini"
	case ".sql":
		return "text/x-sql"
	default:
		return "text/plain"
	}
}
