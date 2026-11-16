package datamaster

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

type Table struct {
	Source  string
	Headers []string
	Rows    [][]string
}

type ImportPlan struct {
	Result        *Dataset
	AddedColumns  int
	AddedRows     int
	DuplicateRows int
	duplicateRows []map[int64]string
}

func ReadTable(path string) (Table, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		file, err := os.Open(path)
		if err != nil {
			return Table{}, err
		}
		defer file.Close()
		reader := csv.NewReader(file)
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil {
			return Table{}, err
		}
		return tableFromRows(path, rows)
	case ".xlsx":
		book, err := excelize.OpenFile(path)
		if err != nil {
			return Table{}, err
		}
		defer book.Close()
		sheets := book.GetSheetList()
		if len(sheets) == 0 {
			return Table{}, errors.New("Excel faylda varaq topilmadi")
		}
		rows, err := book.GetRows(sheets[0])
		if err != nil {
			return Table{}, err
		}
		return tableFromRows(path, rows)
	default:
		return Table{}, fmt.Errorf("faqat CSV va XLSX qabul qilinadi: %s", filepath.Base(path))
	}
}

func tableFromRows(path string, rows [][]string) (Table, error) {
	if len(rows) == 0 || len(rows[0]) == 0 {
		return Table{}, fmt.Errorf("%s: jadval bo‘sh", filepath.Base(path))
	}
	headers := make([]string, len(rows[0]))
	seen := map[string]int{}
	for i, header := range rows[0] {
		header = strings.TrimSpace(header)
		if header == "" {
			header = fmt.Sprintf("Ustun %d", i+1)
		}
		base := header
		key := normalize(header)
		if count := seen[key]; count > 0 {
			header = fmt.Sprintf("%s (%d)", base, count+1)
		}
		seen[key]++
		headers[i] = header
	}
	return Table{Source: path, Headers: headers, Rows: rows[1:]}, nil
}

func PrepareImport(dataset *Dataset, tables []Table) (*ImportPlan, error) {
	if dataset == nil {
		return nil, errors.New("baza ochilmagan")
	}
	result := dataset.Clone()
	plan := &ImportPlan{Result: result}
	columns := map[string]int64{}
	computedNames := map[string]struct{}{}
	for _, column := range result.Columns {
		if column.Formula == "" {
			columns[normalize(column.Name)] = column.ID
		} else {
			computedNames[normalize(column.Name)] = struct{}{}
		}
	}
	for _, table := range tables {
		for _, header := range table.Headers {
			key := normalize(header)
			if _, computed := computedNames[key]; computed {
				continue
			}
			if _, exists := columns[key]; !exists {
				columnID := result.AddColumn(header)
				column := result.ColumnByID(columnID)
				if column != nil && column.Formula != "" {
					computedNames[key] = struct{}{}
				} else {
					columns[key] = columnID
				}
				plan.AddedColumns++
			}
		}
	}

	seen := map[string]struct{}{}
	for _, row := range result.Rows {
		seen[rowSignature(result.Columns, row.Values)] = struct{}{}
	}
	for _, table := range tables {
		for _, sourceRow := range table.Rows {
			values := map[int64]string{}
			for i, header := range table.Headers {
				columnID, exists := columns[normalize(header)]
				if exists && i < len(sourceRow) {
					values[columnID] = sourceRow[i]
				}
			}
			signature := rowSignature(result.Columns, values)
			if _, duplicate := seen[signature]; duplicate {
				plan.DuplicateRows++
				plan.duplicateRows = append(plan.duplicateRows, values)
				continue
			}
			seen[signature] = struct{}{}
			result.AddRow(values)
			plan.AddedRows++
		}
	}
	return plan, nil
}

func (p *ImportPlan) IncludeDuplicates() {
	for _, values := range p.duplicateRows {
		p.Result.AddRow(values)
		p.AddedRows++
	}
	p.duplicateRows = nil
}

func MergeDatasets(target, source *Dataset) (*ImportPlan, error) {
	if !equalStrings(SchemaSignature(target.Columns), SchemaSignature(source.Columns)) {
		return nil, errors.New("bazalarning ustunlari bir xil emas")
	}
	table := Table{Source: source.Database.Name}
	var sourceColumns []Column
	for _, column := range source.Columns {
		if column.Formula == "" {
			table.Headers = append(table.Headers, column.Name)
			sourceColumns = append(sourceColumns, column)
		}
	}
	for _, row := range source.Rows {
		values := make([]string, len(sourceColumns))
		for i, column := range sourceColumns {
			values[i] = source.DisplayValue(row, column)
		}
		table.Rows = append(table.Rows, values)
	}
	return PrepareImport(target, []Table{table})
}

func rowSignature(columns []Column, values map[int64]string) string {
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		if column.Formula != "" {
			continue
		}
		parts = append(parts, normalize(values[column.ID]))
	}
	return strings.Join(parts, "\x1f")
}

