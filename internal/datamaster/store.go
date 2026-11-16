package datamaster

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db       *sql.DB
	draftDir string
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
	return openAt(filepath.Join(base, "FutsugaOffice"))
}

func openAt(base string) (*Store, error) {
	draftDir := filepath.Join(base, "drafts")
	if err := os.MkdirAll(draftDir, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(base, "data-master.db"))
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA foreign_keys=ON;
		PRAGMA synchronous=FULL;
		CREATE TABLE IF NOT EXISTS dm_databases (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS dm_columns (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			database_id INTEGER NOT NULL REFERENCES dm_databases(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			position INTEGER NOT NULL,
			formula TEXT NOT NULL DEFAULT '',
			source_column_id INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE IF NOT EXISTS dm_rows (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			database_id INTEGER NOT NULL REFERENCES dm_databases(id) ON DELETE CASCADE,
			position INTEGER NOT NULL,
			values_json TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_dm_columns_database ON dm_columns(database_id, position);
		CREATE INDEX IF NOT EXISTS idx_dm_rows_database ON dm_rows(database_id, position);
	`); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, draftDir: draftDir}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Create(name string, columnCount int) (*Dataset, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("baza nomini kiriting")
	}
	if columnCount < 0 || columnCount > 500 {
		return nil, errors.New("ustunlar soni 0 dan 500 gacha bo‘lsin")
	}
	now := time.Now()
	result, err := s.db.Exec(`INSERT INTO dm_databases(name, created_at, updated_at) VALUES(?, ?, ?)`, name, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("baza yaratilmadi: %w", err)
	}
	id, _ := result.LastInsertId()
	dataset := &Dataset{Database: Database{ID: id, Name: name, CreatedAt: now, UpdatedAt: now}}
	for i := 0; i < columnCount; i++ {
		dataset.AddColumn(fmt.Sprintf("Ustun %d", i+1))
	}
	if err := s.Save(dataset); err != nil {
		return nil, err
	}
	return dataset, nil
}

func (s *Store) List() ([]Database, error) {
	rows, err := s.db.Query(`SELECT d.id, d.name, d.created_at, d.updated_at,
		(SELECT COUNT(*) FROM dm_rows r WHERE r.database_id=d.id)
		FROM dm_databases d ORDER BY d.updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Database
	for rows.Next() {
		var item Database
		var created, updated string
		if err := rows.Scan(&item.ID, &item.Name, &created, &updated, &item.RowCount); err != nil {
			return nil, err
		}
		item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		item.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) Load(id int64) (*Dataset, error) {
	var dataset Dataset
	var created, updated string
	if err := s.db.QueryRow(`SELECT id, name, created_at, updated_at FROM dm_databases WHERE id=?`, id).
		Scan(&dataset.Database.ID, &dataset.Database.Name, &created, &updated); err != nil {
		return nil, err
	}
	dataset.Database.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	dataset.Database.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)

	columns, err := s.db.Query(`SELECT id, name, position, formula, source_column_id FROM dm_columns WHERE database_id=? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	for columns.Next() {
		var column Column
		if err := columns.Scan(&column.ID, &column.Name, &column.Position, &column.Formula, &column.SourceColumnID); err != nil {
			columns.Close()
			return nil, err
		}
		dataset.Columns = append(dataset.Columns, column)
	}
	columns.Close()

	rows, err := s.db.Query(`SELECT id, position, values_json FROM dm_rows WHERE database_id=? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row Row
		var raw string
		if err := rows.Scan(&row.ID, &row.Position, &raw); err != nil {
			return nil, err
		}
		row.Values = map[int64]string{}
		if err := json.Unmarshal([]byte(raw), &row.Values); err != nil {
			return nil, err
		}
		dataset.Rows = append(dataset.Rows, row)
	}
	return &dataset, rows.Err()
}

func (s *Store) Save(dataset *Dataset) error {
	if dataset == nil || dataset.Database.ID == 0 {
		return errors.New("saqlanadigan baza aniqlanmadi")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	rollback := func(cause error) error { _ = tx.Rollback(); return cause }
	if _, err = tx.Exec(`DELETE FROM dm_rows WHERE database_id=?`, dataset.Database.ID); err != nil {
		return rollback(err)
	}
	if _, err = tx.Exec(`DELETE FROM dm_columns WHERE database_id=?`, dataset.Database.ID); err != nil {
		return rollback(err)
	}

	oldToNew := map[int64]int64{}
	oldSources := map[int64]int64{}
	for i := range dataset.Columns {
		column := &dataset.Columns[i]
		oldID := column.ID
		oldSources[oldID] = column.SourceColumnID
		result, err := tx.Exec(`INSERT INTO dm_columns(database_id, name, position, formula, source_column_id) VALUES(?, ?, ?, ?, 0)`, dataset.Database.ID, column.Name, i, column.Formula)
		if err != nil {
			return rollback(err)
		}
		newID, _ := result.LastInsertId()
		oldToNew[oldID] = newID
		column.ID = newID
		column.Position = i
	}
	for i := range dataset.Columns {
		column := &dataset.Columns[i]
		oldSource := oldSources[keyForNewID(oldToNew, column.ID)]
		column.SourceColumnID = oldToNew[oldSource]
		if _, err := tx.Exec(`UPDATE dm_columns SET source_column_id=? WHERE id=?`, column.SourceColumnID, column.ID); err != nil {
			return rollback(err)
		}
	}
	for i := range dataset.Rows {
		row := &dataset.Rows[i]
		values := map[int64]string{}
		for oldID, value := range row.Values {
			if newID, ok := oldToNew[oldID]; ok {
				values[newID] = value
			}
		}
		raw, err := json.Marshal(values)
		if err != nil {
			return rollback(err)
		}
		result, err := tx.Exec(`INSERT INTO dm_rows(database_id, position, values_json) VALUES(?, ?, ?)`, dataset.Database.ID, i, string(raw))
		if err != nil {
			return rollback(err)
		}
		row.ID, _ = result.LastInsertId()
		row.Position = i
		row.Values = values
	}
	now := time.Now()
	if _, err = tx.Exec(`UPDATE dm_databases SET name=?, updated_at=? WHERE id=?`, dataset.Database.Name, now.Format(time.RFC3339Nano), dataset.Database.ID); err != nil {
		return rollback(err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	dataset.Database.UpdatedAt = now
	return s.ClearDraft(dataset.Database.ID)
}

func keyForNewID(mapping map[int64]int64, newID int64) int64 {
	for oldID, candidate := range mapping {
		if candidate == newID {
			return oldID
		}
	}
	return 0
}

func (s *Store) draftPath(id int64) string {
	return filepath.Join(s.draftDir, fmt.Sprintf("%d.json", id))
}

func (s *Store) WriteDraft(dataset *Dataset) error {
	data, err := json.Marshal(dataset)
	if err != nil {
		return err
	}
	path := s.draftPath(dataset.Database.ID)
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	file, err := os.OpenFile(temporary, os.O_RDWR, 0o600)
	if err == nil {
		err = file.Sync()
		_ = file.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func (s *Store) LoadDraft(id int64) (*Dataset, error) {
	data, err := os.ReadFile(s.draftPath(id))
	if err != nil {
		return nil, err
	}
	var dataset Dataset
	if err := json.Unmarshal(data, &dataset); err != nil {
		return nil, err
	}
	return &dataset, nil
}

func (s *Store) HasDraft(id int64) bool {
	_, err := os.Stat(s.draftPath(id))
	return err == nil
}

func (s *Store) ClearDraft(id int64) error {
	err := os.Remove(s.draftPath(id))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s *Store) Rename(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("baza nomini kiriting")
	}
	result, err := s.db.Exec(`UPDATE dm_databases SET name=?, updated_at=? WHERE id=?`, name, time.Now().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return errors.New("baza topilmadi")
	}
	if s.HasDraft(id) {
		draft, err := s.LoadDraft(id)
		if err != nil {
			return err
		}
		draft.Database.Name = name
		return s.WriteDraft(draft)
	}
	return nil
}

func (s *Store) Duplicate(id int64, name string) (*Dataset, error) {
	var source *Dataset
	var err error
	if s.HasDraft(id) {
		source, err = s.LoadDraft(id)
	} else {
		source, err = s.Load(id)
	}
	if err != nil {
		return nil, err
	}
	target, err := s.Create(name, 0)
	if err != nil {
		return nil, err
	}
	idMap := map[int64]int64{}
	var computed []Column
	for _, column := range source.Columns {
		if column.Formula == FormulaCurrentYearMinus {
			computed = append(computed, column)
			continue
		}
		newID := target.AddColumn(column.Name)
		newColumn := target.ColumnByID(newID)
		if newColumn != nil {
			newColumn.Formula = column.Formula
		}
		idMap[column.ID] = newID
	}
	for _, column := range computed {
		idMap[column.ID] = target.AddComputedColumn(column.Name, idMap[column.SourceColumnID])
	}
	for _, row := range source.Rows {
		values := map[int64]string{}
		for oldID, value := range row.Values {
			if newID, ok := idMap[oldID]; ok {
				values[newID] = value
			}
		}
		target.AddRow(values)
	}
	if err := s.Save(target); err != nil {
		_, _ = s.db.Exec(`DELETE FROM dm_databases WHERE id=?`, target.Database.ID)
		return nil, err
	}
	return target, nil
}

func (s *Store) Delete(id int64) error {
	result, err := s.db.Exec(`DELETE FROM dm_databases WHERE id=?`, id)
	if err != nil {
		return err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return errors.New("baza topilmadi")
	}
	return s.ClearDraft(id)
}

func (s *Store) CompatibleDatabases(dataset *Dataset) ([]Database, error) {
	items, err := s.List()
	if err != nil {
		return nil, err
	}
	expected := SchemaSignature(dataset.Columns)
	var compatible []Database
	for _, item := range items {
		if item.ID == dataset.Database.ID {
			continue
		}
		other, err := s.Load(item.ID)
		if err == nil && equalStrings(expected, SchemaSignature(other.Columns)) {
			compatible = append(compatible, item)
		}
	}
	sort.SliceStable(compatible, func(i, j int) bool { return compatible[i].Name < compatible[j].Name })
	return compatible, nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
