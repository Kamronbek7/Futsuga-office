package datamaster

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const FormulaCurrentYearMinus = "current_year_minus"
const FormulaSequence = "sequence"

type Database struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	RowCount  int       `json:"row_count,omitempty"`
}

type Column struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Position       int    `json:"position"`
	Formula        string `json:"formula,omitempty"`
	SourceColumnID int64  `json:"source_column_id,omitempty"`
}

type Row struct {
	ID       int64            `json:"id"`
	Position int              `json:"position"`
	Values   map[int64]string `json:"values"`
}

type Dataset struct {
	Database Database `json:"database"`
	Columns  []Column `json:"columns"`
	Rows     []Row    `json:"rows"`
	nextID   int64
}

type Filter struct {
	ColumnID int64
	Query    string
}

func (d *Dataset) ensureNextID() {
	if d.nextID == 0 {
		d.nextID = -1
		for _, column := range d.Columns {
			if column.ID <= d.nextID {
				d.nextID = column.ID - 1
			}
		}
		for _, row := range d.Rows {
			if row.ID <= d.nextID {
				d.nextID = row.ID - 1
			}
		}
	}
}

func (d *Dataset) newTemporaryID() int64 {
	d.ensureNextID()
	id := d.nextID
	d.nextID--
	return id
}

func (d *Dataset) AddColumn(name string) int64 {
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("Ustun %d", len(d.Columns)+1)
	}
	id := d.newTemporaryID()
	column := Column{ID: id, Name: name, Position: len(d.Columns)}
	if normalize(name) == "t/r" {
		column.Formula = FormulaSequence
	}
	d.Columns = append(d.Columns, column)
	return id
}

func (d *Dataset) AddComputedColumn(name string, sourceID int64) int64 {
	id := d.AddColumn(name)
	for i := range d.Columns {
		if d.Columns[i].ID == id {
			d.Columns[i].Formula = FormulaCurrentYearMinus
			d.Columns[i].SourceColumnID = sourceID
			break
		}
	}
	return id
}

func (d *Dataset) AddRow(values map[int64]string) int64 {
	if values == nil {
		values = map[int64]string{}
	}
	id := d.newTemporaryID()
	d.Rows = append(d.Rows, Row{ID: id, Position: len(d.Rows), Values: values})
	return id
}

func (d *Dataset) DeleteRow(index int) bool {
	if index < 0 || index >= len(d.Rows) {
		return false
	}
	d.Rows = append(d.Rows[:index], d.Rows[index+1:]...)
	for i := range d.Rows {
		d.Rows[i].Position = i
	}
	return true
}

func (d *Dataset) ColumnByID(id int64) *Column {
	for i := range d.Columns {
		if d.Columns[i].ID == id {
			return &d.Columns[i]
		}
	}
	return nil
}

func (d *Dataset) MoveColumn(index, offset int) bool {
	target := index + offset
	if index < 0 || index >= len(d.Columns) || target < 0 || target >= len(d.Columns) {
		return false
	}
	d.Columns[index], d.Columns[target] = d.Columns[target], d.Columns[index]
	for i := range d.Columns {
		d.Columns[i].Position = i
	}
	return true
}

func (d *Dataset) DeleteColumn(index int) bool {
	if index < 0 || index >= len(d.Columns) {
		return false
	}
	removedID := d.Columns[index].ID
	d.Columns = append(d.Columns[:index], d.Columns[index+1:]...)
	for i := range d.Columns {
		d.Columns[i].Position = i
		if d.Columns[i].SourceColumnID == removedID {
			d.Columns[i].Formula = ""
			d.Columns[i].SourceColumnID = 0
		}
	}
	for i := range d.Rows {
		delete(d.Rows[i].Values, removedID)
	}
	return true
}

func (d *Dataset) DisplayValue(row Row, column Column) string {
	return d.DisplayValueAt(row, column, row.Position)
}

func (d *Dataset) DisplayValueAt(row Row, column Column, displayIndex int) string {
	if column.Formula == FormulaSequence {
		return strconv.Itoa(displayIndex + 1)
	}
	if column.Formula != FormulaCurrentYearMinus {
		raw := strings.TrimSpace(row.Values[column.ID])
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, ":f=") || strings.HasPrefix(lower, ":s=") {
			columnIndex := -1
			for index := range d.Columns {
				if d.Columns[index].ID == column.ID {
					columnIndex = index
					break
				}
			}
			if columnIndex >= 0 {
				value, err := d.EvaluateValueAt(row.Position, columnIndex)
				if err != nil {
					return "#XATO!"
				}
				return value
			}
		}
		return row.Values[column.ID]
	}
	source := strings.TrimSpace(row.Values[column.SourceColumnID])
	value, err := strconv.Atoi(source)
	if err != nil || value <= 0 {
		return ""
	}
	return strconv.Itoa(time.Now().Year() - value)
}

func (d *Dataset) RenameColumn(id int64, name string) bool {
	column := d.ColumnByID(id)
	if column == nil || strings.TrimSpace(name) == "" {
		return false
	}
	column.Name = strings.TrimSpace(name)
	if normalize(column.Name) == "t/r" {
		column.Formula = FormulaSequence
		column.SourceColumnID = 0
		for i := range d.Rows {
			delete(d.Rows[i].Values, column.ID)
		}
	} else if column.Formula == FormulaSequence {
		column.Formula = ""
	}
	return true
}

func (d *Dataset) FilterRows(filters map[int64]string) []int {
	result := make([]int, 0, len(d.Rows))
	for rowIndex, row := range d.Rows {
		matches := true
		for columnID, query := range filters {
			query = strings.ToLower(strings.TrimSpace(query))
			if query == "" {
				continue
			}
			column := d.ColumnByID(columnID)
			if column == nil || !strings.Contains(strings.ToLower(d.DisplayValue(row, *column)), query) {
				matches = false
				break
			}
		}
		if matches {
			result = append(result, rowIndex)
		}
	}
	return result
}

func (d *Dataset) Clone() *Dataset {
	copyDataset := &Dataset{Database: d.Database, Columns: append([]Column(nil), d.Columns...), nextID: d.nextID}
	copyDataset.Rows = make([]Row, len(d.Rows))
	for i, row := range d.Rows {
		values := make(map[int64]string, len(row.Values))
		for key, value := range row.Values {
			values[key] = value
		}
		copyDataset.Rows[i] = Row{ID: row.ID, Position: row.Position, Values: values}
	}
	return copyDataset
}

func NormalizedColumnNames(columns []Column) []string {
	result := make([]string, 0, len(columns))
	for _, column := range columns {
		result = append(result, normalize(column.Name))
	}
	sort.Strings(result)
	return result
}

func SchemaSignature(columns []Column) []string {
	byID := map[int64]string{}
	for _, column := range columns {
		byID[column.ID] = normalize(column.Name)
	}
	result := make([]string, 0, len(columns))
	for _, column := range columns {
		signature := normalize(column.Name) + "|" + column.Formula
		if column.Formula != "" {
			signature += "|" + byID[column.SourceColumnID]
		}
		result = append(result, signature)
	}
	sort.Strings(result)
	return result
}

func normalize(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}
