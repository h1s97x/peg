package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const symbols = "abcdefghijklmnopqrstuvwxyz0123456789"

type Storage struct {
	outputDir string
	slugLen   int
}

func NewStorage(outputDir string, slugLen int) *Storage {
	return &Storage{
		outputDir: outputDir,
		slugLen:   slugLen,
	}
}

func (s *Storage) Save(data []byte) (string, error) {
	for length := s.slugLen; length <= s.slugLen+16; length++ {
		for attempt := 0; attempt < 128; attempt++ {
			slug := s.generateSlug(length)

			path := filepath.Join(s.outputDir, slug)
			// os.Mkdir 在目录已存在时返回 ErrExist，据此触发外层重试；
			// MkdirAll 对已存在目录返回 nil，会让重试逻辑失效并覆盖旧内容。
			err := os.Mkdir(path, 0755)
			if err == nil {
				filePath := filepath.Join(s.outputDir, slug, "index.txt")
				tmpPath := filePath + ".tmp"
				if err := os.WriteFile(tmpPath, data, 0644); err != nil {
					os.RemoveAll(path)
					return "", fmt.Errorf("failed to write file: %w", err)
				}
				if err := os.Rename(tmpPath, filePath); err != nil {
					os.Remove(tmpPath)
					os.RemoveAll(path)
					return "", fmt.Errorf("failed to rename file: %w", err)
				}
				return slug, nil
			}
			if !os.IsExist(err) {
				return "", fmt.Errorf("failed to create directory: %w", err)
			}
		}
	}

	return "", fmt.Errorf("failed to generate a valid slug")
}

func (s *Storage) Load(slug string) ([]byte, error) {
	filePath := filepath.Join(s.outputDir, slug, "index.txt")

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("invalid path")
	}

	absOutput, err := filepath.Abs(s.outputDir)
	if err != nil {
		return nil, fmt.Errorf("invalid output dir")
	}

	if !strings.HasPrefix(absPath, absOutput+string(filepath.Separator)) {
		return nil, fmt.Errorf("path traversal detected")
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("not found")
	}

	return data, nil
}

func (s *Storage) generateSlug(length int) string {
	const maxByte = 255 - (256 % len(symbols))
	result := make([]byte, length)
	for i := 0; i < length; {
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			continue
		}
		if int(b[0]) > maxByte {
			continue
		}
		result[i] = symbols[int(b[0])%len(symbols)]
		i++
	}
	return string(result)
}
