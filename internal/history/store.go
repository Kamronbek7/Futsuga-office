package history

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Item struct {
	ID        int64
	Action    string
	Title     string
	Inputs    []string
	Output    string
	Kind      string
	CreatedAt time.Time
	Success   bool
	Message   string
}

type Store struct {
	db *sql.DB
}

func Open() (*Store, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return nil, err
		}
	}
	dir := filepath.Join(base, "FutsugaOffice")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "history.db"))
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`
		PRAGMA journal_mode=WAL;
		CREATE TABLE IF NOT EXISTS operations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			action TEXT NOT NULL,
			title TEXT NOT NULL,
			inputs_json TEXT NOT NULL,
			output TEXT NOT NULL,
			kind TEXT NOT NULL,
			created_at TEXT NOT NULL,
			success INTEGER NOT NULL,
			message TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS idx_operations_created_at ON operations(created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_operations_kind ON operations(kind);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Add(item Item) error {
	inputs, err := json.Marshal(item.Inputs)
	if err != nil {
		return err
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	_, err = s.db.Exec(`INSERT INTO operations
		(action, title, inputs_json, output, kind, created_at, success, message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		item.Action, item.Title, string(inputs), item.Output, item.Kind,
		item.CreatedAt.Format(time.RFC3339Nano), item.Success, item.Message)
	return err
}

func (s *Store) Recent(limit int, kind string) ([]Item, error) {
	if limit <= 0 {
		limit = 20
	}
	query := `SELECT id, action, title, inputs_json, output, kind, created_at, success, message
		FROM operations`
	args := []any{}
	if kind != "" {
		query += ` WHERE kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []Item
	for rows.Next() {
		var item Item
		var inputs, created string
		if err := rows.Scan(&item.ID, &item.Action, &item.Title, &inputs, &item.Output,
			&item.Kind, &created, &item.Success, &item.Message); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(inputs), &item.Inputs)
		item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM operations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("tarix yozuvi topilmadi")
	}
	return err
}