func ExportCSV(dataset *Dataset, rowIndexes []int, columnIDs []int64, output string) error {
	if strings.ToLower(filepath.Ext(output)) != ".csv" {
		return errors.New("CSV natija .csv bilan tugashi kerak")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	file, err := os.Create(output)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	columns := selectedColumns(dataset, columnIDs)
	headers := make([]string, len(columns))
	for i, column := range columns {
		headers[i] = column.Name
	}
	if err := writer.Write(headers); err != nil {
		return err
	}
	for outputRow, rowIndex := range rowIndexes {
		if rowIndex < 0 || rowIndex >= len(dataset.Rows) {
			continue
		}
		values := make([]string, len(columns))
		for i, column := range columns {
			values[i] = dataset.DisplayValueAt(dataset.Rows[rowIndex], column, outputRow)
		}
		if err := writer.Write(values); err != nil {
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	return file.Sync()
}

func ExportXLSX(dataset *Dataset, rowIndexes []int, columnIDs []int64, output string) error {
	if strings.ToLower(filepath.Ext(output)) != ".xlsx" {
		return errors.New("Excel natija .xlsx bilan tugashi kerak")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetList()[0]
	_ = book.SetSheetName(sheet, "Ma’lumotlar")
	sheet = "Ma’lumotlar"
	columns := selectedColumns(dataset, columnIDs)
	for columnIndex, column := range columns {
		cell, _ := excelize.CoordinatesToCellName(columnIndex+1, 1)
		_ = book.SetCellValue(sheet, cell, column.Name)
	}
	for outputRow, rowIndex := range rowIndexes {
		if rowIndex < 0 || rowIndex >= len(dataset.Rows) {
			continue
		}
		for columnIndex, column := range columns {
			cell, _ := excelize.CoordinatesToCellName(columnIndex+1, outputRow+2)
			_ = book.SetCellValue(sheet, cell, dataset.DisplayValueAt(dataset.Rows[rowIndex], column, outputRow))
		}
	}
	style, err := book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Times New Roman", Size: 14},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return err
	}
	headerStyle, err := book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Times New Roman", Size: 14, Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E9EDF5"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return err
	}
	if len(columns) > 0 {
		lastColumn, _ := excelize.ColumnNumberToName(len(columns))
		lastRow := len(rowIndexes) + 1
		_ = book.SetCellStyle(sheet, "A1", fmt.Sprintf("%s%d", lastColumn, lastRow), style)
		_ = book.SetCellStyle(sheet, "A1", lastColumn+"1", headerStyle)
		_ = book.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
		_ = book.SetRowHeight(sheet, 1, 28)
		for i := 1; i <= len(columns); i++ {
			name, _ := excelize.ColumnNumberToName(i)
			width := excelColumnWidth(dataset, rowIndexes, columns[i-1], i-1)
			_ = book.SetColWidth(sheet, name, name, width)
		}
		for outputRow, rowIndex := range rowIndexes {
			if rowIndex < 0 || rowIndex >= len(dataset.Rows) {
				continue
			}
			maxLines := 1
			for columnIndex, column := range columns {
				value := []rune(dataset.DisplayValueAt(dataset.Rows[rowIndex], column, outputRow))
				width := int(excelColumnWidth(dataset, rowIndexes, column, columnIndex))
				if width < 1 {
					width = 1
				}
				lines := (len(value) + width - 1) / width
				if lines > maxLines {
					maxLines = lines
				}
			}
			if maxLines > 5 {
				maxLines = 5
			}
			_ = book.SetRowHeight(sheet, outputRow+2, float64(22*maxLines))
		}
	}
	return book.SaveAs(output)
}

func excelColumnWidth(dataset *Dataset, rowIndexes []int, column Column, columnIndex int) float64 {
	maxLength := len([]rune(column.Name))
	for outputRow, rowIndex := range rowIndexes {
		if rowIndex < 0 || rowIndex >= len(dataset.Rows) {
			continue
		}
		length := len([]rune(dataset.DisplayValueAt(dataset.Rows[rowIndex], column, outputRow)))
		if length > maxLength {
			maxLength = length
		}
	}
	width := float64(maxLength + 3)
	if column.Formula == FormulaSequence {
		width = 8
	}
	if width < 12 {
		width = 12
	}
	if width > 45 {
		width = 45
	}
	return width
}

func selectedColumns(dataset *Dataset, ids []int64) []Column {
	if len(ids) == 0 {
		return append([]Column(nil), dataset.Columns...)
	}
	selected := map[int64]struct{}{}
	for _, id := range ids {
		selected[id] = struct{}{}
	}
	columns := make([]Column, 0, len(ids))
	for _, column := range dataset.Columns {
		if _, ok := selected[column.ID]; ok {
			columns = append(columns, column)
		}
	}
	sort.SliceStable(columns, func(i, j int) bool { return columns[i].Position < columns[j].Position })
	return columns
}
