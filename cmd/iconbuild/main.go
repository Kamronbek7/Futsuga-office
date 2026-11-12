package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"

	"golang.org/x/image/draw"
)

type icoEntry struct {
	width, height byte
	colors        byte
	reserved      byte
	planes        uint16
	bits          uint16
	size, offset  uint32
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: iconbuild input.png output.png output.ico")
		os.Exit(2)
	}
	source, err := load(os.Args[1])
	if err != nil {
		panic(err)
	}
	clean := extractColorLogo(source)
	master := fitSquare(clean, 1024, 80)
	if err := writePNG(os.Args[2], master); err != nil {
		panic(err)
	}
	if err := writeICO(os.Args[3], master, []int{16, 24, 32, 48, 64, 128, 256}); err != nil {
		panic(err)
	}
}

func load(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// extractColorLogo removes generated transparency-preview pixels by retaining
// saturated brand-color pixels. The source mark contains no grayscale artwork.
func extractColorLogo(src image.Image) *image.NRGBA {
	b := src.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := src.At(x, y).RGBA()
			r8, g8, b8, a8 := uint8(r>>8), uint8(g>>8), uint8(bl>>8), uint8(a>>8)
			maxV, minV := max3(r8, g8, b8), min3(r8, g8, b8)
			if a8 > 0 && int(maxV)-int(minV) >= 28 && maxV >= 80 {
				alpha := uint8(255)
				if a8 < alpha {
					alpha = a8
				}
				out.SetNRGBA(x, y, color.NRGBA{R: r8, G: g8, B: b8, A: alpha})
			}
		}
	}
	return out
}

func fitSquare(src *image.NRGBA, size, padding int) *image.NRGBA {
	b := visibleBounds(src)
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	if b.Empty() {
		return canvas
	}
	available := size - 2*padding
	scale := float64(available) / float64(max(b.Dx(), b.Dy()))
	w, h := int(float64(b.Dx())*scale), int(float64(b.Dy())*scale)
	dst := image.Rect((size-w)/2, (size-h)/2, (size+w)/2, (size+h)/2)
	draw.CatmullRom.Scale(canvas, dst, src, b, draw.Over, nil)
	return canvas
}

func visibleBounds(img *image.NRGBA) image.Rectangle {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.NRGBAAt(x, y).A == 0 {
				continue
			}
			if x < minX {
				minX = x
			}
			if y < minY {
				minY = y
			}
			if x+1 > maxX {
				maxX = x + 1
			}
			if y+1 > maxY {
				maxY = y + 1
			}
		}
	}
	return image.Rect(minX, minY, maxX, maxY)
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func writeICO(path string, master image.Image, sizes []int) error {
	images := make([][]byte, len(sizes))
	for i, size := range sizes {
		resized := image.NewNRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(resized, resized.Bounds(), master, master.Bounds(), draw.Over, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, resized); err != nil {
			return err
		}
		images[i] = buf.Bytes()
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := binary.Write(f, binary.LittleEndian, uint16(0)); err != nil {
		return err
	}
	if err := binary.Write(f, binary.LittleEndian, uint16(1)); err != nil {
		return err
	}
	if err := binary.Write(f, binary.LittleEndian, uint16(len(images))); err != nil {
		return err
	}
	offset := uint32(6 + 16*len(images))
	entries := make([]icoEntry, len(images))
	for i, data := range images {
		dimension := byte(sizes[i])
		if sizes[i] == 256 {
			dimension = 0
		}
		entries[i] = icoEntry{width: dimension, height: dimension, planes: 1, bits: 32, size: uint32(len(data)), offset: offset}
		offset += uint32(len(data))
	}
	for _, e := range entries {
		for _, v := range []any{e.width, e.height, e.colors, e.reserved, e.planes, e.bits, e.size, e.offset} {
			if err := binary.Write(f, binary.LittleEndian, v); err != nil {
				return err
			}
		}
	}
	for _, data := range images {
		if _, err := f.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func max3(a, b, c uint8) uint8 {
	if a < b {
		a = b
	}
	if a < c {
		a = c
	}
	return a
}
func min3(a, b, c uint8) uint8 {
	if a > b {
		a = b
	}
	if a > c {
		a = c
	}
	return a
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
