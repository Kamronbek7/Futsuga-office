package datamaster

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestStoreDraftSaveAndReload(t *testing.T) {
	store, err := openAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dataset, err := store.Create("Xodimlar", 2)
	if err != nil {
		t.Fatal(err)
	}
	dataset.Columns[0].Name = "Ism"
	dataset.Columns[1].Name = "Tug‘ilgan yil"
	dataset.AddRow(map[int64]string{dataset.Columns[0].ID: "Ali", dataset.Columns[1].ID: "2000"})
	dataset.AddComputedColumn("Yosh", dataset.Columns[1].ID)
	if err := store.WriteDraft(dataset); err != nil {
		t.Fatal(err)
	}
	if !store.HasDraft(dataset.Database.ID) {
		t.Fatal("draft yozilmadi")
	}
	draft, err := store.LoadDraft(dataset.Database.ID)
	if err != nil || len(draft.Rows) != 1 {
		t.Fatalf("draft tiklanmadi: %v", err)
	}
	if err := store.Save(draft); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(dataset.Database.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.DisplayValue(loaded.Rows[0], loaded.Columns[2]); got == "" {
		t.Fatal("hisoblanadigan yosh bo‘sh")
	}
	if store.HasDraft(dataset.Database.ID) {
		t.Fatal("saqlangandan keyin draft o‘chmadi")
	}
}

func TestPrepareImportRequiresExplicitDuplicateChoice(t *testing.T) {
	dataset := &Dataset{}
	nameID := dataset.AddColumn("Ism")
	dataset.AddRow(map[int64]string{nameID: "Ali"})
	plan, err := PrepareImport(dataset, []Table{{Headers: []string{"Ism"}, Rows: [][]string{{"Ali"}, {"Vali"}, {"Vali"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.DuplicateRows != 2 || plan.AddedRows != 1 {
		t.Fatalf("dublikat hisoblash noto‘g‘ri: duplicate=%d added=%d", plan.DuplicateRows, plan.AddedRows)
	}
	plan.IncludeDuplicates()
	if len(plan.Result.Rows) != 4 {
		t.Fatalf("tasdiqlangan dublikatlar qo‘shilmadi: %d", len(plan.Result.Rows))
	}
}

func TestSequenceColumnIgnoresImportedValuesAndRenumbers(t *testing.T) {
	dataset := &Dataset{}
	plan, err := PrepareImport(dataset, []Table{
		{Headers: []string{"T/r", "Ism"}, Rows: [][]string{{"99", "Ali"}, {"44", "Vali"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Result.Columns) != 2 || plan.Result.Columns[0].Formula != FormulaSequence {
		t.Fatalf("T/r hisoblanadigan ustunga aylanmadi: %#v", plan.Result.Columns)
	}
	if got := plan.Result.DisplayValueAt(plan.Result.Rows[1], plan.Result.Columns[0], 0); got != "1" {
		t.Fatalf("T/r ko‘rinish tartibida qayta raqamlanmadi: %s", got)
	}
}

func TestDuplicateDatabase(t *testing.T) {
	store, err := openAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	source, err := store.Create("Xodimlar", 1)
	if err != nil {
		t.Fatal(err)
	}
	source.Columns[0].Name = "Ism"
	source.AddRow(map[int64]string{source.Columns[0].ID: "Ali"})
	if err := store.Save(source); err != nil {
		t.Fatal(err)
	}
	copyDataset, err := store.Duplicate(source.Database.ID, "Xodimlar — nusxa")
	if err != nil {
		t.Fatal(err)
	}
	if len(copyDataset.Rows) != 1 || copyDataset.Rows[0].Values[copyDataset.Columns[0].ID] != "Ali" {
		t.Fatalf("baza nusxasi noto‘g‘ri: %#v", copyDataset)
	}
}

func TestExcelExportUsesTimesNewRoman14(t *testing.T) {
	dataset := &Dataset{}
	id := dataset.AddColumn("Ism")
	dataset.AddRow(map[int64]string{id: "Ali"})
	output := filepath.Join(t.TempDir(), "xodimlar.xlsx")
	if err := ExportXLSX(dataset, []int{0}, nil, output); err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenFile(output)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	styleID, err := book.GetCellStyle("Ma’lumotlar", "A2")
	if err != nil {
		t.Fatal(err)
	}
	style, err := book.GetStyle(styleID)
	if err != nil {
		t.Fatal(err)
	}
	if style.Font == nil || style.Font.Family != "Times New Roman" || style.Font.Size != 14 {
		t.Fatalf("kutilmagan shrift: %#v", style.Font)
	}
	if style.Alignment == nil || style.Alignment.Horizontal != "center" || !style.Alignment.WrapText {
		t.Fatalf("kutilmagan tekislash: %#v", style.Alignment)
	}
}
