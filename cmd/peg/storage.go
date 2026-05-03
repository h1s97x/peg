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
			err := os.MkdirAll(path, 0755)
			if err == nil {
				filePath := filepath.Join(s.outputDir, slug, "index.txt")
				if err := os.WriteFile(filePath, data, 0644); err != nil {
					os.RemoveAll(filepath.Join(s.outputDir, slug))
					return "", fmt.Errorf("failed to write file: %w", err)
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
	b := make([]byte, length)
	rand.Read(b)

	result := make([]byte, length)
	for i := range b {
		result[i] = symbols[int(b[i])%len(symbols)]
	}

	return string(result)
}
