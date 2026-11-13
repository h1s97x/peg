package main

import (
	"context"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

type RateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	postMax int
	getMax  int
	window  time.Duration
}

type rateEntry struct {
	postCount int
	getCount  int
	windowEnd time.Time
}

func NewRateLimiter(postMax, getMax int, window time.Duration, ctx context.Context) *RateLimiter {
	rl := &RateLimiter{
		entries: make(map[string]*rateEntry),
		postMax: postMax,
		getMax:  getMax,
		window:  window,
	}
	go rl.cleanup(ctx)
	return rl
}

func (rl *RateLimiter) Allow(ip string, method string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	entry, exists := rl.entries[ip]
	if !exists || now.After(entry.windowEnd) {
		entry = &rateEntry{
			windowEnd: now.Add(rl.window),
		}
		rl.entries[ip] = entry
	}

	switch method {
	case "POST", "PUT":
		// postMax <= 0 表示不限制，直接放行。
		if rl.postMax <= 0 {
			return true
		}
		if entry.postCount >= rl.postMax {
			return false
		}
		entry.postCount++
	case "GET":
		// getMax <= 0 表示不限制，直接放行。
		if rl.getMax <= 0 {
			return true
		}
		if entry.getCount >= rl.getMax {
			return false
		}
		entry.getCount++
	}

	return true
}

func (rl *RateLimiter) cleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rl.mu.Lock()
			now := time.Now()
			for ip, entry := range rl.entries {
				if now.After(entry.windowEnd) {
					delete(rl.entries, ip)
				}
			}
			rl.mu.Unlock()
		}
	}
}

type IPList struct {
	mu    sync.RWMutex
	ips   map[string]bool
	cidrs []*net.IPNet
}

func NewIPList(path string, ctx context.Context) *IPList {
	list := &IPList{
		ips:   make(map[string]bool),
		cidrs: make([]*net.IPNet, 0),
	}

	if path == "" {
		return list
	}

	loadIPList(path, list)

	go list.watch(path, ctx)

	return list
}

func (l *IPList) Contains(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}

	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.ips[ipStr] {
		return true
	}

	for _, cidr := range l.cidrs {
		if cidr.Contains(ip) {
			return true
		}
	}

	return false
}

func (l *IPList) Reload(path string) {
	newIps := make(map[string]bool)
	newCidrs := make([]*net.IPNet, 0)

	data, err := os.ReadFile(path)
	if err != nil {
		return
	}

	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.Contains(line, "/") {
			_, cidr, err := net.ParseCIDR(line)
			if err == nil {
				newCidrs = append(newCidrs, cidr)
			}
		} else {
			ip := net.ParseIP(line)
			if ip != nil {
				newIps[line] = true
			}
		}
	}

	l.mu.Lock()
	l.ips = newIps
	l.cidrs = newCidrs
	l.mu.Unlock()
}

func loadIPList(path string, list *IPList) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}

	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.Contains(line, "/") {
			_, cidr, err := net.ParseCIDR(line)
			if err == nil {
				list.cidrs = append(list.cidrs, cidr)
			}
		} else {
			ip := net.ParseIP(line)
			if ip != nil {
				list.ips[line] = true
			}
		}
	}
}

func (l *IPList) watch(path string, ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.Reload(path)
		}
	}
}
