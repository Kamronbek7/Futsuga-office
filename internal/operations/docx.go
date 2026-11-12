package operations

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xuri/excelize/v2"
)

var placeholderPattern = regexp.MustCompile(`\{\{\s*([\p{L}\p{N}_.-]+)\s*\}\}`)

func TemplateFields(path string) ([]string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	seen := map[string]bool{}
	var fields []string
	for _, f := range zr.File {
		if !isWordXML(f.Name) {
			continue
		}
		data, err := readZipFile(f)
		if err != nil {
			return nil, err
		}
		for _, match := range placeholderPattern.FindAllSubmatch(data, -1) {
			name := string(match[1])
			if !seen[name] {
				seen[name] = true
				fields = append(fields, name)
			}
		}
	}
	return fields, nil
}

func GenerateDocuments(template, dataFile, outputDir string) ([]string, error) {
	headers, rows, err := readTabularData(dataFile)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("ma’lumot faylida yozuv topilmadi")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, err
	}
	var outputs []string
	for i, row := range rows {
		values := map[string]string{}
		for col, header := range headers {
			if col < len(row) {
				values[header] = row[col]
				values[normalizeHeader(header)] = row[col]
			}
		}
		name := fmt.Sprintf("hujjat-%03d", i+1)
		if len(row) > 0 && strings.TrimSpace(row[0]) != "" {
			name = safeFilename(row[0])
		}
		output := UniqueOutput(outputDir, name, ".docx")
		if err := fillDOCX(template, output, values); err != nil {
			return outputs, fmt.Errorf("%d-qator: %w", i+2, err)
		}
		outputs = append(outputs, output)
	}
	return outputs, nil
}

func fillDOCX(template, output string, values map[string]string) error {
	zr, err := zip.OpenReader(template)
	if err != nil {
		return err
	}
	defer zr.Close()
	out, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	ok := false
	defer func() {
		if !ok {
			zw.Close()
			out.Close()
			_ = os.Remove(output)
		}
	}()
	for _, item := range zr.File {
		header := item.FileHeader
		writer, err := zw.CreateHeader(&header)
		if err != nil {
			return err
		}
		data, err := readZipFile(item)
		if err != nil {
			return err
		}
		if isWordXML(item.Name) {
			data = placeholderPattern.ReplaceAllFunc(data, func(token []byte) []byte {
				match := placeholderPattern.FindSubmatch(token)
				key := string(match[1])
				if value, exists := values[key]; exists {
					return []byte(xmlEscape(value))
				}
				if value, exists := values[normalizeHeader(key)]; exists {
					return []byte(xmlEscape(value))
				}
				return token
			})
		}
		if _, err := writer.Write(data); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

func readTabularData(path string) ([]string, [][]string, error) {
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil || len(rows) == 0 {
			return nil, nil, fmt.Errorf("CSV jadvalini o‘qish: %w", err)
		}
		return rows[0], rows[1:], nil
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, fmt.Errorf("Excel varag‘i topilmadi")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil || len(rows) == 0 {
		return nil, nil, fmt.Errorf("Excel jadvalini o‘qish: %w", err)
	}
	return rows[0], rows[1:], nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func isWordXML(name string) bool {
	return name == "word/document.xml" ||
		(strings.HasPrefix(name, "word/header") && strings.HasSuffix(name, ".xml")) ||
		(strings.HasPrefix(name, "word/footer") && strings.HasSuffix(name, ".xml"))
}

func xmlEscape(value string) string {
	var b bytes.Buffer
	for _, r := range value {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func safeFilename(value string) string {
	value = strings.TrimSpace(value)
	for _, char := range `<>:"/\|?*` {
		value = strings.ReplaceAll(value, string(char), "-")
	}
	if len([]rune(value)) > 80 {
		value = string([]rune(value)[:80])
	}
	if value == "" {
		return "hujjat"
	}
	return value
}
