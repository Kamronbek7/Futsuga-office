package main

import (
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratedAssets(t *testing.T) {
	assetsDir := filepath.Join("..", "..", "assets")
	f, err := os.Open(filepath.Join(assetsDir, "futsuga-office.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1024 || img.Bounds().Dy() != 1024 {
		t.Fatalf("PNG must be 1024x1024, got %v", img.Bounds())
	}
	_, _, _, alpha := img.At(0, 0).RGBA()
	if alpha != 0 {
		t.Fatal("PNG corner is not transparent")
	}

	ico, err := os.ReadFile(filepath.Join(assetsDir, "futsuga-office.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		t.Fatal("invalid ICO header")
	}
	if got := binary.LittleEndian.Uint16(ico[4:6]); got != 7 {
		t.Fatalf("expected 7 ICO sizes, got %d", got)
	}
}
