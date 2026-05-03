package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

type Settings struct {
	ListenAddr    string
	Port          int
	SlugLen       int
	OutputDir     string
	BufferLen     int64
	UserName      string
	LogFilePath   string
	BanlistPath   string
	WhitelistPath string
	HTTPS         bool
	PostLimit     int
	GetLimit      int
	RateWindow    int
	RealIPHeader  string
	BasePath      string
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.ParseInt(v, 10, 64); err == nil {
			return i
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func parseArgs() Settings {
	fs := flag.NewFlagSet("peg", flag.ExitOnError)

	listenAddr := fs.String("L", envString("PEG_LISTEN_ADDR", "0.0.0.0"), "Address to listen on")
	port := fs.Int("p", envInt("PEG_PORT", 9999), "Port to listen on")
	slugLen := fs.Int("s", envInt("PEG_SLUG_LEN", 4), "Slug length")
	outputDir := fs.String("o", envString("PEG_OUTPUT_DIR", "code"), "Output directory for pastes")
	bufferLen := fs.Int64("B", envInt64("PEG_BUFFER_LEN", 32768), "Maximum upload size in bytes")
	userName := fs.String("u", envString("PEG_USER", ""), "User to run as (requires root)")
	logFile := fs.String("l", envString("PEG_LOG_FILE", ""), "Log file path")
	banlist := fs.String("b", envString("PEG_BANLIST", ""), "Banlist file path")
	whitelist := fs.String("w", envString("PEG_WHITELIST", ""), "Whitelist file path")
	https := fs.Bool("S", envBool("PEG_HTTPS", false), "Use https:// prefix in output URLs")
	postLimit := fs.Int("post-limit", envInt("PEG_POST_LIMIT", 10), "Max POST requests per IP per window")
	getLimit := fs.Int("get-limit", envInt("PEG_GET_LIMIT", 60), "Max GET requests per IP per window")
	rateWindow := fs.Int("rate-window", envInt("PEG_RATE_WINDOW", 60), "Rate limit window in seconds")
	realIPHeader := fs.String("H", envString("PEG_REAL_IP_HEADER", ""), "Header to extract real client IP (e.g. X-Forwarded-For, X-Real-IP)")
	basePath := fs.String("P", envString("PEG_BASE_PATH", ""), "Base path for URLs (e.g. /peg)")

	_ = fs.Parse(os.Args[1:])

	return Settings{
		ListenAddr:    *listenAddr,
		Port:          *port,
		SlugLen:       *slugLen,
		OutputDir:     *outputDir,
		BufferLen:     *bufferLen,
		UserName:      *userName,
		LogFilePath:   *logFile,
		BanlistPath:   *banlist,
		WhitelistPath: *whitelist,
		HTTPS:         *https,
		PostLimit:     *postLimit,
		GetLimit:      *getLimit,
		RateWindow:    *rateWindow,
		RealIPHeader:  *realIPHeader,
		BasePath:      *basePath,
	}
}

func changeUser(username string) error {
	if username == "" {
		return nil
	}

	if os.Getuid() != 0 {
		return fmt.Errorf("must be root to change user")
	}

	u, err := user.Lookup(username)
	if err != nil {
		return fmt.Errorf("user not found: %s", username)
	}

	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("failed to set gid: %v", err)
	}

	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("failed to set uid: %v", err)
	}

	log.Printf("[STATUS] User changed to: %s", username)
	return nil
}

func isWritable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		if os.IsPermission(err) {
			return false
		}
		if f, err := os.CreateTemp(path, ".write_test_"); err != nil {
			return false
		} else {
			os.Remove(f.Name())
			f.Close()
			return true
		}
	}
	f.Close()
	return true
}

func ensureDir(path string) error {
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	if !isWritable(path) {
		return fmt.Errorf("output directory not writable")
	}
	return nil
}

func ensureLogFile(path string) error {
	if path == "" {
		return nil
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	f.Close()

	if !isWritable(path) {
		return fmt.Errorf("log file not writable")
	}
	return nil
}

func main() {
	settings := parseArgs()

	log.Printf("[STATUS] Starting peg...")

	if err := changeUser(settings.UserName); err != nil {
		log.Fatalf("[ERROR] %v", err)
	}

	if err := ensureDir(settings.OutputDir); err != nil {
		log.Fatalf("[ERROR] %v", err)
	}

	if err := ensureLogFile(settings.LogFilePath); err != nil {
		log.Fatalf("[ERROR] %v", err)
	}

	storage := NewStorage(settings.OutputDir, settings.SlugLen)
	logger := NewLogger(settings.LogFilePath)
	ratelimit := NewRateLimiter(settings.PostLimit, settings.GetLimit, time.Duration(settings.RateWindow)*time.Second)
	banlist := NewIPList(settings.BanlistPath)
	whitelist := NewIPList(settings.WhitelistPath)

	server := NewServer(settings, storage, logger, ratelimit, banlist, whitelist)
	log.Printf("[STATUS] Listening on %s:%d", settings.ListenAddr, settings.Port)
	log.Println("============================================================")
	if err := server.Run(); err != nil {
		log.Fatalf("[ERROR] %v", err)
	}
}
