package datamaster

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const QueryRowLimit = 10000

var selectAllPattern = regexp.MustCompile(`(?i)\bselect\s+(?:[a-z_][a-z0-9_]*\.)?\*`)

type cellValueResolver func(rowIndex, columnIndex int) (string, error)

// QueryDataset runs a read-only SQL query against a temporary table named data.
// Every Data Master column is exposed using its visible name.
func QueryDataset(dataset *Dataset, query string) (Table, error) {
	return queryDataset(dataset, query, dataset.EvaluateValueAt)
}

func queryDataset(dataset *Dataset, query string, resolve cellValueResolver) (Table, error) {
	query = strings.TrimSpace(query)
	query = strings.TrimSuffix(query, ";")
	if query == "" {
		return Table{}, errors.New("SQL so‘rovini kiriting")
	}
	if strings.Contains(query, ";") {
		return Table{}, errors.New("bitta so‘rovga ruxsat beriladi")
	}
	parts := strings.Fields(query)
	if len(parts) == 0 || (strings.ToLower(parts[0]) != "select" && strings.ToLower(parts[0]) != "with") {
		return Table{}, errors.New("faqat SELECT yoki WITH ... SELECT so‘rovlari mumkin")
	}

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return Table{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	definitions := make([]string, 0, len(dataset.Columns))
	for _, column := range dataset.Columns {
		definitions = append(definitions, quoteIdentifier(column.Name)+" TEXT")
	}
	if len(definitions) == 0 {
		return Table{}, errors.New("so‘rov uchun kamida bitta ustun kerak")
	}
	if _, err = db.Exec("CREATE TABLE data (" + strings.Join(definitions, ",") + ")"); err != nil {
		return Table{}, fmt.Errorf("vaqtinchalik jadval yaratish: %w", err)
	}

	placeholders := make([]string, len(dataset.Columns))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	insertSQL := "INSERT INTO data VALUES (" + strings.Join(placeholders, ",") + ")"
	tx, err := db.Begin()
	if err != nil {
		return Table{}, err
	}
	statement, err := tx.Prepare(insertSQL)
	if err != nil {
		_ = tx.Rollback()
		return Table{}, err
	}
	for rowIndex, row := range dataset.Rows {
		values := make([]any, len(dataset.Columns))
		for columnIndex, column := range dataset.Columns {
			raw := strings.TrimSpace(row.Values[column.ID])
			if strings.HasPrefix(strings.ToLower(raw), ":s=") {
				values[columnIndex] = ""
			} else {
				values[columnIndex] = dataset.DisplayValueAt(row, column, rowIndex)
			}
		}
		if _, err = statement.Exec(values...); err != nil {
			_ = statement.Close()
			_ = tx.Rollback()
			return Table{}, err
		}
	}
	_ = statement.Close()
	if err = tx.Commit(); err != nil {
		return Table{}, err
	}
	if _, err = db.Exec("PRAGMA query_only=ON"); err != nil {
		return Table{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	boundQuery, arguments, err := bindSQLCellReferences(dataset, query, resolve)
	if err != nil {
		return Table{}, err
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SELECT * FROM (%s) LIMIT %d", boundQuery, QueryRowLimit), arguments...)
	if err != nil {
		return Table{}, fmt.Errorf("SQL: %w", err)
	}
	defer rows.Close()
	headers, err := rows.Columns()
	if err != nil {
		return Table{}, err
	}
	result := Table{Source: "SQL", Headers: headers}
	for rows.Next() {
		raw := make([]any, len(headers))
		targets := make([]any, len(headers))
		for i := range raw {
			targets[i] = &raw[i]
		}
		if err = rows.Scan(targets...); err != nil {
			return Table{}, err
		}
		values := make([]string, len(headers))
		for i, value := range raw {
			values[i] = queryValueString(value)
		}
		result.Rows = append(result.Rows, values)
	}
	if err = rows.Err(); err != nil {
		return Table{}, err
	}
	return result, nil
}

// ScalarQueryDataset requires exactly one row and one column.
func ScalarQueryDataset(dataset *Dataset, query string) (string, error) {
	return scalarQueryDataset(dataset, query, dataset.EvaluateValueAt)
}

func scalarQueryDataset(dataset *Dataset, query string, resolve cellValueResolver) (string, error) {
	if selectAllPattern.MatchString(query) {
		return "", errors.New("katak SQL buyrug‘ida SELECT * mumkin emas; natija bitta katakka yozilishi uchun kerakli bitta ustunni aniq ko‘rsating")
	}
	result, err := queryDataset(dataset, query, resolve)
	if err != nil {
		return "", err
	}
	if len(result.Headers) != 1 {
		return "", fmt.Errorf("so‘rov bitta ustun qaytarishi kerak, ammo %d ta ustun qaytdi; SELECT * o‘rniga kerakli bitta ustunni yozing", len(result.Headers))
	}
	if len(result.Rows) == 0 {
		return "", errors.New("so‘rov hech qanday qator qaytarmadi; WHERE shartini tekshiring")
	}
	if len(result.Rows) != 1 {
		return "", fmt.Errorf("so‘rov bitta qator qaytarishi kerak, ammo %d ta qator qaytdi; WHERE shartini aniqroq yozing", len(result.Rows))
	}
	if len(result.Rows[0]) != 1 {
		return "", errors.New("SQL natijasining tuzilishi noto‘g‘ri")
	}
	return result.Rows[0][0], nil
}

func bindSQLCellReferences(dataset *Dataset, query string, resolve cellValueResolver) (string, []any, error) {
	var result strings.Builder
	arguments := make([]any, 0)
	var quote byte
	bracketed := false
	for index := 0; index < len(query); {
		character := query[index]
		if bracketed {
			result.WriteByte(character)
			index++
			if character == ']' {
				bracketed = false
			}
			continue
		}
		if quote != 0 {
			result.WriteByte(character)
			index++
			if character == quote {
				if index < len(query) && query[index] == quote {
					result.WriteByte(query[index])
					index++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch character {
		case '\'', '"', '`':
			quote = character
			result.WriteByte(character)
			index++
			continue
		case '[':
			bracketed = true
			result.WriteByte(character)
			index++
			continue
		}
		if character != '$' {
			result.WriteByte(character)
			index++
			continue
		}
		start := index
		index++
		columnStart := index
		for index < len(query) && ((query[index] >= 'a' && query[index] <= 'z') || (query[index] >= 'A' && query[index] <= 'Z')) {
			index++
		}
		if columnStart == index {
			result.WriteByte('$')
			continue
		}
		columnName := query[columnStart:index]
		if index < len(query) && query[index] == '$' {
			index++
		}
		rowStart := index
		for index < len(query) && query[index] >= '0' && query[index] <= '9' {
			index++
		}
		if rowStart == index {
			result.WriteString(query[start:index])
			continue
		}
		rowNumber, _ := strconv.Atoi(query[rowStart:index])
		columnNumber := excelColumnNumber(columnName)
		if rowNumber < 2 {
			return "", nil, fmt.Errorf("SQL katak murojaati $%s%d sarlavha qatorini ko‘rsatmoqda; birinchi ma’lumot qatori 2", columnName, rowNumber)
		}
		rowIndex, columnIndex := rowNumber-2, columnNumber-1
		if rowIndex < 0 || rowIndex >= len(dataset.Rows) || columnIndex < 0 || columnIndex >= len(dataset.Columns) {
			return "", nil, fmt.Errorf("SQL katak murojaati $%s%d jadval chegarasidan tashqarida", columnName, rowNumber)
		}
		value, err := resolve(rowIndex, columnIndex)
		if err != nil {
			return "", nil, fmt.Errorf("$%s%d qiymatini olish: %w", columnName, rowNumber, err)
		}
		result.WriteByte('?')
		arguments = append(arguments, sqliteParameterValue(value))
	}
	return result.String(), arguments, nil
}

func sqliteParameterValue(value string) any {
	trimmed := strings.TrimSpace(value)
	if integer, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return integer
	}
	if number, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return number
	}
	return value
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func queryValueString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case []byte:
		return string(typed)
	case time.Time:
		return typed.Format(time.RFC3339)
	default:
		return fmt.Sprint(typed)
	}
}
