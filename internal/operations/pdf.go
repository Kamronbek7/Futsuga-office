package operations

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func MergePDFAndImages(inputs []string, output string) error {
	if len(inputs) < 2 {
		return fmt.Errorf("kamida 2 ta PDF yoki rasm tanlang")
	}
	if err := EnsureOutput(output, ".pdf"); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp("", "futsuga-pdf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	parts := make([]string, 0, len(inputs))
	for i, input := range inputs {
		switch strings.ToLower(filepath.Ext(input)) {
		case ".pdf":
			parts = append(parts, input)
		case ".jpg", ".jpeg", ".png", ".tif", ".tiff":
			part := filepath.Join(tempDir, fmt.Sprintf("image-%04d.pdf", i))
			if err := api.ImportImagesFile([]string{input}, part, nil, nil); err != nil {
				return fmt.Errorf("%s rasmini PDF qilish: %w", filepath.Base(input), err)
			}
			parts = append(parts, part)
		default:
			return fmt.Errorf("qo‘llab-quvvatlanmaydigan fayl: %s", filepath.Base(input))
		}
	}
	if len(parts) == 1 {
		return copyFile(parts[0], output)
	}
	if err := api.MergeCreateFile(parts, output, false, nil); err != nil {
		_ = os.Remove(output)
		return err
	}
	return nil
}

func SplitPDF(input, outputDir string, span int) error {
	if input == "" || outputDir == "" {
		return fmt.Errorf("PDF va natija papkasini tanlang")
	}
	if span < 1 {
		span = 1
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	return api.SplitFile(input, outputDir, span, nil)
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		out.Close()
		if !ok {
			_ = os.Remove(target)
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	ok = true
	return nil
}
