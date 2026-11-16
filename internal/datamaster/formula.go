package datamaster

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var cellReferencePattern = regexp.MustCompile(`(?i)(\$?)([a-z]+)(\$?)([1-9][0-9]*)`)

type formulaCell struct {
	row int
	col int
}

func (d *Dataset) EvaluateValueAt(rowIndex, columnIndex int) (string, error) {
	return d.evaluateValueAt(rowIndex, columnIndex, map[formulaCell]bool{})
}

func (d *Dataset) evaluateValueAt(rowIndex, columnIndex int, visiting map[formulaCell]bool) (string, error) {
	if rowIndex < 0 || rowIndex >= len(d.Rows) || columnIndex < 0 || columnIndex >= len(d.Columns) {
		return "", errors.New("katak manzili jadval chegarasidan tashqarida")
	}
	cell := formulaCell{row: rowIndex, col: columnIndex}
	if visiting[cell] {
		return "", fmt.Errorf("aylanma bog‘lanish aniqlandi: %s%d", excelColumnName(columnIndex+1), rowIndex+2)
	}
	column := d.Columns[columnIndex]
	if column.Formula == FormulaSequence {
		return strconv.Itoa(rowIndex + 1), nil
	}
	if column.Formula == FormulaCurrentYearMinus {
		return d.DisplayValueAt(d.Rows[rowIndex], column, rowIndex), nil
	}
	raw := strings.TrimSpace(d.Rows[rowIndex].Values[column.ID])
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, ":s=") && !strings.HasPrefix(lower, ":f=") {
		return d.Rows[rowIndex].Values[column.ID], nil
	}
	visiting[cell] = true
	defer delete(visiting, cell)
	if strings.HasPrefix(lower, ":s=") {
		value, err := scalarQueryDataset(d, strings.TrimSpace(raw[3:]), func(referenceRow, referenceColumn int) (string, error) {
			return d.evaluateValueAt(referenceRow, referenceColumn, visiting)
		})
		if err != nil {
			return "", fmt.Errorf("SQL katak %s%d: %w", excelColumnName(columnIndex+1), rowIndex+2, err)
		}
		return value, nil
	}
	parser := formulaParser{input: strings.TrimSpace(raw[3:]), dataset: d, visiting: visiting}
	value, err := parser.parseExpression()
	if err != nil {
		return "", fmt.Errorf("formula katak %s%d: %w", excelColumnName(columnIndex+1), rowIndex+2, err)
	}
	parser.skipSpaces()
	if parser.position != len(parser.input) {
		return "", fmt.Errorf("formula katak %s%d: %d-belgidan keyingi qism tushunilmadi", excelColumnName(columnIndex+1), rowIndex+2, parser.position+1)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "", errors.New("formula yaroqsiz son hosil qildi")
	}
	return strconv.FormatFloat(value, 'f', -1, 64), nil
}

func ShiftFormula(formula string, rowDelta, columnDelta int) string {
	return ShiftCellExpression(formula, rowDelta, columnDelta)
}

// ShiftCellExpression adjusts relative cell references in :f= and :s= cells.
func ShiftCellExpression(expression string, rowDelta, columnDelta int) string {
	lower := strings.ToLower(strings.TrimSpace(expression))
	if !strings.HasPrefix(lower, ":f=") && !strings.HasPrefix(lower, ":s=") {
		return expression
	}
	return cellReferencePattern.ReplaceAllStringFunc(expression, func(reference string) string {
		parts := cellReferencePattern.FindStringSubmatch(reference)
		column := excelColumnNumber(parts[2])
		row, _ := strconv.Atoi(parts[4])
		if parts[1] == "" {
			column += columnDelta
		}
		if parts[3] == "" {
			row += rowDelta
		}
		if column < 1 || row < 2 {
			return "#REF!"
		}
		return parts[1] + excelColumnName(column) + parts[3] + strconv.Itoa(row)
	})
}

type formulaParser struct {
	input    string
	position int
	dataset  *Dataset
	visiting map[formulaCell]bool
}

func (p *formulaParser) parseExpression() (float64, error) {
	left, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if !p.consume('+') && !p.consume('-') {
			return left, nil
		}
		operator := p.input[p.position-1]
		right, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if operator == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *formulaParser) parseTerm() (float64, error) {
	left, err := p.parseFactor()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if !p.consume('*') && !p.consume('/') {
			return left, nil
		}
		operator := p.input[p.position-1]
		right, err := p.parseFactor()
		if err != nil {
			return 0, err
		}
		if operator == '*' {
			left *= right
		} else {
			if right == 0 {
				return 0, errors.New("nolga bo‘lish mumkin emas")
			}
			left /= right
		}
	}
}

func (p *formulaParser) parseFactor() (float64, error) {
	p.skipSpaces()
	if p.consume('-') {
		value, err := p.parseFactor()
		return -value, err
	}
	if p.consume('+') {
		return p.parseFactor()
	}
	if p.consume('(') {
		value, err := p.parseExpression()
		if err != nil {
			return 0, err
		}
		p.skipSpaces()
		if !p.consume(')') {
			return 0, errors.New("yopuvchi qavs yetishmaydi")
		}
		return value, nil
	}
	if p.position >= len(p.input) {
		return 0, errors.New("formula tugallanmagan")
	}
	if p.input[p.position] == '$' || unicode.IsLetter(rune(p.input[p.position])) {
		return p.parseReference()
	}
	start := p.position
	for p.position < len(p.input) && (p.input[p.position] == '.' || p.input[p.position] >= '0' && p.input[p.position] <= '9') {
		p.position++
	}
	if start == p.position {
		return 0, fmt.Errorf("%d-o‘rinda kutilmagan belgi", p.position+1)
	}
	value, err := strconv.ParseFloat(p.input[start:p.position], 64)
	if err != nil {
		return 0, fmt.Errorf("%q son emas", p.input[start:p.position])
	}
	return value, nil
}

func (p *formulaParser) parseReference() (float64, error) {
	reference := cellReferencePattern.FindString(p.input[p.position:])
	if reference == "" || !strings.HasPrefix(p.input[p.position:], reference) {
		return 0, fmt.Errorf("%d-o‘rindagi katak manzili noto‘g‘ri", p.position+1)
	}
	p.position += len(reference)
	parts := cellReferencePattern.FindStringSubmatch(reference)
	columnIndex := excelColumnNumber(parts[2]) - 1
	rowNumber, _ := strconv.Atoi(parts[4])
	if rowNumber < 2 {
		return 0, fmt.Errorf("%s sarlavha qatoriga murojaat qiladi; birinchi ma’lumot qatori 2", reference)
	}
	value, err := p.dataset.evaluateValueAt(rowNumber-2, columnIndex, p.visiting)
	if err != nil {
		return 0, err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	number, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
	if err != nil {
		return 0, fmt.Errorf("%s katakdagi %q qiymat son emas", reference, value)
	}
	return number, nil
}

func (p *formulaParser) skipSpaces() {
	for p.position < len(p.input) && unicode.IsSpace(rune(p.input[p.position])) {
		p.position++
	}
}

func (p *formulaParser) consume(expected byte) bool {
	if p.position < len(p.input) && p.input[p.position] == expected {
		p.position++
		return true
	}
	return false
}

func excelColumnNumber(name string) int {
	result := 0
	for _, character := range strings.ToUpper(name) {
		if character < 'A' || character > 'Z' {
			return 0
		}
		result = result*26 + int(character-'A'+1)
	}
	return result
}

func excelColumnName(number int) string {
	name := ""
	for number > 0 {
		number--
		name = string(rune('A'+number%26)) + name
		number /= 26
	}
	return name
}
