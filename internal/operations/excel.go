package operations

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

type ColumnMapping struct {
	Target string
	Source string
}

type FillPlan struct {
	TargetFile string
	SourceFile string
	TargetKey  string
	SourceKey  string
	Mappings   []ColumnMapping
	Overwrite  bool
}

type TableInfo struct {
	Sheet   string
	Headers []string
	Rows    int
}

func InspectExcel(path string) (TableInfo, error) {
	f, err := excelize.OpenFile(path)
	if err != nil {
		return TableInfo{}, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return TableInfo{}, fmt.Errorf("faylda varaq topilmadi")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return TableInfo{}, err
	}
	if len(rows) == 0 {
		return TableInfo{}, fmt.Errorf("jadval bo‘sh")
	}
	return TableInfo{Sheet: sheets[0], Headers: rows[0], Rows: len(rows) - 1}, nil
}

func MergeExcel(files []string, output string) error {
	if len(files) < 2 {
		return fmt.Errorf("kamida 2 ta Excel fayl tanlang")
	}
	if err := EnsureOutput(output, ".xlsx"); err != nil {
		return err
	}

	type table struct {
		headers []string
		rows    [][]string
	}
	var tables []table
	var union []string
	seen := map[string]string{}
	for _, path := range files {
		f, err := excelize.OpenFile(path)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			f.Close()
			return fmt.Errorf("%s: varaq topilmadi", filepath.Base(path))
		}
		rows, err := f.GetRows(sheets[0])
		f.Close()
		if err != nil || len(rows) == 0 {
			return fmt.Errorf("%s: o‘qiladigan jadval topilmadi", filepath.Base(path))
		}
		headers := make([]string, len(rows[0]))
		for i, h := range rows[0] {
			h = strings.TrimSpace(h)
			if h == "" {
				h = fmt.Sprintf("Ustun %d", i+1)
			}
			headers[i] = h
			n := normalizeHeader(h)
			if _, ok := seen[n]; !ok {
				seen[n] = h
				union = append(union, h)
			}
		}
		tables = append(tables, table{headers: headers, rows: rows[1:]})
	}

	out := excelize.NewFile()
	defer out.Close()
	sheet := out.GetSheetList()[0]
	out.SetSheetName(sheet, "Natija")
	sheet = "Natija"
	for col, h := range union {
		cell, _ := excelize.CoordinatesToCellName(col+1, 1)
		_ = out.SetCellValue(sheet, cell, h)
	}
	rowNo := 2
	for _, t := range tables {
		positions := map[string]int{}
		for i, h := range t.headers {
			positions[normalizeHeader(h)] = i
		}
		for _, row := range t.rows {
			for col, h := range union {
				if idx, ok := positions[normalizeHeader(h)]; ok && idx < len(row) {
					cell, _ := excelize.CoordinatesToCellName(col+1, rowNo)
					_ = out.SetCellValue(sheet, cell, row[idx])
				}
			}
			rowNo++
		}
	}
	style, _ := out.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"#E9EDF5"}, Pattern: 1}})
	last, _ := excelize.CoordinatesToCellName(len(union), 1)
	_ = out.SetCellStyle(sheet, "A1", last, style)
	_ = out.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	return out.SaveAs(output)
}

func SuggestMappings(targetHeaders, sourceHeaders []string) []ColumnMapping {
	sourceByNorm := map[string]string{}
	for _, h := range sourceHeaders {
		sourceByNorm[canonicalHeader(h)] = h
	}
	var mappings []ColumnMapping
	for _, target := range targetHeaders {
		if source, ok := sourceByNorm[canonicalHeader(target)]; ok {
			mappings = append(mappings, ColumnMapping{Target: target, Source: source})
		}
	}
	sort.SliceStable(mappings, func(i, j int) bool { return mappings[i].Target < mappings[j].Target })
	return mappings
}

func FillExcel(plan FillPlan, output string) (int, error) {
	if err := EnsureOutput(output, ".xlsx"); err != nil {
		return 0, err
	}
	target, err := excelize.OpenFile(plan.TargetFile)
	if err != nil {
		return 0, err
	}
	defer target.Close()
	source, err := excelize.OpenFile(plan.SourceFile)
	if err != nil {
		return 0, err
	}
	defer source.Close()

	targetSheet := target.GetSheetList()[0]
	sourceSheet := source.GetSheetList()[0]
	targetRows, err := target.GetRows(targetSheet)
	if err != nil || len(targetRows) == 0 {
		return 0, fmt.Errorf("maqsad jadval bo‘sh")
	}
	sourceRows, err := source.GetRows(sourceSheet)
	if err != nil || len(sourceRows) == 0 {
		return 0, fmt.Errorf("manba jadval bo‘sh")
	}
	targetCols := headerPositions(targetRows[0])
	sourceCols := headerPositions(sourceRows[0])
	tk, ok := targetCols[normalizeHeader(plan.TargetKey)]
	if !ok {
		return 0, fmt.Errorf("maqsad kalit ustuni topilmadi")
	}
	sk, ok := sourceCols[normalizeHeader(plan.SourceKey)]
	if !ok {
		return 0, fmt.Errorf("manba kalit ustuni topilmadi")
	}

	lookup := map[string][]string{}
	for _, row := range sourceRows[1:] {
		if sk < len(row) {
			key := normalizeValue(row[sk])
			if key != "" {
				lookup[key] = row
			}
		}
	}
	updated := 0
	for rowIndex, row := range targetRows[1:] {
		if tk >= len(row) {
			continue
		}
		sourceRow, found := lookup[normalizeValue(row[tk])]
		if !found {
			continue
		}
		for _, mapping := range plan.Mappings {
			tc, tok := targetCols[normalizeHeader(mapping.Target)]
			sc, sok := sourceCols[normalizeHeader(mapping.Source)]
			if !tok || !sok || sc >= len(sourceRow) {
				continue
			}
			current := ""
			if tc < len(row) {
				current = row[tc]
			}
			if current != "" && !plan.Overwrite {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(tc+1, rowIndex+2)
			if err := target.SetCellValue(targetSheet, cell, sourceRow[sc]); err != nil {
				return updated, err
			}
			updated++
		}
	}
	return updated, target.SaveAs(output)
}

func headerPositions(headers []string) map[string]int {
	result := make(map[string]int, len(headers))
	for i, h := range headers {
		result[normalizeHeader(h)] = i
	}
	return result
}

var nonAlphaNum = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func normalizeHeader(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return nonAlphaNum.ReplaceAllString(value, "")
}

func normalizeValue(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func canonicalHeader(value string) string {
	n := normalizeHeader(value)
	synonyms := map[string]string{
		"fio": "fullname", "fish": "fullname", "toliqism": "fullname", "fullname": "fullname",
		"tel": "phone", "telefon": "phone", "telefonraqami": "phone", "phone": "phone",
		"bolim": "department", "departament": "department", "department": "department",
		"lavozim": "position", "lavozimi": "position", "position": "position",
		"id": "id", "xodimid": "id", "employeeid": "id",
	}
	if v, ok := synonyms[n]; ok {
		return v
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, n)
}
