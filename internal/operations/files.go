package operations

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func EnsureOutput(path string, allowedExt ...string) error {
	if path == "" {
		return fmt.Errorf("natija fayli tanlanmagan")
	}
	ext := strings.ToLower(filepath.Ext(path))
	valid := false
	for _, candidate := range allowedExt {
		if ext == strings.ToLower(candidate) {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("natija kengaytmasi noto‘g‘ri: %s", ext)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("natija fayli allaqachon mavjud: %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func KindForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "pdf"
	case ".xlsx", ".csv":
		return "excel"
	case ".docx":
		return "docx"
	case ".jpg", ".jpeg", ".png", ".webp":
		return "image"
	default:
		return "file"
	}
}

func UniqueOutput(dir, base, ext string) string {
	base = strings.TrimSuffix(base, filepath.Ext(base))
	path := filepath.Join(dir, base+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}
