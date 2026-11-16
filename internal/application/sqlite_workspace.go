package application

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"inviprog.uz/futsuga-office/internal/datamaster"
)

func (u *UI) showSQLiteWorkspace() {
	u.setSidebarVisible(false)
	path := widget.NewEntry()
	path.SetPlaceHolder("SQLite fayli tanlanmagan")
	path.Disable()
	query := widget.NewMultiLineEntry()
	query.SetPlaceHolder("SELECT * FROM jadval WHERE ...")
	query.SetMinRowsVisible(8)
	tables := container.NewVBox(widget.NewLabel("SQLite faylini tanlang"))
	resultArea := container.NewMax(widget.NewLabel("So‘rov natijasi shu yerda ko‘rinadi."))
	status := widget.NewLabel("Faqat o‘qish rejimi • 3 soniya • 10 000 qator")

	var run func()
	loadTables := func(file string) {
		path.SetText(file)
		items, err := datamaster.SQLiteTables(file)
		if err != nil {
			dialog.ShowError(err, u.window)
			return
		}
		tables.RemoveAll()
		if len(items) == 0 {
			tables.Add(widget.NewLabel("Jadval yoki view topilmadi"))
		}
		for _, item := range items {
			name := item
			button := widget.NewButtonWithIcon(name, theme.StorageIcon(), func() {
				query.SetText("SELECT * FROM " + quoteSQLiteName(name))
			})
			tables.Add(button)
		}
		tables.Refresh()
		status.SetText(fmt.Sprintf("%d ta jadval/view • faqat o‘qish", len(items)))
	}
	choose := widget.NewButtonWithIcon("SQLite faylini tanlash", theme.FolderOpenIcon(), func() {
		pickFile(u.window, []string{".db", ".sqlite", ".sqlite3"}, loadTables)
	})
	runButton := widget.NewButtonWithIcon("So‘rovni bajarish", theme.MediaPlayIcon(), func() { run() })
	runButton.Importance = widget.HighImportance
	run = func() {
		if strings.TrimSpace(path.Text) == "" {
			dialog.ShowInformation("Fayl tanlanmagan", "Avval SQLite faylini tanlang.", u.window)
			return
		}
		var result datamaster.Table
		u.runTask(u.window, "SQLite so‘rovi bajarilmoqda", func() (string, error) {
			var err error
			result, err = datamaster.QuerySQLiteFile(path.Text, query.Text)
			return "", err
		}, func(string) {
			resultArea.RemoveAll()
			resultArea.Add(u.sqliteResultView(result))
			resultArea.Refresh()
			status.SetText(fmt.Sprintf("Natija: %d qator • %d ustun", len(result.Rows), len(result.Headers)))
		})
	}
	query.OnSubmitted = func(string) { run() }

	left := container.NewBorder(
		container.NewVBox(heading("SQLite ish maydoni"), choose, path, widget.NewSeparator(), widget.NewLabelWithStyle("Jadvallar", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})),
		nil, nil, nil, container.NewVScroll(tables),
	)
	rightTop := container.NewBorder(nil, nil, nil, runButton, query)
	right := container.NewBorder(rightTop, status, nil, nil, resultArea)
	split := container.NewHSplit(left, right)
	split.Offset = 0.24
	u.setPage(split)
}

func (u *UI) sqliteResultView(result datamaster.Table) fyne.CanvasObject {
	if len(result.Headers) == 0 {
		return widget.NewLabel("Natija bo‘sh.")
	}
	table := widget.NewTable(
		func() (int, int) { return len(result.Rows) + 1, len(result.Headers) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.TableCellID, object fyne.CanvasObject) {
			label := object.(*widget.Label)
			label.TextStyle = fyne.TextStyle{Bold: id.Row == 0}
			if id.Row == 0 {
				label.SetText(result.Headers[id.Col])
			} else if id.Col < len(result.Rows[id.Row-1]) {
				label.SetText(result.Rows[id.Row-1][id.Col])
			} else {
				label.SetText("")
			}
		},
	)
	table.StickyRowCount = 1
	for index, header := range result.Headers {
		width := float32(len([]rune(header))*9 + 50)
		if width < 120 {
			width = 120
		}
		if width > 360 {
			width = 360
		}
		table.SetColumnWidth(index, width)
	}
	copyResult := widget.NewButtonWithIcon("Nusxalash", theme.ContentCopyIcon(), func() {
		lines := []string{strings.Join(result.Headers, "\t")}
		for _, row := range result.Rows {
			lines = append(lines, strings.Join(row, "\t"))
		}
		u.window.Clipboard().SetContent(strings.Join(lines, "\n"))
	})
	saveResult := widget.NewButtonWithIcon("Data Master bazasi sifatida saqlash", theme.DocumentSaveIcon(), func() {
		u.saveSQLiteResult(result)
	})
	return container.NewBorder(container.NewHBox(copyResult, saveResult), nil, nil, nil, table)
}

func (u *UI) saveSQLiteResult(result datamaster.Table) {
	name := widget.NewEntry()
	name.SetPlaceHolder("Yangi baza nomi")
	dialog.NewForm("SQL natijasini saqlash", "Saqlash", "Bekor qilish", []*widget.FormItem{
		widget.NewFormItem("Baza nomi", name),
	}, func(ok bool) {
		if !ok {
			return
		}
		dataset, err := u.dataStore.Create(name.Text, 0)
		if err != nil {
			dialog.ShowError(err, u.window)
			return
		}
		plan, err := datamaster.PrepareImport(dataset, []datamaster.Table{result})
		if err == nil {
			err = u.dataStore.Save(plan.Result)
		}
		if err != nil {
			_ = u.dataStore.Delete(dataset.Database.ID)
			dialog.ShowError(err, u.window)
			return
		}
		dialog.ShowInformation("Saqlandi", "SQL natijasi Data Master bazasiga saqlandi.", u.window)
	}, u.window).Show()
}

func quoteSQLiteName(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}
