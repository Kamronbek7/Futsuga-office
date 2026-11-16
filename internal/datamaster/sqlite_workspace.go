package datamaster

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func SQLiteTables(path string) ([]string, error) {
	db, err := openSQLiteReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}

func QuerySQLiteFile(path, query string) (Table, error) {
	query = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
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
	db, err := openSQLiteReadOnly(path)
	if err != nil {
		return Table{}, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SELECT * FROM (%s) LIMIT %d", query, QueryRowLimit))
	if err != nil {
		return Table{}, err
	}
	defer rows.Close()
	headers, err := rows.Columns()
	if err != nil {
		return Table{}, err
	}
	result := Table{Source: path, Headers: headers}
	for rows.Next() {
		raw := make([]any, len(headers))
		targets := make([]any, len(headers))
		for i := range raw {
			targets[i] = &raw[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return Table{}, err
		}
		values := make([]string, len(headers))
		for i, value := range raw {
			values[i] = queryValueString(value)
		}
		result.Rows = append(result.Rows, values)
	}
	return result, rows.Err()
}

func openSQLiteReadOnly(path string) (*sql.DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("SQLite faylini tanlang")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA query_only=ON"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
