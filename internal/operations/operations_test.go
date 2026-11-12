package operations

import (
	"archive/zip"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func writeWorkbook(t *testing.T, path string, rows [][]string) {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetList()[0]
	for r, row := range rows {
		for c, value := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := f.SetCellValue(sheet, cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
}

func TestMergeAndFillExcel(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.xlsx")
	b := filepath.Join(dir, "b.xlsx")
	writeWorkbook(t, a, [][]string{{"ID", "F.I.Sh.", "Telefon"}, {"1", "Ali", ""}})
	writeWorkbook(t, b, [][]string{{"ID", "F.I.Sh.", "Telefon"}, {"2", "Vali", "+9982"}})

	merged := filepath.Join(dir, "merged.xlsx")
	if err := MergeExcel([]string{a, b}, merged); err != nil {
		t.Fatal(err)
	}
	info, err := InspectExcel(merged)
	if err != nil || info.Rows != 2 {
		t.Fatalf("merged rows=%d err=%v", info.Rows, err)
	}

	source := filepath.Join(dir, "source.xlsx")
	writeWorkbook(t, source, [][]string{{"ID", "Telefon"}, {"1", "+9981"}})
	filled := filepath.Join(dir, "filled.xlsx")
	n, err := FillExcel(FillPlan{
		TargetFile: a, SourceFile: source, TargetKey: "ID", SourceKey: "ID",
		Mappings: []ColumnMapping{{Target: "Telefon", Source: "Telefon"}},
	}, filled)
	if err != nil || n != 1 {
		t.Fatalf("updated=%d err=%v", n, err)
	}
	f, err := excelize.OpenFile(filled)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	value, _ := f.GetCellValue(f.GetSheetList()[0], "C2")
	if value != "+9981" {
		t.Fatalf("unexpected value %q", value)
	}
}

func TestGenerateDocuments(t *testing.T) {
	dir := t.TempDir()
	template := filepath.Join(dir, "template.docx")
	f, err := os.Create(template)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("word/document.xml")
	_, _ = io.WriteString(w, `<w:document><w:body><w:p><w:r><w:t>{{F.I.Sh.}}</w:t></w:r></w:p></w:body></w:document>`)
	_ = zw.Close()
	_ = f.Close()
	data := filepath.Join(dir, "data.xlsx")
	writeWorkbook(t, data, [][]string{{"F.I.Sh."}, {"Ali Valiyev"}})
	outDir := filepath.Join(dir, "out")
	outputs, err := GenerateDocuments(template, data, outDir)
	if err != nil || len(outputs) != 1 {
		t.Fatalf("outputs=%v err=%v", outputs, err)
	}
	zr, err := zip.OpenReader(outputs[0])
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	r, _ := zr.File[0].Open()
	content, _ := io.ReadAll(r)
	_ = r.Close()
	if !strings.Contains(string(content), "Ali Valiyev") {
		t.Fatalf("placeholder was not replaced: %s", content)
	}
}

func TestMergeImagesAndSplitPDF(t *testing.T) {
	dir := t.TempDir()
	var inputs []string
	for i, c := range []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
		path := filepath.Join(dir, string(rune('a'+i))+".png")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 100, 100))
		for y := 0; y < 100; y++ {
			for x := 0; x < 100; x++ {
				img.Set(x, y, c)
			}
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		inputs = append(inputs, path)
	}
	out := filepath.Join(dir, "images.pdf")
	if err := MergePDFAndImages(inputs, out); err != nil {
		t.Fatal(err)
	}
	splitDir := filepath.Join(dir, "split")
	if err := SplitPDF(out, splitDir, 1); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(splitDir, "*.pdf"))
	if len(matches) != 2 {
		t.Fatalf("expected 2 split PDFs, got %d", len(matches))
	}
}
