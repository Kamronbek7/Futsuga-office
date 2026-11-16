package application

import (
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"inviprog.uz/futsuga-office/internal/datamaster"
	"inviprog.uz/futsuga-office/internal/history"
	"inviprog.uz/futsuga-office/internal/operations"
)

type dataEditor struct {
	ui              *UI
	dataset         *datamaster.Dataset
	table           *widget.Table
	visible         []int64
	filtered        []int
	filters         map[int64]string
	valueFilters    map[int64]map[string]struct{}
	selectedRow     int
	selectedCol     int
	cellEntry       *widget.Entry
	cellAddress     *widget.Entry
	status          *widget.Label
	rowStatus       *widget.Label
	column          *widget.Select
	filterCol       *widget.Select
	filterEntry     *widget.Entry
	labels          map[string]int64
	selectedRows    map[int64]struct{}
	selectedCells   map[dataCellRef]struct{}
	undoStack       []*datamaster.Dataset
	redoStack       []*datamaster.Dataset
	lastSnapshot    *datamaster.Dataset
	selectionAnchor widget.TableCellID
	frozenRows      int
	frozenCols      int
}

type dataCellRef struct {
	rowID    int64
	columnID int64
}

const dataCellMinHeight float32 = 64

type inlineCellEntry struct {
	widget.Entry
	onCancel   func()
	onTab      func()
	onShiftTab func()
}

func newInlineCellEntry() *inlineCellEntry {
	entry := &inlineCellEntry{}
	entry.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	entry.ExtendBaseWidget(entry)
	return entry
}

func (e *inlineCellEntry) TypedKey(event *fyne.KeyEvent) {
	if event.Name == fyne.KeyEscape {
		if e.onCancel != nil {
			e.onCancel()
		}
		return
	}
	if event.Name == fyne.KeyTab {
		onTab := e.onTab
		if e.OnSubmitted != nil {
			e.OnSubmitted(e.Text)
		}
		if onTab != nil {
			onTab()
		}
		return
	}
	e.Entry.TypedKey(event)
}

func (e *inlineCellEntry) TypedShortcut(shortcut fyne.Shortcut) {
	if custom, ok := shortcut.(*desktop.CustomShortcut); ok && custom.KeyName == fyne.KeyTab && custom.Modifier&fyne.KeyModifierShift != 0 {
		onShiftTab := e.onShiftTab
		if e.OnSubmitted != nil {
			e.OnSubmitted(e.Text)
		}
		if onShiftTab != nil {
			onShiftTab()
		}
		return
	}
	e.Entry.TypedShortcut(shortcut)
}

type tableFillHandle struct {
	widget.BaseWidget
	rectangle *canvas.Rectangle
	onDrag    func(float32, float32, bool)
	dragX     float32
	dragY     float32
}

func newTableFillHandle() *tableFillHandle {
	handle := &tableFillHandle{rectangle: canvas.NewRectangle(color.NRGBA{R: 35, G: 105, B: 225, A: 255})}
	handle.ExtendBaseWidget(handle)
	return handle
}

func (h *tableFillHandle) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(h.rectangle)
}

func (h *tableFillHandle) MinSize() fyne.Size {
	return fyne.NewSize(10, 10)
}

func (h *tableFillHandle) Dragged(event *fyne.DragEvent) {
	h.dragX += event.Dragged.DX
	h.dragY += event.Dragged.DY
	if h.onDrag != nil {
		h.onDrag(h.dragX, h.dragY, false)
	}
}

func (h *tableFillHandle) DragEnd() {
	if h.onDrag != nil {
		h.onDrag(h.dragX, h.dragY, true)
	}
	h.dragX = 0
	h.dragY = 0
}

type editableTableCell struct {
	widget.BaseWidget
	label        *widget.Label
	entry        *inlineCellEntry
	selection    *canvas.Rectangle
	handle       *tableFillHandle
	value        string
	editable     bool
	onCommit     func(string)
	onEditing    func(*editableTableCell)
	onTap        func()
	onSecondary  func(*fyne.PointEvent)
	onDrag       func(float32, float32, bool)
	onFill       func(float32, float32, bool)
	onMouseDown  func(fyne.KeyModifier)
	onTab        func()
	onShiftTab   func()
	mouseHandled bool
	dragX        float32
	dragY        float32
	focus        func(fyne.Focusable)
}

func newEditableTableCell(focus func(fyne.Focusable)) *editableTableCell {
	label := widget.NewLabel("")
	label.Wrapping = fyne.TextWrapWord
	cell := &editableTableCell{
		label:     label,
		entry:     newInlineCellEntry(),
		selection: canvas.NewRectangle(color.NRGBA{R: 55, G: 125, B: 245, A: 45}),
		handle:    newTableFillHandle(),
		focus:     focus,
	}
	cell.ExtendBaseWidget(cell)
	cell.entry.Hide()
	cell.selection.Hide()
	cell.handle.Hide()
	cell.handle.Resize(fyne.NewSize(10, 10))
	cell.handle.onDrag = func(dx, dy float32, done bool) {
		if cell.onFill != nil {
			cell.onFill(dx, dy, done)
		}
	}
	cell.entry.OnSubmitted = func(value string) {
		cell.finishEditing()
		if cell.onCommit != nil {
			cell.onCommit(value)
		}
	}
	cell.entry.onCancel = cell.cancelEditing
	return cell
}

func (c *editableTableCell) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(c.selection, c.label, c.entry, container.NewWithoutLayout(c.handle)))
}

func (c *editableTableCell) Resize(size fyne.Size) {
	c.BaseWidget.Resize(size)
	c.selection.Move(fyne.NewPos(0, 0))
	c.selection.Resize(size)
	c.label.Move(fyne.NewPos(0, 0))
	c.label.Resize(size)
	c.entry.Move(fyne.NewPos(0, 0))
	c.entry.Resize(size)
	c.handle.Move(fyne.NewPos(size.Width-10, size.Height-10))
}

func (c *editableTableCell) MinSize() fyne.Size {
	labelSize := c.label.MinSize()
	entrySize := c.entry.MinSize()
	if entrySize.Width > labelSize.Width {
		labelSize.Width = entrySize.Width
	}
	if entrySize.Height > labelSize.Height {
		labelSize.Height = entrySize.Height
	}
	if labelSize.Height < dataCellMinHeight {
		labelSize.Height = dataCellMinHeight
	}
	return labelSize
}

func (c *editableTableCell) DoubleTapped(_ *fyne.PointEvent) {
	c.mouseHandled = false
	if !c.editable {
		return
	}
	c.entry.SetText(c.value)
	c.label.Hide()
	c.entry.Show()
	if c.onEditing != nil {
		c.onEditing(c)
	}
	if c.focus != nil {
		c.focus(c.entry)
	}
}

func (c *editableTableCell) Tapped(_ *fyne.PointEvent) {
	if c.mouseHandled {
		c.mouseHandled = false
		return
	}
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *editableTableCell) MouseDown(event *desktop.MouseEvent) {
	if event.Button == desktop.MouseButtonPrimary && c.onMouseDown != nil {
		c.mouseHandled = true
		c.onMouseDown(event.Modifier)
	}
}

func (c *editableTableCell) MouseUp(_ *desktop.MouseEvent) {}

func (c *editableTableCell) MouseIn(_ *desktop.MouseEvent) {}

func (c *editableTableCell) MouseMoved(_ *desktop.MouseEvent) {}

func (c *editableTableCell) MouseOut() {}

func (c *editableTableCell) TappedSecondary(event *fyne.PointEvent) {
	if c.onSecondary != nil {
		c.onSecondary(event)
	}
}

func (c *editableTableCell) Dragged(event *fyne.DragEvent) {
	c.dragX += event.Dragged.DX
	c.dragY += event.Dragged.DY
	if c.onDrag != nil {
		c.onDrag(c.dragX, c.dragY, false)
	}
}

func (c *editableTableCell) DragEnd() {
	if c.onDrag != nil {
		c.onDrag(c.dragX, c.dragY, true)
	}
	c.dragX = 0
	c.dragY = 0
}

func (c *editableTableCell) bind(value string, bold bool, alignment fyne.TextAlign, editable bool, selected bool, onTap func(), onCommit func(string), onEditing func(*editableTableCell)) {
	c.finishEditing()
	c.value = value
	c.editable = editable
	c.onTap = onTap
	c.onSecondary = nil
	c.onDrag = nil
	c.onFill = nil
	c.onMouseDown = nil
	c.onTab = nil
	c.entry.onTab = nil
	c.onShiftTab = nil
	c.entry.onShiftTab = nil
	c.onCommit = onCommit
	c.onEditing = onEditing
	c.label.Alignment = alignment
	c.label.TextStyle = fyne.TextStyle{Bold: bold || selected}
	if selected {
		c.label.Importance = widget.HighImportance
		c.selection.Show()
		if editable {
			c.handle.Show()
		} else {
			c.handle.Hide()
		}
	} else {
		c.label.Importance = widget.MediumImportance
		c.selection.Hide()
		c.handle.Hide()
	}
	c.label.SetText(value)
}

func (c *editableTableCell) finishEditing() {
	c.entry.Hide()
	c.label.Show()
}

func (c *editableTableCell) cancelEditing() {
	c.entry.SetText(c.value)
	c.finishEditing()
}

func (u *UI) showDataMaster() {
	u.setSidebarVisible(false)
	databases, err := u.dataStore.List()
	if err != nil {
		dialog.ShowError(err, u.window)
		return
	}
	create := widget.NewButtonWithIcon("Yangi baza", theme.ContentAddIcon(), u.createDataMasterDatabase)
	create.Importance = widget.HighImportance
	search := widget.NewEntry()
	search.SetPlaceHolder("Bazalarni qidirish…")
	list := container.NewVBox()
	var refreshList func(string)
	refreshList = func(query string) {
		list.RemoveAll()
		query = strings.ToLower(strings.TrimSpace(query))
		matched := 0
		for _, database := range databases {
			if query != "" && !strings.Contains(strings.ToLower(database.Name), query) {
				continue
			}
			matched++
			current := database
			draft := ""
			if u.dataStore.HasDraft(current.ID) {
				draft = "  •  saqlanmagan o‘zgarish bor"
			}
			open := widget.NewButton("Ochish", func() { u.openDataMasterDatabase(current.ID) })
			manage := widget.NewButtonWithIcon("", theme.MoreVerticalIcon(), func() { u.manageDataMasterDatabase(current) })
			detail := fmt.Sprintf("%d qator  •  yangilangan: %s%s", current.RowCount, current.UpdatedAt.Format("02.01.2006 15:04"), draft)
			list.Add(widget.NewCard(current.Name, detail, container.NewHBox(open, manage)))
		}
		if matched == 0 {
			if len(databases) == 0 {
				list.Add(widget.NewCard("Baza hali yo‘q", "Masalan, “Xodimlar” bazasini yarating, ustunlarni nomlang va CSV/XLSX import qiling.", nil))
			} else {
				list.Add(widget.NewLabel("Qidiruvga mos baza topilmadi."))
			}
		}
		list.Refresh()
	}
	search.OnChanged = refreshList
	totalRows := 0
	for _, database := range databases {
		totalRows += database.RowCount
	}
	content := container.NewVBox(
		heading("Data Master"),
		widget.NewLabel(fmt.Sprintf("%d ta baza  •  %d ta qator", len(databases), totalRows)),
		container.NewBorder(nil, nil, nil, create, search),
		widget.NewSeparator(),
		list,
	)
	refreshList("")
	u.setPage(container.NewVScroll(content))
}

func (u *UI) manageDataMasterDatabase(database datamaster.Database) {
	var popup dialog.Dialog
	rename := widget.NewButtonWithIcon("Qayta nomlash", theme.DocumentCreateIcon(), func() {
		popup.Hide()
		name := widget.NewEntry()
		name.SetText(database.Name)
		dialog.NewForm("Bazani qayta nomlash", "Saqlash", "Bekor qilish", []*widget.FormItem{
			widget.NewFormItem("Yangi nom", name),
		}, func(ok bool) {
			if !ok {
				return
			}
			if err := u.dataStore.Rename(database.ID, name.Text); err != nil {
				dialog.ShowError(err, u.window)
				return
			}
			u.showDataMaster()
		}, u.window).Show()
	})
	duplicate := widget.NewButtonWithIcon("Nusxalash", theme.ContentCopyIcon(), func() {
		popup.Hide()
		name := widget.NewEntry()
		name.SetText(database.Name + " — nusxa")
		dialog.NewForm("Bazadan nusxa olish", "Nusxalash", "Bekor qilish", []*widget.FormItem{
			widget.NewFormItem("Nusxa nomi", name),
		}, func(ok bool) {
			if !ok {
				return
			}
			if _, err := u.dataStore.Duplicate(database.ID, name.Text); err != nil {
				dialog.ShowError(err, u.window)
				return
			}
			u.showDataMaster()
		}, u.window).Show()
	})
	remove := widget.NewButtonWithIcon("O‘chirish", theme.DeleteIcon(), func() {
		popup.Hide()
		message := fmt.Sprintf("“%s” bazasi butunlay o‘chirilsinmi?", database.Name)
		if u.dataStore.HasDraft(database.ID) {
			message += "\n\nBazaga tegishli saqlanmagan draft ham o‘chiriladi."
		}
		dialog.NewConfirm("Bazani o‘chirish", message, func(ok bool) {
			if !ok {
				return
			}
			if err := u.dataStore.Delete(database.ID); err != nil {
				dialog.ShowError(err, u.window)
				return
			}
			u.showDataMaster()
		}, u.window).Show()
	})
	remove.Importance = widget.DangerImportance
	popup = dialog.NewCustom("Baza amallari", "Yopish", container.NewVBox(rename, duplicate, remove), u.window)
	popup.Show()
}

func (u *UI) createDataMasterDatabase() {
	name := widget.NewEntry()
	name.SetPlaceHolder("Masalan: Xodimlar")
	nameField := container.NewGridWrap(fyne.NewSize(420, name.MinSize().Height), name)
	count := widget.NewEntry()
	count.SetText("3")
	dialog.NewForm("Yangi baza", "Yaratish", "Bekor qilish", []*widget.FormItem{
		widget.NewFormItem("Baza nomi", nameField),
		widget.NewFormItem("Boshlang‘ich ustunlar", count),
	}, func(ok bool) {
		if !ok {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(count.Text))
		if err != nil {
			dialog.ShowError(fmt.Errorf("ustunlar sonini raqam bilan kiriting"), u.window)
			return
		}
		dataset, err := u.dataStore.Create(name.Text, n)
		if err != nil {
			dialog.ShowError(err, u.window)
			return
		}
		u.showDataMasterEditor(dataset)
	}, u.window).Show()
}

func (u *UI) openDataMasterDatabase(id int64) {
	openSaved := func() {
		dataset, err := u.dataStore.Load(id)
		if err != nil {
			dialog.ShowError(err, u.window)
			return
		}
		u.showDataMasterEditor(dataset)
	}
	if !u.dataStore.HasDraft(id) {
		openSaved()
		return
	}
	dialog.NewCustomConfirm(
		"Saqlanmagan o‘zgarish topildi",
		"Tiklash",
		"Saqlanganini ochish",
		widget.NewLabel("Oldingi ish elektr uzilishi yoki dastur yopilishi sabab saqlanmay qolgan bo‘lishi mumkin."),
		func(restore bool) {
			if !restore {
				_ = u.dataStore.ClearDraft(id)
				openSaved()
				return
			}
			dataset, err := u.dataStore.LoadDraft(id)
			if err != nil {
				dialog.ShowError(err, u.window)
				return
			}
			u.showDataMasterEditor(dataset)
		}, u.window).Show()
}

func newDataEditor(u *UI, dataset *datamaster.Dataset) *dataEditor {
	editor := &dataEditor{
		ui:            u,
		dataset:       dataset,
		filters:       map[int64]string{},
		valueFilters:  map[int64]map[string]struct{}{},
		selectedRow:   -1,
		selectedCol:   -1,
		cellEntry:     widget.NewEntry(),
		cellAddress:   widget.NewEntry(),
		status:        widget.NewLabel("Saqlangan"),
		rowStatus:     widget.NewLabel(""),
		labels:        map[string]int64{},
		selectedRows:  map[int64]struct{}{},
		selectedCells: map[dataCellRef]struct{}{},
		lastSnapshot:  dataset.Clone(),
	}
	for _, column := range dataset.Columns {
		editor.visible = append(editor.visible, column.ID)
	}
	editor.cellEntry.SetPlaceHolder("Katakni tanlang")
	editor.cellEntry.Disable()
	editor.cellEntry.OnSubmitted = func(string) { editor.applyCell() }
	editor.cellAddress.SetText("—")
	editor.cellAddress.Disable()
	editor.refreshRows()
	editor.table = widget.NewTable(
		func() (int, int) {
			return len(editor.filtered) + 1, len(editor.visible) + 1
		},
		func() fyne.CanvasObject {
			return newEditableTableCell(func(object fyne.Focusable) {
				editor.ui.window.Canvas().Focus(object)
			})
		},
		func(id widget.TableCellID, object fyne.CanvasObject) {
			cell := object.(*editableTableCell)
			if id.Col == 0 {
				if id.Row == 0 {
					cell.bind("№", true, fyne.TextAlignCenter, false, false, nil, nil, nil)
				} else {
					rowIndex := editor.filtered[id.Row-1]
					rowID := editor.dataset.Rows[rowIndex].ID
					_, selected := editor.selectedRows[rowID]
					cell.bind(strconv.Itoa(rowIndex+1), true, fyne.TextAlignCenter, false, selected, func() {
						editor.selectWholeRow(id.Row, false)
					}, nil, nil)
					cell.onMouseDown = func(modifier fyne.KeyModifier) {
						editor.selectWholeRow(id.Row, modifier&fyne.KeyModifierControl != 0)
					}
				}
				return
			}
			if len(editor.visible) == 0 {
				cell.bind("", id.Row == 0, fyne.TextAlignLeading, false, false, nil, nil, nil)
				return
			}
			column := editor.dataset.ColumnByID(editor.visible[id.Col-1])
			if column == nil {
				cell.bind("", id.Row == 0, fyne.TextAlignLeading, false, false, nil, nil, nil)
				return
			}
			if id.Row == 0 {
				cell.bind(column.Name, true, fyne.TextAlignLeading, false, false, func() {
					editor.selectWholeColumn(id.Col, false)
				}, nil, nil)
				cell.onMouseDown = func(modifier fyne.KeyModifier) {
					editor.selectWholeColumn(id.Col, modifier&fyne.KeyModifierControl != 0)
				}
				cell.onSecondary = func(event *fyne.PointEvent) {
					editor.showColumnContextMenu(column.ID, event.AbsolutePosition)
				}
				return
			}
			rowIndex := editor.filtered[id.Row-1]
			value := editor.dataset.DisplayValueAt(editor.dataset.Rows[rowIndex], *column, id.Row-1)
			rowID := editor.dataset.Rows[rowIndex].ID
			columnID := column.ID
			ref := dataCellRef{rowID: rowID, columnID: columnID}
			_, selected := editor.selectedCells[ref]
			cell.bind(value, false, fyne.TextAlignLeading, column.Formula == "", selected, func() {
				editor.selectRange(id, id, false)
				editor.selectCell(id)
			}, func(updated string) {
				editor.updateCell(rowIndex, columnID, updated)
			}, nil)
			if editor.selectedRow != rowIndex || editor.selectedCol != id.Col-1 {
				cell.handle.Hide()
			}
			cell.value = editor.dataset.Rows[rowIndex].Values[columnID]
			cell.onMouseDown = func(modifier fyne.KeyModifier) {
				editor.handleCellSelection(id, modifier)
			}
			cell.onTab = func() { editor.moveActiveCell(0, 1, false) }
			cell.entry.onTab = cell.onTab
			cell.onShiftTab = func() { editor.moveActiveCell(0, -1, false) }
			cell.entry.onShiftTab = cell.onShiftTab
			cell.onSecondary = func(event *fyne.PointEvent) {
				if _, alreadySelected := editor.selectedCells[ref]; !alreadySelected {
					editor.selectRange(id, id, false)
					editor.selectCell(id)
				}
				editor.showCellContextMenu(event.AbsolutePosition)
			}
			cell.onDrag = func(dx, dy float32, done bool) {
				target := editor.dragTarget(id, dx, dy)
				editor.selectRange(id, target, false)
				if done {
					editor.selectCell(target)
				}
			}
			cell.onFill = func(dx, dy float32, done bool) {
				target := editor.dragTarget(id, dx, dy)
				editor.selectRange(id, target, false)
				if done {
					editor.fillDraggedRange(id, target)
				}
			}
		})
	editor.table.StickyRowCount = editor.frozenRows + 1
	editor.table.StickyColumnCount = editor.frozenCols + 1
	editor.table.SetColumnWidth(0, 72)
	for i := range editor.visible {
		editor.table.SetColumnWidth(i+1, editor.preferredColumnWidth(editor.visible[i]))
	}
	return editor
}

func (u *UI) showDataMasterEditor(dataset *datamaster.Dataset) {
	editor := newDataEditor(u, dataset)
	editor.render()
}

func (e *dataEditor) render() {
	e.rebuildSelectors()
	e.resizeColumns()
	back := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), e.ui.showDataMaster)
	save := widget.NewButtonWithIcon("", theme.DocumentSaveIcon(), e.save)
	save.Importance = widget.HighImportance
	importButton := widget.NewButtonWithIcon("Fayllardan olish", theme.DownloadIcon(), e.importFiles)
	exportButton := widget.NewButtonWithIcon("Excel/CSV chiqarish", theme.UploadIcon(), e.exportData)
	mergeButton := widget.NewButtonWithIcon("Boshqa bazani qo‘shish", theme.StorageIcon(), e.mergeDatabase)

	addRow := widget.NewButtonWithIcon("Qator", theme.ContentAddIcon(), func() {
		e.dataset.AddRow(nil)
		e.changed("Yangi qator qo‘shildi")
	})
	deleteRow := widget.NewButtonWithIcon("Tanlangan qatorlar", theme.DeleteIcon(), e.deleteSelectedRows)
	applyCell := widget.NewButton("Qo‘llash", e.applyCell)
	copyCell := widget.NewButtonWithIcon("Nusxalash", theme.ContentCopyIcon(), e.copyCell)
	undoButton := widget.NewButtonWithIcon("", theme.HistoryIcon(), e.undo)
	redoButton := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), e.redo)
	clearCells := widget.NewButtonWithIcon("Kataklarni tozalash", theme.ContentClearIcon(), e.clearSelectedCells)

	addColumn := widget.NewButtonWithIcon("Ustun", theme.ContentAddIcon(), e.addColumn)
	renameColumn := widget.NewButtonWithIcon("Nomini o‘zgartirish", theme.DocumentCreateIcon(), e.renameColumn)
	deleteColumn := widget.NewButtonWithIcon("O‘chirish", theme.DeleteIcon(), e.deleteColumn)
	moveLeft := widget.NewButton("←", func() { e.moveColumn(-1) })
	moveRight := widget.NewButton("→", func() { e.moveColumn(1) })
	visible := widget.NewButtonWithIcon("Ustunlarni ko‘rsatish", theme.VisibilityIcon(), e.chooseVisibleColumns)

	applyFilter := widget.NewButtonWithIcon("Filtrni qo‘llash", theme.SearchIcon(), e.applyFilter)
	clearFilter := widget.NewButtonWithIcon("Barcha filtrlarni tozalash", theme.ContentClearIcon(), func() {
		e.filters = map[int64]string{}
		e.valueFilters = map[int64]map[string]struct{}{}
		e.filterEntry.SetText("")
		e.refreshRows()
	})
	multiSort := widget.NewButtonWithIcon("Ko‘p ustunli saralash", theme.MoveDownIcon(), e.showMultiSort)
	freeze := widget.NewButtonWithIcon("Muzlatish", theme.VisibilityIcon(), e.showFreezeDialog)

	mainRibbon := container.NewHBox(importButton, mergeButton, exportButton, widget.NewSeparator(), addRow, deleteRow, clearCells)
	columnRibbon := container.NewHBox(e.column, addColumn, renameColumn, deleteColumn, moveLeft, moveRight)
	filterField := container.NewGridWrap(fyne.NewSize(340, e.filterEntry.MinSize().Height), e.filterEntry)
	viewRibbon := container.NewHBox(e.filterCol, filterField, applyFilter, clearFilter, multiSort, freeze, widget.NewSeparator(), visible)
	ribbon := container.NewAppTabs(
		container.NewTabItem("Asosiy", container.NewHScroll(mainRibbon)),
		container.NewTabItem("Ustunlar", container.NewHScroll(columnRibbon)),
		container.NewTabItem("Ko‘rinish", container.NewHScroll(viewRibbon)),
	)
	ribbon.SetTabLocation(container.TabLocationTop)

	headerActions := container.NewHBox(undoButton, redoButton, save)
	header := container.NewBorder(nil, nil, back, headerActions, heading(e.dataset.Database.Name))
	formulaBar := container.NewBorder(nil, nil,
		container.NewHBox(e.cellAddress, widget.NewLabelWithStyle("fx", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})),
		container.NewHBox(copyCell, applyCell), e.cellEntry)
	top := container.NewVBox(header, ribbon, formulaBar, widget.NewSeparator())
	bottom := container.NewBorder(widget.NewSeparator(), nil, e.status, e.rowStatus)
	e.updateRowStatus()
	e.ui.setPage(container.NewBorder(top, bottom, nil, nil, e.table))
	e.ui.activeData = e
}

func (e *dataEditor) columnLabel(column datamaster.Column) string {
	return column.Name
}

func (e *dataEditor) rebuildSelectors() {
	selectedColumn := int64(0)
	if e.column != nil {
		selectedColumn = e.labels[e.column.Selected]
	}
	e.labels = map[string]int64{}
	options := make([]string, 0, len(e.dataset.Columns))
	for _, column := range e.dataset.Columns {
		label := e.columnLabel(column)
		options = append(options, label)
		e.labels[label] = column.ID
	}
	e.column = widget.NewSelect(options, func(string) {})
	e.filterCol = widget.NewSelect(options, func(value string) {
		e.filterEntry.SetText(e.filters[e.labels[value]])
	})
	e.filterEntry = widget.NewEntry()
	e.filterEntry.SetPlaceHolder("Ustun ichidan qidirish")
	if len(options) > 0 {
		choice := options[0]
		for _, option := range options {
			if e.labels[option] == selectedColumn {
				choice = option
			}
		}
		e.column.SetSelected(choice)
		e.filterCol.SetSelected(choice)
	}
}

func (e *dataEditor) selectCell(id widget.TableCellID) {
	if id.Col == 0 {
		e.selectedCol = -1
		e.cellEntry.SetText("")
		e.cellEntry.Disable()
		if id.Row == 0 {
			e.selectedRow = -1
			e.cellAddress.SetText("—")
		} else {
			e.selectedRow = e.filtered[id.Row-1]
			e.cellAddress.SetText(fmt.Sprintf("Qator %d", e.selectedRow+1))
		}
		return
	}
	columnIndex := id.Col - 1
	if len(e.visible) == 0 || columnIndex >= len(e.visible) {
		return
	}
	e.selectedCol = columnIndex
	selectedID := e.visible[columnIndex]
	for label, columnID := range e.labels {
		if columnID == selectedID {
			e.column.SetSelected(label)
			break
		}
	}
	if id.Row == 0 {
		e.selectedRow = -1
		e.cellEntry.Disable()
		e.cellEntry.SetText("")
		e.cellAddress.SetText(excelColumnName(id.Col) + "1")
		return
	}
	e.selectedRow = e.filtered[id.Row-1]
	e.cellAddress.SetText(excelColumnName(id.Col) + strconv.Itoa(id.Row+1))
	column := e.dataset.ColumnByID(selectedID)
	if column == nil {
		return
	}
	e.cellEntry.SetText(e.dataset.Rows[e.selectedRow].Values[column.ID])
	raw := strings.TrimSpace(e.cellEntry.Text)
	if strings.HasPrefix(strings.ToLower(raw), ":f=") || strings.HasPrefix(strings.ToLower(raw), ":s=") {
		for index := range e.dataset.Columns {
			if e.dataset.Columns[index].ID == column.ID {
				if _, err := e.dataset.EvaluateValueAt(e.selectedRow, index); err != nil {
					e.status.SetText("Xato: " + err.Error())
				}
				break
			}
		}
	}
	if column.Formula == "" {
		e.cellEntry.Enable()
	} else {
		e.cellEntry.Disable()
	}
	if e.table != nil {
		e.table.Refresh()
	}
}

func excelColumnName(number int) string {
	if number < 1 {
		return ""
	}
	name := ""
	for number > 0 {
		number--
		name = string(rune('A'+number%26)) + name
		number /= 26
	}
	return name
}

func (e *dataEditor) refreshRows() {
	e.filtered = e.dataset.FilterRows(e.filters)
	if len(e.valueFilters) > 0 {
		filtered := e.filtered[:0]
		for _, rowIndex := range e.filtered {
			matches := true
			for columnID, allowed := range e.valueFilters {
				column := e.dataset.ColumnByID(columnID)
				if column == nil {
					continue
				}
				if _, ok := allowed[e.dataset.DisplayValue(e.dataset.Rows[rowIndex], *column)]; !ok {
					matches = false
					break
				}
			}
			if matches {
				filtered = append(filtered, rowIndex)
			}
		}
		e.filtered = filtered
	}
	if e.table != nil {
		e.table.UnselectAll()
		e.table.Refresh()
	}
	e.selectedRow = -1
	e.selectedCol = -1
	if e.cellEntry != nil {
		e.cellEntry.SetText("")
		e.cellEntry.Disable()
	}
	if e.cellAddress != nil {
		e.cellAddress.SetText("—")
	}
	e.updateRowStatus()
}

func (e *dataEditor) updateRowStatus() {
	if e.rowStatus == nil {
		return
	}
	filterText := "Filtr yo‘q"
	if len(e.filters) > 0 {
		filterText = fmt.Sprintf("%d ta filtr faol", len(e.filters))
	}
	selectionText := ""
	if len(e.selectedRows) > 0 || len(e.selectedCells) > 0 {
		selectionText = fmt.Sprintf("  •  %d qator, %d katak tanlangan", len(e.selectedRows), len(e.selectedCells))
	}
	e.rowStatus.SetText(fmt.Sprintf("%d / %d qator  •  %d / %d ustun ko‘rinmoqda  •  %s%s",
		len(e.filtered), len(e.dataset.Rows), len(e.visible), len(e.dataset.Columns), filterText, selectionText))
}

func (e *dataEditor) preferredColumnWidth(columnID int64) float32 {
	column := e.dataset.ColumnByID(columnID)
	if column == nil {
		return 120
	}
	if column.Formula == datamaster.FormulaSequence {
		return 72
	}
	maxRunes := len([]rune(column.Name))
	limit := len(e.filtered)
	if limit > 200 {
		limit = 200
	}
	for displayIndex := 0; displayIndex < limit; displayIndex++ {
		rowIndex := e.filtered[displayIndex]
		length := len([]rune(e.dataset.DisplayValueAt(e.dataset.Rows[rowIndex], *column, displayIndex)))
		if length > maxRunes {
			maxRunes = length
		}
	}
	width := float32(maxRunes*9 + 36)
	if width < 96 {
		width = 96
	}
	if width > 280 {
		width = 280
	}
	return width
}

func (e *dataEditor) resizeColumns() {
	if e.table == nil {
		return
	}
	e.table.SetColumnWidth(0, 72)
	for i, columnID := range e.visible {
		e.table.SetColumnWidth(i+1, e.preferredColumnWidth(columnID))
	}
}

func (e *dataEditor) changed(message string) {
	if e.lastSnapshot != nil {
		e.undoStack = append(e.undoStack, e.lastSnapshot)
		if len(e.undoStack) > 100 {
			e.undoStack = e.undoStack[len(e.undoStack)-100:]
		}
	}
	e.redoStack = nil
	e.lastSnapshot = e.dataset.Clone()
	if err := e.ui.dataStore.WriteDraft(e.dataset); err != nil {
		e.status.SetText("Draft saqlanmadi: " + err.Error())
		dialog.ShowError(err, e.ui.window)
		return
	}
	e.status.SetText(message + "  •  saqlanmagan")
	e.refreshRows()
	e.resizeColumns()
	if e.table != nil {
		e.table.Refresh()
	}
}

func (e *dataEditor) save() {
	if err := e.ui.dataStore.Save(e.dataset); err != nil {
		dialog.ShowError(err, e.ui.window)
		return
	}
	e.filters = map[int64]string{}
	e.valueFilters = map[int64]map[string]struct{}{}
	e.visible = nil
	for _, column := range e.dataset.Columns {
		e.visible = append(e.visible, column.ID)
	}
	e.status.SetText("Saqlangan: " + time.Now().Format("15:04:05"))
	e.lastSnapshot = e.dataset.Clone()
	e.refreshRows()
	e.render()
	dialog.ShowInformation("Saqlangan", "Barcha o‘zgarishlar SQLite bazasiga saqlandi.", e.ui.window)
}

func (e *dataEditor) undo() {
	if len(e.undoStack) == 0 {
		e.status.SetText("Ortga qaytariladigan amal yo‘q")
		return
	}
	e.redoStack = append(e.redoStack, e.dataset.Clone())
	e.dataset = e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	e.restoreHistoryState("Amal ortga qaytarildi")
}

func (e *dataEditor) redo() {
	if len(e.redoStack) == 0 {
		e.status.SetText("Qayta bajariladigan amal yo‘q")
		return
	}
	e.undoStack = append(e.undoStack, e.dataset.Clone())
	e.dataset = e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	e.restoreHistoryState("Amal qayta bajarildi")
}

func (e *dataEditor) restoreHistoryState(message string) {
	e.lastSnapshot = e.dataset.Clone()
	e.filters = map[int64]string{}
	e.valueFilters = map[int64]map[string]struct{}{}
	e.visible = nil
	for _, column := range e.dataset.Columns {
		e.visible = append(e.visible, column.ID)
	}
	e.selectedRows = map[int64]struct{}{}
	e.selectedCells = map[dataCellRef]struct{}{}
	if err := e.ui.dataStore.WriteDraft(e.dataset); err != nil {
		dialog.ShowError(err, e.ui.window)
		return
	}
	e.status.SetText(message + "  •  saqlanmagan")
	e.refreshRows()
	e.render()
}

func (e *dataEditor) selectedColumnIndex() int {
	id := e.labels[e.column.Selected]
	for i, column := range e.dataset.Columns {
		if column.ID == id {
			return i
		}
	}
	return -1
}

func (e *dataEditor) hasColumnName(name string, exceptID int64) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, column := range e.dataset.Columns {
		if column.ID != exceptID && strings.ToLower(strings.TrimSpace(column.Name)) == name {
			return true
		}
	}
	return false
}

func (e *dataEditor) applyCell() {
	if e.selectedRow < 0 || e.selectedRow >= len(e.dataset.Rows) || e.selectedCol < 0 || e.selectedCol >= len(e.visible) {
		dialog.ShowInformation("Katak tanlanmagan", "Avval ma’lumot katagini tanlang.", e.ui.window)
		return
	}
	column := e.dataset.ColumnByID(e.visible[e.selectedCol])
	if column == nil || column.Formula != "" {
		dialog.ShowInformation("Hisoblanadigan ustun", "Bu ustun manba qiymatdan avtomatik hisoblanadi.", e.ui.window)
		return
	}
	e.updateCell(e.selectedRow, column.ID, e.cellEntry.Text)
}

func (e *dataEditor) updateCell(rowIndex int, columnID int64, value string) {
	if rowIndex < 0 || rowIndex >= len(e.dataset.Rows) {
		return
	}
	column := e.dataset.ColumnByID(columnID)
	if column == nil || column.Formula != "" {
		return
	}
	if e.dataset.Rows[rowIndex].Values == nil {
		e.dataset.Rows[rowIndex].Values = map[int64]string{}
	}
	columnIndex := -1
	for index := range e.dataset.Columns {
		if e.dataset.Columns[index].ID == columnID {
			columnIndex = index
			break
		}
	}
	oldValue := e.dataset.Rows[rowIndex].Values[columnID]
	e.dataset.Rows[rowIndex].Values[columnID] = value
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(strings.ToLower(trimmed), ":f=") || strings.HasPrefix(strings.ToLower(trimmed), ":s=") {
		if columnIndex < 0 {
			e.dataset.Rows[rowIndex].Values[columnID] = oldValue
			return
		}
		if _, err := e.dataset.EvaluateValueAt(rowIndex, columnIndex); err != nil {
			e.dataset.Rows[rowIndex].Values[columnID] = oldValue
			dialog.ShowError(fmt.Errorf("katak buyrug‘i bajarilmadi:\n\n%w", err), e.ui.window)
			return
		}
	}
	e.cellEntry.SetText(value)
	e.changed("Katak o‘zgartirildi")
}

func (e *dataEditor) copyCell() {
	if e.selectedRow < 0 || e.selectedRow >= len(e.dataset.Rows) || e.selectedCol < 0 || e.selectedCol >= len(e.visible) {
		return
	}
	column := e.dataset.ColumnByID(e.visible[e.selectedCol])
	if column != nil {
		displayIndex := 0
		for i, rowIndex := range e.filtered {
			if rowIndex == e.selectedRow {
				displayIndex = i
				break
			}
		}
		e.ui.window.Clipboard().SetContent(e.dataset.DisplayValueAt(e.dataset.Rows[e.selectedRow], *column, displayIndex))
		e.status.SetText("Katak vaqtincha xotiraga nusxalandi")
	}
}

func (e *dataEditor) toggleRow(rowID int64) {
	if _, selected := e.selectedRows[rowID]; selected {
		delete(e.selectedRows, rowID)
	} else {
		e.selectedRows[rowID] = struct{}{}
	}
	e.table.Refresh()
	e.updateRowStatus()
}

func (e *dataEditor) toggleCell(ref dataCellRef) {
	if _, selected := e.selectedCells[ref]; selected {
		delete(e.selectedCells, ref)
	} else {
		e.selectedCells[ref] = struct{}{}
	}
	e.table.Refresh()
	e.updateRowStatus()
}

func (e *dataEditor) selectRange(start, end widget.TableCellID, additive bool) {
	e.table.UnselectAll()
	if !additive {
		e.selectedCells = map[dataCellRef]struct{}{}
		e.selectedRows = map[int64]struct{}{}
	}
	startRow, endRow := start.Row, end.Row
	if startRow > endRow {
		startRow, endRow = endRow, startRow
	}
	startCol, endCol := start.Col, end.Col
	if startCol > endCol {
		startCol, endCol = endCol, startCol
	}
	if startRow < 1 {
		startRow = 1
	}
	if startCol < 1 {
		startCol = 1
	}
	if endRow > len(e.filtered) {
		endRow = len(e.filtered)
	}
	if endCol > len(e.visible) {
		endCol = len(e.visible)
	}
	for tableRow := startRow; tableRow <= endRow; tableRow++ {
		rowIndex := e.filtered[tableRow-1]
		rowID := e.dataset.Rows[rowIndex].ID
		for tableCol := startCol; tableCol <= endCol; tableCol++ {
			e.selectedCells[dataCellRef{rowID: rowID, columnID: e.visible[tableCol-1]}] = struct{}{}
		}
	}
	e.table.Refresh()
	e.updateRowStatus()
}

func (e *dataEditor) handleCellSelection(id widget.TableCellID, modifier fyne.KeyModifier) {
	e.ui.window.Canvas().Unfocus()
	additive := modifier&fyne.KeyModifierControl != 0
	if modifier&fyne.KeyModifierShift != 0 && e.selectionAnchor.Row > 0 && e.selectionAnchor.Col > 0 {
		e.selectRange(e.selectionAnchor, id, additive)
	} else {
		e.selectRange(id, id, additive)
		e.selectionAnchor = id
	}
	e.selectCell(id)
}

func (e *dataEditor) selectWholeRow(tableRow int, additive bool) {
	e.ui.window.Canvas().Unfocus()
	if tableRow < 1 || tableRow > len(e.filtered) {
		return
	}
	if !additive {
		e.selectedRows = map[int64]struct{}{}
		e.selectedCells = map[dataCellRef]struct{}{}
	}
	rowIndex := e.filtered[tableRow-1]
	rowID := e.dataset.Rows[rowIndex].ID
	if _, exists := e.selectedRows[rowID]; additive && exists {
		delete(e.selectedRows, rowID)
		for _, columnID := range e.visible {
			delete(e.selectedCells, dataCellRef{rowID: rowID, columnID: columnID})
		}
	} else {
		e.selectedRows[rowID] = struct{}{}
		for _, columnID := range e.visible {
			e.selectedCells[dataCellRef{rowID: rowID, columnID: columnID}] = struct{}{}
		}
	}
	e.table.Refresh()
	e.updateRowStatus()
}

func (e *dataEditor) selectWholeColumn(tableColumn int, additive bool) {
	e.ui.window.Canvas().Unfocus()
	if tableColumn < 1 || tableColumn > len(e.visible) {
		return
	}
	if !additive {
		e.selectedRows = map[int64]struct{}{}
		e.selectedCells = map[dataCellRef]struct{}{}
	}
	columnID := e.visible[tableColumn-1]
	for _, rowIndex := range e.filtered {
		e.selectedCells[dataCellRef{rowID: e.dataset.Rows[rowIndex].ID, columnID: columnID}] = struct{}{}
	}
	e.selectedCol = tableColumn - 1
	e.table.Refresh()
	e.updateRowStatus()
}

func (e *dataEditor) selectAllCells() {
	if len(e.filtered) == 0 || len(e.visible) == 0 {
		return
	}
	e.selectRange(widget.TableCellID{Row: 1, Col: 1}, widget.TableCellID{Row: len(e.filtered), Col: len(e.visible)}, false)
}

func (e *dataEditor) moveActiveCell(rowDelta, columnDelta int, extend bool) {
	if len(e.filtered) == 0 || len(e.visible) == 0 {
		return
	}
	currentRow, currentCol := 1, 1
	if e.selectedRow >= 0 {
		for index, rowIndex := range e.filtered {
			if rowIndex == e.selectedRow {
				currentRow = index + 1
				break
			}
		}
	}
	if e.selectedCol >= 0 {
		currentCol = e.selectedCol + 1
	}
	targetRow, targetCol := currentRow+rowDelta, currentCol+columnDelta
	if targetCol > len(e.visible) {
		targetCol = 1
		targetRow++
	}
	if targetCol < 1 {
		targetCol = len(e.visible)
		targetRow--
	}
	if targetRow < 1 {
		targetRow = 1
	}
	if targetRow > len(e.filtered) {
		targetRow = len(e.filtered)
	}
	target := widget.TableCellID{Row: targetRow, Col: targetCol}
	if extend {
		anchor := e.selectionAnchor
		if anchor.Row < 1 || anchor.Col < 1 {
			anchor = widget.TableCellID{Row: currentRow, Col: currentCol}
		}
		e.selectRange(anchor, target, false)
	} else {
		e.selectionAnchor = target
		e.selectRange(target, target, false)
	}
	e.selectCell(target)
	e.table.ScrollTo(target)
}

func (e *dataEditor) moveActiveToEdge(rowEdge, columnEdge int) {
	if len(e.filtered) == 0 || len(e.visible) == 0 {
		return
	}
	row, column := 1, 1
	if e.selectedRow >= 0 {
		for index, rowIndex := range e.filtered {
			if rowIndex == e.selectedRow {
				row = index + 1
				break
			}
		}
	}
	if e.selectedCol >= 0 {
		column = e.selectedCol + 1
	}
	if rowEdge < 0 {
		row = 1
	} else if rowEdge > 0 {
		row = len(e.filtered)
	}
	if columnEdge < 0 {
		column = 1
	} else if columnEdge > 0 {
		column = len(e.visible)
	}
	target := widget.TableCellID{Row: row, Col: column}
	e.selectionAnchor = target
	e.selectRange(target, target, false)
	e.selectCell(target)
	e.table.ScrollTo(target)
}

func (e *dataEditor) fillSelectionWithActiveValue() {
	if e.selectedRow < 0 || e.selectedRow >= len(e.dataset.Rows) || e.selectedCol < 0 || e.selectedCol >= len(e.visible) {
		return
	}
	sourceColumnID := e.visible[e.selectedCol]
	sourceColumnIndex := 0
	for index := range e.dataset.Columns {
		if e.dataset.Columns[index].ID == sourceColumnID {
			sourceColumnIndex = index
			break
		}
	}
	value := e.dataset.Rows[e.selectedRow].Values[sourceColumnID]
	backup := e.dataset.Clone()
	changed := 0
	for rowIndex := range e.dataset.Rows {
		rowID := e.dataset.Rows[rowIndex].ID
		for columnIndex, column := range e.dataset.Columns {
			ref := dataCellRef{rowID: rowID, columnID: column.ID}
			if _, selected := e.selectedCells[ref]; !selected || column.Formula != "" {
				continue
			}
			shifted := datamaster.ShiftCellExpression(value, rowIndex-e.selectedRow, columnIndex-sourceColumnIndex)
			e.dataset.Rows[rowIndex].Values[column.ID] = shifted
			if _, err := e.dataset.EvaluateValueAt(rowIndex, columnIndex); err != nil {
				e.dataset = backup
				dialog.ShowError(fmt.Errorf("to‘ldirish bekor qilindi:\n\n%w", err), e.ui.window)
				return
			}
			changed++
		}
	}
	if changed > 0 {
		e.changed(fmt.Sprintf("%d ta katak to‘ldirildi", changed))
	}
}

func (e *dataEditor) dragTarget(start widget.TableCellID, dx, dy float32) widget.TableCellID {
	target := start
	rowPitch := dataCellMinHeight + e.table.Theme().Size(theme.SizeNamePadding)
	target.Row += int(math.Round(float64(dy / rowPitch)))
	remainingX := dx
	if remainingX > 0 {
		for target.Col < len(e.visible) {
			width := e.preferredColumnWidth(e.visible[target.Col-1])
			if remainingX < width/2 {
				break
			}
			remainingX -= width
			target.Col++
		}
	} else if remainingX < 0 {
		for target.Col > 1 {
			width := e.preferredColumnWidth(e.visible[target.Col-2])
			if -remainingX < width/2 {
				break
			}
			remainingX += width
			target.Col--
		}
	}
	if target.Row < 1 {
		target.Row = 1
	}
	if target.Row > len(e.filtered) {
		target.Row = len(e.filtered)
	}
	if target.Col < 1 {
		target.Col = 1
	}
	if target.Col > len(e.visible) {
		target.Col = len(e.visible)
	}
	return target
}

func (e *dataEditor) fillDraggedRange(source, target widget.TableCellID) {
	if source.Row < 1 || source.Row > len(e.filtered) || source.Col < 1 || source.Col > len(e.visible) {
		return
	}
	sourceRow := e.filtered[source.Row-1]
	sourceColumnID := e.visible[source.Col-1]
	sourceColumnIndex := -1
	for index := range e.dataset.Columns {
		if e.dataset.Columns[index].ID == sourceColumnID {
			sourceColumnIndex = index
			break
		}
	}
	if sourceColumnIndex < 0 {
		return
	}
	value := e.dataset.Rows[sourceRow].Values[sourceColumnID]
	startRow, endRow := source.Row, target.Row
	if startRow > endRow {
		startRow, endRow = endRow, startRow
	}
	startCol, endCol := source.Col, target.Col
	if startCol > endCol {
		startCol, endCol = endCol, startCol
	}
	backup := e.dataset.Clone()
	changed := 0
	for tableRow := startRow; tableRow <= endRow; tableRow++ {
		rowIndex := e.filtered[tableRow-1]
		for tableCol := startCol; tableCol <= endCol; tableCol++ {
			if tableRow == source.Row && tableCol == source.Col {
				continue
			}
			columnID := e.visible[tableCol-1]
			columnIndex := -1
			for index := range e.dataset.Columns {
				if e.dataset.Columns[index].ID == columnID {
					columnIndex = index
					break
				}
			}
			if columnIndex < 0 || e.dataset.Columns[columnIndex].Formula != "" {
				continue
			}
			shifted := datamaster.ShiftCellExpression(value, rowIndex-sourceRow, columnIndex-sourceColumnIndex)
			e.dataset.Rows[rowIndex].Values[columnID] = shifted
			if _, err := e.dataset.EvaluateValueAt(rowIndex, columnIndex); err != nil {
				e.dataset = backup
				dialog.ShowError(fmt.Errorf("avtomatik to‘ldirish bekor qilindi:\n\n%w", err), e.ui.window)
				return
			}
			changed++
		}
	}
	if changed > 0 {
		e.changed(fmt.Sprintf("%d ta katak avtomatik to‘ldirildi", changed))
	}
}

func (e *dataEditor) showCellContextMenu(position fyne.Position) {
	menu := fyne.NewMenu("",
		fyne.NewMenuItemWithIcon("Nusxa olish", theme.ContentCopyIcon(), e.copySelection),
		fyne.NewMenuItem("Kesib olish", e.cutSelection),
		fyne.NewMenuItem("Joylash", e.pasteSelection),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItemWithIcon("Ma’lumotni tozalash", theme.ContentClearIcon(), e.clearSelectedCells),
		fyne.NewMenuItem("Yuqoriga qator qo‘shish", e.insertRowAbove),
		fyne.NewMenuItemWithIcon("Tanlangan qatorlarni o‘chirish", theme.DeleteIcon(), e.deleteSelectedRows),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("A–Z saralash", func() { e.sortSelectedColumn(false) }),
		fyne.NewMenuItem("Z–A saralash", func() { e.sortSelectedColumn(true) }),
		fyne.NewMenuItem("Shu qiymat bo‘yicha filtrlash", e.filterByActiveCell),
	)
	widget.ShowPopUpMenuAtPosition(menu, e.ui.window.Canvas(), position)
}

func (e *dataEditor) showColumnContextMenu(columnID int64, position fyne.Position) {
	for index, id := range e.visible {
		if id == columnID {
			e.selectedCol = index
			break
		}
	}
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("A–Z saralash", func() { e.sortSelectedColumn(false) }),
		fyne.NewMenuItem("Z–A saralash", func() { e.sortSelectedColumn(true) }),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItemWithIcon("Qiymatlar bo‘yicha filtr", theme.SearchIcon(), func() { e.showValueFilter(columnID) }),
		fyne.NewMenuItem("Ushbu filtrni tozalash", func() { delete(e.valueFilters, columnID); delete(e.filters, columnID); e.refreshRows() }),
	)
	widget.ShowPopUpMenuAtPosition(menu, e.ui.window.Canvas(), position)
}

func (e *dataEditor) showValueFilter(columnID int64) {
	column := e.dataset.ColumnByID(columnID)
	if column == nil {
		return
	}
	unique := map[string]struct{}{}
	for _, row := range e.dataset.Rows {
		unique[e.dataset.DisplayValue(row, *column)] = struct{}{}
	}
	options := make([]string, 0, len(unique))
	for value := range unique {
		options = append(options, value)
	}
	sort.Strings(options)
	checks := widget.NewCheckGroup(options, nil)
	selected := options
	if active, ok := e.valueFilters[columnID]; ok {
		selected = nil
		for _, value := range options {
			if _, yes := active[value]; yes {
				selected = append(selected, value)
			}
		}
	}
	checks.SetSelected(selected)
	scroll := container.NewVScroll(checks)
	scroll.SetMinSize(fyne.NewSize(420, 420))
	dialog.NewCustomConfirm(column.Name+" filtri", "Qo‘llash", "Bekor qilish", scroll, func(ok bool) {
		if !ok {
			return
		}
		if len(checks.Selected) == len(options) {
			delete(e.valueFilters, columnID)
		} else {
			allowed := map[string]struct{}{}
			for _, value := range checks.Selected {
				allowed[value] = struct{}{}
			}
			e.valueFilters[columnID] = allowed
		}
		e.refreshRows()
	}, e.ui.window).Show()
}

func (e *dataEditor) selectedBounds() (int, int, int, int, bool) {
	minRow, maxRow := len(e.filtered), -1
	minCol, maxCol := len(e.visible), -1
	for displayRow, rowIndex := range e.filtered {
		rowID := e.dataset.Rows[rowIndex].ID
		for displayCol, columnID := range e.visible {
			if _, selected := e.selectedCells[dataCellRef{rowID: rowID, columnID: columnID}]; !selected {
				continue
			}
			if displayRow < minRow {
				minRow = displayRow
			}
			if displayRow > maxRow {
				maxRow = displayRow
			}
			if displayCol < minCol {
				minCol = displayCol
			}
			if displayCol > maxCol {
				maxCol = displayCol
			}
		}
	}
	return minRow, maxRow, minCol, maxCol, maxRow >= 0 && maxCol >= 0
}

func (e *dataEditor) copySelection() {
	minRow, maxRow, minCol, maxCol, ok := e.selectedBounds()
	if !ok {
		e.copyCell()
		return
	}
	lines := make([]string, 0, maxRow-minRow+1)
	for displayRow := minRow; displayRow <= maxRow; displayRow++ {
		rowIndex := e.filtered[displayRow]
		values := make([]string, 0, maxCol-minCol+1)
		for displayCol := minCol; displayCol <= maxCol; displayCol++ {
			column := e.dataset.ColumnByID(e.visible[displayCol])
			values = append(values, e.dataset.DisplayValueAt(e.dataset.Rows[rowIndex], *column, displayRow))
		}
		lines = append(lines, strings.Join(values, "\t"))
	}
	e.ui.window.Clipboard().SetContent(strings.Join(lines, "\n"))
	e.status.SetText(fmt.Sprintf("%d×%d katak nusxalandi", maxRow-minRow+1, maxCol-minCol+1))
}

func (e *dataEditor) cutSelection() {
	e.copySelection()
	e.clearSelectedCells()
}

func (e *dataEditor) pasteSelection() {
	content := strings.ReplaceAll(e.ui.window.Clipboard().Content(), "\r\n", "\n")
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return
	}
	lines := strings.Split(content, "\n")
	grid := make([][]string, len(lines))
	cellCount := 0
	for index, line := range lines {
		grid[index] = strings.Split(line, "\t")
		cellCount += len(grid[index])
	}
	if cellCount > 100 {
		dialog.NewConfirm("Katta hajmdagi ma’lumot", fmt.Sprintf("%d ta katak joylanadi. Davom etilsinmi?", cellCount), func(ok bool) {
			if ok {
				e.pasteGrid(grid)
			}
		}, e.ui.window).Show()
		return
	}
	e.pasteGrid(grid)
}

func (e *dataEditor) pasteGrid(grid [][]string) {
	minRow, maxRow, minCol, maxCol, selected := e.selectedBounds()
	if !selected {
		if e.selectedRow < 0 || e.selectedCol < 0 {
			dialog.ShowInformation("Katak tanlanmagan", "Joylash boshlanadigan katakni tanlang.", e.ui.window)
			return
		}
		minRow, maxRow, minCol, maxCol = e.selectedRow, e.selectedRow, e.selectedCol, e.selectedCol
	}
	targetRows, targetCols := len(grid), 0
	for _, row := range grid {
		if len(row) > targetCols {
			targetCols = len(row)
		}
	}
	if len(grid) == 1 && len(grid[0]) == 1 && (maxRow > minRow || maxCol > minCol) {
		targetRows, targetCols = maxRow-minRow+1, maxCol-minCol+1
	}
	if minCol+targetCols > len(e.visible) {
		dialog.ShowError(fmt.Errorf("joylanadigan ma’lumot %d ta ustun talab qiladi, lekin tanlangan katakdan keyin %d ta ustun bor", targetCols, len(e.visible)-minCol), e.ui.window)
		return
	}
	for len(e.dataset.Rows) < minRow+targetRows {
		e.dataset.AddRow(nil)
	}
	backup := e.dataset.Clone()
	for rowOffset := 0; rowOffset < targetRows; rowOffset++ {
		rowIndex := minRow + rowOffset
		for colOffset := 0; colOffset < targetCols; colOffset++ {
			columnID := e.visible[minCol+colOffset]
			column := e.dataset.ColumnByID(columnID)
			if column == nil || column.Formula != "" {
				continue
			}
			sourceRow := grid[rowOffset%len(grid)]
			value := ""
			if colOffset < len(sourceRow) {
				value = sourceRow[colOffset]
			} else if len(grid) == 1 && len(sourceRow) == 1 {
				value = sourceRow[0]
			}
			value = datamaster.ShiftCellExpression(value, rowOffset, colOffset)
			e.dataset.Rows[rowIndex].Values[columnID] = value
		}
	}
	for rowIndex := minRow; rowIndex < minRow+targetRows; rowIndex++ {
		for colIndex := minCol; colIndex < minCol+targetCols; colIndex++ {
			if _, err := e.dataset.EvaluateValueAt(rowIndex, colIndex); err != nil {
				e.dataset = backup
				dialog.ShowError(fmt.Errorf("joylash bekor qilindi:\n\n%w", err), e.ui.window)
				return
			}
		}
	}
	e.changed(fmt.Sprintf("%d×%d katak joylandi", targetRows, targetCols))
}

func (e *dataEditor) insertRowAbove() {
	index := e.selectedRow
	if index < 0 || index > len(e.dataset.Rows) {
		index = len(e.dataset.Rows)
	}
	e.dataset.AddRow(nil)
	if index < len(e.dataset.Rows)-1 {
		created := e.dataset.Rows[len(e.dataset.Rows)-1]
		copy(e.dataset.Rows[index+1:], e.dataset.Rows[index:len(e.dataset.Rows)-1])
		e.dataset.Rows[index] = created
	}
	for rowIndex := range e.dataset.Rows {
		e.dataset.Rows[rowIndex].Position = rowIndex
	}
	e.changed("Yangi qator qo‘shildi")
}

func (e *dataEditor) sortSelectedColumn(descending bool) {
	if e.selectedCol < 0 || e.selectedCol >= len(e.visible) {
		return
	}
	column := e.dataset.ColumnByID(e.visible[e.selectedCol])
	if column == nil {
		return
	}
	sort.SliceStable(e.dataset.Rows, func(left, right int) bool {
		leftValue := strings.ToLower(e.dataset.DisplayValue(e.dataset.Rows[left], *column))
		rightValue := strings.ToLower(e.dataset.DisplayValue(e.dataset.Rows[right], *column))
		if descending {
			return leftValue > rightValue
		}
		return leftValue < rightValue
	})
	for rowIndex := range e.dataset.Rows {
		e.dataset.Rows[rowIndex].Position = rowIndex
	}
	e.changed("Jadval saralandi")
}

func (e *dataEditor) showMultiSort() {
	options := []string{"—"}
	columnIDs := map[string]int64{}
	for _, column := range e.dataset.Columns {
		options = append(options, column.Name)
		columnIDs[column.Name] = column.ID
	}
	selectors := []*widget.Select{widget.NewSelect(options, nil), widget.NewSelect(options, nil), widget.NewSelect(options, nil)}
	descending := []*widget.Check{widget.NewCheck("Kamayish tartibida", nil), widget.NewCheck("Kamayish tartibida", nil), widget.NewCheck("Kamayish tartibida", nil)}
	for _, selector := range selectors {
		selector.SetSelected("—")
	}
	content := container.NewVBox()
	for index := range selectors {
		content.Add(container.NewBorder(nil, nil, widget.NewLabel(fmt.Sprintf("%d.", index+1)), descending[index], selectors[index]))
	}
	dialog.NewCustomConfirm("Ko‘p ustunli saralash", "Saralash", "Bekor qilish", content, func(ok bool) {
		if !ok {
			return
		}
		type rule struct {
			id         int64
			descending bool
		}
		var rules []rule
		for index, selector := range selectors {
			if id := columnIDs[selector.Selected]; id != 0 {
				rules = append(rules, rule{id: id, descending: descending[index].Checked})
			}
		}
		if len(rules) == 0 {
			return
		}
		sort.SliceStable(e.dataset.Rows, func(left, right int) bool {
			for _, current := range rules {
				column := e.dataset.ColumnByID(current.id)
				leftValue := strings.ToLower(e.dataset.DisplayValue(e.dataset.Rows[left], *column))
				rightValue := strings.ToLower(e.dataset.DisplayValue(e.dataset.Rows[right], *column))
				if leftValue == rightValue {
					continue
				}
				if current.descending {
					return leftValue > rightValue
				}
				return leftValue < rightValue
			}
			return false
		})
		for index := range e.dataset.Rows {
			e.dataset.Rows[index].Position = index
		}
		e.changed("Jadval bir nechta ustun bo‘yicha saralandi")
	}, e.ui.window).Show()
}

func (e *dataEditor) showFreezeDialog() {
	rows := widget.NewEntry()
	columns := widget.NewEntry()
	rows.SetText(strconv.Itoa(e.frozenRows))
	columns.SetText(strconv.Itoa(e.frozenCols))
	dialog.NewForm("Qator va ustunlarni muzlatish", "Qo‘llash", "Bekor qilish", []*widget.FormItem{
		widget.NewFormItem("Ma’lumot qatorlari", rows),
		widget.NewFormItem("Ma’lumot ustunlari", columns),
	}, func(ok bool) {
		if !ok {
			return
		}
		rowCount, rowErr := strconv.Atoi(strings.TrimSpace(rows.Text))
		columnCount, columnErr := strconv.Atoi(strings.TrimSpace(columns.Text))
		if rowErr != nil || columnErr != nil || rowCount < 0 || columnCount < 0 || rowCount > len(e.filtered) || columnCount > len(e.visible) {
			dialog.ShowError(fmt.Errorf("qator 0–%d, ustun 0–%d oralig‘ida bo‘lishi kerak", len(e.filtered), len(e.visible)), e.ui.window)
			return
		}
		e.frozenRows, e.frozenCols = rowCount, columnCount
		e.table.StickyRowCount = rowCount + 1
		e.table.StickyColumnCount = columnCount + 1
		e.table.Refresh()
	}, e.ui.window).Show()
}

func (e *dataEditor) filterByActiveCell() {
	if e.selectedRow < 0 || e.selectedRow >= len(e.dataset.Rows) || e.selectedCol < 0 || e.selectedCol >= len(e.visible) {
		return
	}
	columnID := e.visible[e.selectedCol]
	column := e.dataset.ColumnByID(columnID)
	if column == nil {
		return
	}
	e.filters[columnID] = e.dataset.DisplayValue(e.dataset.Rows[e.selectedRow], *column)
	e.refreshRows()
	e.status.SetText("Tanlangan qiymat bo‘yicha filtrlandi")
}

func (e *dataEditor) showFindReplace(withReplace bool) {
	find := widget.NewEntry()
	find.SetPlaceHolder("Qidiriladigan matn")
	items := []*widget.FormItem{widget.NewFormItem("Qidirish", find)}
	var replace *widget.Entry
	if withReplace {
		replace = widget.NewEntry()
		replace.SetPlaceHolder("Yangi matn")
		items = append(items, widget.NewFormItem("Almashtirish", replace))
	}
	title, confirm := "Qidirish", "Barchasini topish"
	if withReplace {
		title, confirm = "Qidirish va almashtirish", "Barchasini almashtirish"
	}
	dialog.NewForm(title, confirm, "Bekor qilish", items, func(ok bool) {
		if !ok || strings.TrimSpace(find.Text) == "" {
			return
		}
		needle := strings.ToLower(find.Text)
		if !withReplace {
			e.selectedCells = map[dataCellRef]struct{}{}
			for _, rowIndex := range e.filtered {
				for _, columnID := range e.visible {
					column := e.dataset.ColumnByID(columnID)
					if column != nil && strings.Contains(strings.ToLower(e.dataset.DisplayValue(e.dataset.Rows[rowIndex], *column)), needle) {
						e.selectedCells[dataCellRef{rowID: e.dataset.Rows[rowIndex].ID, columnID: columnID}] = struct{}{}
					}
				}
			}
			e.table.Refresh()
			e.updateRowStatus()
			e.status.SetText(fmt.Sprintf("%d ta mos katak topildi", len(e.selectedCells)))
			return
		}
		count := 0
		for rowIndex := range e.dataset.Rows {
			for _, column := range e.dataset.Columns {
				if column.Formula != "" {
					continue
				}
				raw := e.dataset.Rows[rowIndex].Values[column.ID]
				if strings.Contains(strings.ToLower(raw), needle) {
					e.dataset.Rows[rowIndex].Values[column.ID] = replaceInsensitive(raw, find.Text, replace.Text)
					count++
				}
			}
		}
		if count > 0 {
			e.changed(fmt.Sprintf("%d ta katakda matn almashtirildi", count))
		}
	}, e.ui.window).Show()
}

func replaceInsensitive(value, old, replacement string) string {
	if old == "" {
		return value
	}
	lowerValue, lowerOld := strings.ToLower(value), strings.ToLower(old)
	var result strings.Builder
	for {
		index := strings.Index(lowerValue, lowerOld)
		if index < 0 {
			result.WriteString(value)
			return result.String()
		}
		result.WriteString(value[:index])
		result.WriteString(replacement)
		value = value[index+len(old):]
		lowerValue = lowerValue[index+len(old):]
	}
}

func (e *dataEditor) deleteSelectedRows() {
	selected := make(map[int64]struct{}, len(e.selectedRows)+1)
	for id := range e.selectedRows {
		selected[id] = struct{}{}
	}
	if len(selected) == 0 && e.selectedRow >= 0 && e.selectedRow < len(e.dataset.Rows) {
		selected[e.dataset.Rows[e.selectedRow].ID] = struct{}{}
	}
	if len(selected) == 0 {
		dialog.ShowInformation("Qator tanlanmagan", "Birinchi ustundagi katakchalar orqali bir yoki bir nechta qatorni tanlang.", e.ui.window)
		return
	}
	dialog.NewConfirm("Qatorlarni o‘chirish", fmt.Sprintf("Tanlangan %d ta qator o‘chirilsinmi?", len(selected)), func(ok bool) {
		if !ok {
			return
		}
		for index := len(e.dataset.Rows) - 1; index >= 0; index-- {
			if _, remove := selected[e.dataset.Rows[index].ID]; remove {
				e.dataset.DeleteRow(index)
			}
		}
		e.selectedRows = map[int64]struct{}{}
		e.selectedCells = map[dataCellRef]struct{}{}
		e.changed(fmt.Sprintf("%d ta qator o‘chirildi", len(selected)))
	}, e.ui.window).Show()
}

func (e *dataEditor) clearSelectedCells() {
	selected := make(map[dataCellRef]struct{}, len(e.selectedCells)+1)
	for ref := range e.selectedCells {
		selected[ref] = struct{}{}
	}
	if len(selected) == 0 && e.selectedRow >= 0 && e.selectedRow < len(e.dataset.Rows) && e.selectedCol >= 0 && e.selectedCol < len(e.visible) {
		selected[dataCellRef{rowID: e.dataset.Rows[e.selectedRow].ID, columnID: e.visible[e.selectedCol]}] = struct{}{}
	}
	if len(selected) == 0 {
		dialog.ShowInformation("Katak tanlanmagan", "Ko‘p katak tanlash rejimini yoqing va kerakli kataklarni belgilang.", e.ui.window)
		return
	}
	cleared := 0
	for rowIndex := range e.dataset.Rows {
		row := &e.dataset.Rows[rowIndex]
		for ref := range selected {
			if ref.rowID != row.ID {
				continue
			}
			column := e.dataset.ColumnByID(ref.columnID)
			if column != nil && column.Formula == "" {
				delete(row.Values, ref.columnID)
				cleared++
			}
		}
	}
	if cleared == 0 {
		return
	}
	e.selectedCells = map[dataCellRef]struct{}{}
	e.changed(fmt.Sprintf("%d ta katak tozalandi", cleared))
}

func (e *dataEditor) addColumn() {
	name := widget.NewEntry()
	dialog.NewForm("Ustun qo‘shish", "Qo‘shish", "Bekor qilish", []*widget.FormItem{widget.NewFormItem("Nomi", name)}, func(ok bool) {
		if !ok || strings.TrimSpace(name.Text) == "" {
			return
		}
		if e.hasColumnName(name.Text, 0) {
			dialog.ShowError(fmt.Errorf("bu nomli ustun mavjud"), e.ui.window)
			return
		}
		id := e.dataset.AddColumn(name.Text)
		e.visible = append(e.visible, id)
		e.changed("Ustun qo‘shildi")
		e.render()
	}, e.ui.window).Show()
}

func (e *dataEditor) renameColumn() {
	index := e.selectedColumnIndex()
	if index < 0 {
		return
	}
	name := widget.NewEntry()
	name.SetText(e.dataset.Columns[index].Name)
	dialog.NewForm("Ustun nomi", "Saqlash", "Bekor qilish", []*widget.FormItem{widget.NewFormItem("Nomi", name)}, func(ok bool) {
		if ok && strings.TrimSpace(name.Text) != "" {
			if e.hasColumnName(name.Text, e.dataset.Columns[index].ID) {
				dialog.ShowError(fmt.Errorf("bu nomli ustun mavjud"), e.ui.window)
				return
			}
			e.dataset.RenameColumn(e.dataset.Columns[index].ID, name.Text)
			e.changed("Ustun nomi o‘zgartirildi")
			e.render()
		}
	}, e.ui.window).Show()
}

func (e *dataEditor) deleteColumn() {
	index := e.selectedColumnIndex()
	if index < 0 {
		return
	}
	name := e.dataset.Columns[index].Name
	dialog.NewConfirm("Ustunni o‘chirish", fmt.Sprintf("“%s” ustuni va undagi barcha qiymatlar o‘chirilsinmi?", name), func(ok bool) {
		if !ok {
			return
		}
		e.dataset.DeleteColumn(index)
		e.visible = nil
		for _, column := range e.dataset.Columns {
			e.visible = append(e.visible, column.ID)
		}
		e.changed("Ustun o‘chirildi")
		e.render()
	}, e.ui.window).Show()
}

func (e *dataEditor) moveColumn(offset int) {
	index := e.selectedColumnIndex()
	if e.dataset.MoveColumn(index, offset) {
		e.visible = nil
		for _, column := range e.dataset.Columns {
			e.visible = append(e.visible, column.ID)
		}
		e.changed("Ustun o‘rni almashtirildi")
		e.render()
	}
}

func (e *dataEditor) addComputedColumn() {
	var options []string
	sources := map[string]int64{}
	for _, column := range e.dataset.Columns {
		if column.Formula == "" {
			label := e.columnLabel(column)
			options = append(options, label)
			sources[label] = column.ID
		}
	}
	if len(options) == 0 {
		dialog.ShowInformation("Manba ustun yo‘q", "Avval tug‘ilgan yil kabi oddiy ustun yarating.", e.ui.window)
		return
	}
	name := widget.NewEntry()
	name.SetText("Yosh")
	source := widget.NewSelect(options, nil)
	source.SetSelected(options[0])
	dialog.NewForm("Hozirgi yildan ayirish", "Qo‘shish", "Bekor qilish", []*widget.FormItem{
		widget.NewFormItem("Yangi ustun", name), widget.NewFormItem("Manba yil ustuni", source),
	}, func(ok bool) {
		if !ok || strings.TrimSpace(name.Text) == "" {
			return
		}
		if e.hasColumnName(name.Text, 0) {
			dialog.ShowError(fmt.Errorf("bu nomli ustun mavjud"), e.ui.window)
			return
		}
		id := e.dataset.AddComputedColumn(name.Text, sources[source.Selected])
		e.visible = append(e.visible, id)
		e.changed("Hisoblanadigan ustun qo‘shildi")
		e.render()
	}, e.ui.window).Show()
}

func (e *dataEditor) chooseVisibleColumns() {
	options := make([]string, 0, len(e.dataset.Columns))
	selected := make([]string, 0, len(e.visible))
	visibleSet := map[int64]struct{}{}
	for _, id := range e.visible {
		visibleSet[id] = struct{}{}
	}
	for _, column := range e.dataset.Columns {
		label := e.columnLabel(column)
		options = append(options, label)
		if _, ok := visibleSet[column.ID]; ok {
			selected = append(selected, label)
		}
	}
	checks := widget.NewCheckGroup(options, nil)
	checks.SetSelected(selected)
	dialog.NewCustomConfirm("Ko‘rinadigan ustunlar", "Qo‘llash", "Bekor qilish", container.NewVScroll(checks), func(ok bool) {
		if !ok {
			return
		}
		if len(checks.Selected) == 0 {
			dialog.ShowInformation("Ustun tanlanmagan", "Kamida bitta ustunni tanlang.", e.ui.window)
			return
		}
		e.visible = nil
		chosen := map[int64]struct{}{}
		for _, label := range checks.Selected {
			chosen[e.labels[label]] = struct{}{}
		}
		for _, column := range e.dataset.Columns {
			if _, ok := chosen[column.ID]; ok {
				e.visible = append(e.visible, column.ID)
			}
		}
		e.resizeColumns()
		e.table.Refresh()
		e.updateRowStatus()
	}, e.ui.window).Show()
}

func (e *dataEditor) applyFilter() {
	id := e.labels[e.filterCol.Selected]
	if id == 0 {
		return
	}
	query := strings.TrimSpace(e.filterEntry.Text)
	if query == "" {
		delete(e.filters, id)
	} else {
		e.filters[id] = query
	}
	e.refreshRows()
	e.status.SetText(fmt.Sprintf("Filtrlangan: %d / %d qator", len(e.filtered), len(e.dataset.Rows)))
}

func (e *dataEditor) runSQLCommand(raw string) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(raw), ":s=") {
		dialog.ShowInformation("SQL buyrug‘i", "Buyruq :s= bilan boshlanishi kerak. Masalan:\n:s= SELECT * FROM data WHERE \"Ism\" LIKE 'A%'", e.ui.window)
		return
	}
	query := strings.TrimSpace(raw[len(":s="):])
	var result datamaster.Table
	e.ui.runTask(e.ui.window, "SQL so‘rovi bajarilmoqda", func() (string, error) {
		var err error
		result, err = datamaster.QueryDataset(e.dataset, query)
		return "", err
	}, func(string) {
		e.showSQLResult(result)
	})
}

func (e *dataEditor) showSQLResult(result datamaster.Table) {
	if len(result.Headers) == 0 {
		dialog.ShowInformation("SQL natijasi", "So‘rov ustun qaytarmadi.", e.ui.window)
		return
	}
	resultTable := widget.NewTable(
		func() (int, int) { return len(result.Rows) + 1, len(result.Headers) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.TableCellID, object fyne.CanvasObject) {
			label := object.(*widget.Label)
			label.TextStyle = fyne.TextStyle{Bold: id.Row == 0}
			if id.Row == 0 {
				label.SetText(result.Headers[id.Col])
				return
			}
			if id.Row-1 < len(result.Rows) && id.Col < len(result.Rows[id.Row-1]) {
				label.SetText(result.Rows[id.Row-1][id.Col])
			} else {
				label.SetText("")
			}
		},
	)
	resultTable.StickyRowCount = 1
	for columnIndex, header := range result.Headers {
		maxRunes := len([]rune(header))
		limit := len(result.Rows)
		if limit > 200 {
			limit = 200
		}
		for rowIndex := 0; rowIndex < limit; rowIndex++ {
			if columnIndex < len(result.Rows[rowIndex]) {
				length := len([]rune(result.Rows[rowIndex][columnIndex]))
				if length > maxRunes {
					maxRunes = length
				}
			}
		}
		width := float32(maxRunes*9 + 36)
		if width < 110 {
			width = 110
		}
		if width > 360 {
			width = 360
		}
		resultTable.SetColumnWidth(columnIndex, width)
	}

	resultWindow := e.ui.newToolWindow("SQL natijasi")
	resultWindow.Resize(fyne.NewSize(980, 700))
	copyResult := widget.NewButtonWithIcon("Nusxalash", theme.ContentCopyIcon(), func() {
		lines := []string{strings.Join(result.Headers, "\t")}
		for _, row := range result.Rows {
			lines = append(lines, strings.Join(row, "\t"))
		}
		resultWindow.Clipboard().SetContent(strings.Join(lines, "\n"))
	})
	saveResult := widget.NewButtonWithIcon("Yangi baza sifatida saqlash", theme.DocumentSaveIcon(), func() {
		e.saveSQLResult(result, resultWindow)
	})
	header := container.NewBorder(nil, nil,
		widget.NewLabel(fmt.Sprintf("%d qator • %d ustun", len(result.Rows), len(result.Headers))),
		container.NewHBox(copyResult, saveResult))
	resultWindow.SetContent(container.NewBorder(header, nil, nil, nil, resultTable))
	resultWindow.Show()
}

func (e *dataEditor) saveSQLResult(result datamaster.Table, parent fyne.Window) {
	name := widget.NewEntry()
	name.SetPlaceHolder("Masalan: SQL natijasi")
	dialog.NewForm("Natijani baza sifatida saqlash", "Saqlash", "Bekor qilish", []*widget.FormItem{
		widget.NewFormItem("Baza nomi", name),
	}, func(ok bool) {
		if !ok {
			return
		}
		dataset, err := e.ui.dataStore.Create(name.Text, 0)
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		plan, err := datamaster.PrepareImport(dataset, []datamaster.Table{result})
		if err == nil {
			err = e.ui.dataStore.Save(plan.Result)
		}
		if err != nil {
			_ = e.ui.dataStore.Delete(dataset.Database.ID)
			dialog.ShowError(err, parent)
			return
		}
		dialog.ShowInformation("Saqlandi", "SQL natijasi yangi Data Master bazasi sifatida saqlandi.", parent)
	}, parent).Show()
}

func (e *dataEditor) importFiles() {
	pickFiles(e.ui.window, "CSV va Excel fayllarni tanlash", []string{".csv", ".xlsx"}, func(paths []string) {
		var plan *datamaster.ImportPlan
		e.ui.runTask(e.ui.window, "Ma’lumotlar o‘qilmoqda", func() (string, error) {
			tables := make([]datamaster.Table, 0, len(paths))
			for _, path := range paths {
				table, err := datamaster.ReadTable(path)
				if err != nil {
					return "", err
				}
				tables = append(tables, table)
			}
			var err error
			plan, err = datamaster.PrepareImport(e.dataset, tables)
			return "", err
		}, func(string) { e.confirmImportPlan(plan, "Import") })
	})
}

func (e *dataEditor) confirmImportPlan(plan *datamaster.ImportPlan, title string) {
	if plan == nil {
		return
	}
	apply := func(includeDuplicates bool) {
		if includeDuplicates {
			plan.IncludeDuplicates()
		}
		e.dataset = plan.Result
		e.visible = nil
		for _, column := range e.dataset.Columns {
			e.visible = append(e.visible, column.ID)
		}
		e.changed(fmt.Sprintf("%d qator import qilindi", plan.AddedRows))
		e.render()
	}
	if plan.DuplicateRows == 0 {
		apply(false)
		return
	}
	message := fmt.Sprintf("%d ta takroriy qator topildi. Ularni ham bazaga qo‘shishni tasdiqlaysizmi?\n\nTasdiqlamasangiz, faqat yangi qatorlar qo‘shiladi.", plan.DuplicateRows)
	dialog.NewCustomConfirm(title+": dublikatlar", "Dublikatlarni qo‘shish", "O‘tkazib yuborish", widget.NewLabel(message), apply, e.ui.window).Show()
}

func (e *dataEditor) mergeDatabase() {
	items, err := e.ui.dataStore.CompatibleDatabases(e.dataset)
	if err != nil {
		dialog.ShowError(err, e.ui.window)
		return
	}
	if len(items) == 0 {
		dialog.ShowInformation("Mos baza yo‘q", "Ustun nomlari bir xil bo‘lgan boshqa baza topilmadi.", e.ui.window)
		return
	}
	options := make([]string, len(items))
	byName := map[string]int64{}
	for i, item := range items {
		options[i] = fmt.Sprintf("%s (%d qator)", item.Name, item.RowCount)
		byName[options[i]] = item.ID
	}
	selectBox := widget.NewSelect(options, nil)
	selectBox.SetSelected(options[0])
	dialog.NewCustomConfirm("Bazani qo‘shish", "Qo‘shish", "Bekor qilish", selectBox, func(ok bool) {
		if !ok {
			return
		}
		source, err := e.ui.dataStore.Load(byName[selectBox.Selected])
		if err != nil {
			dialog.ShowError(err, e.ui.window)
			return
		}
		plan, err := datamaster.MergeDatasets(e.dataset, source)
		if err != nil {
			dialog.ShowError(err, e.ui.window)
			return
		}
		e.confirmImportPlan(plan, "Bazalarni birlashtirish")
	}, e.ui.window).Show()
}

func (e *dataEditor) exportData() {
	options := make([]string, 0, len(e.dataset.Columns))
	for _, column := range e.dataset.Columns {
		options = append(options, e.columnLabel(column))
	}
	checks := widget.NewCheckGroup(options, nil)
	checks.SetSelected(options)
	selectAll := widget.NewButton("Barchasini tanlash", func() { checks.SetSelected(options) })
	selectVisible := widget.NewButton("Faqat ko‘rinayotganlar", func() {
		visibleSet := map[int64]struct{}{}
		for _, id := range e.visible {
			visibleSet[id] = struct{}{}
		}
		var selected []string
		for _, column := range e.dataset.Columns {
			if _, ok := visibleSet[column.ID]; ok {
				selected = append(selected, e.columnLabel(column))
			}
		}
		checks.SetSelected(selected)
	})
	format := widget.NewSelect([]string{"Excel (.xlsx)", "CSV (.csv)"}, nil)
	format.SetSelected("Excel (.xlsx)")
	filteredOnly := widget.NewCheck("Faqat hozir filtrlangan qatorlar", nil)
	outputDir := widget.NewEntry()
	outputDir.Disable()
	home, _ := os.UserHomeDir()
	defaultDir := filepath.Join(home, "Downloads", "Futsuga Office", "Exports")
	outputDir.SetText(defaultDir)
	name := widget.NewEntry()
	name.SetText(timestampedName(strings.ReplaceAll(e.dataset.Database.Name, " ", "_"), ".xlsx"))
	exportWindow := e.ui.newToolWindow("Data Master eksport")
	exportWindow.Resize(fyne.NewSize(820, 650))
	chooseFolder := widget.NewButtonWithIcon("Boshqa papka", theme.FolderOpenIcon(), func() { pickFolder(exportWindow, outputDir.SetText) })
	format.OnChanged = func(value string) {
		extension := ".xlsx"
		if strings.HasPrefix(value, "CSV") {
			extension = ".csv"
		}
		name.SetText(strings.TrimSuffix(name.Text, filepath.Ext(name.Text)) + extension)
	}

	left := container.NewBorder(
		container.NewVBox(heading("Ustunlar"), container.NewHBox(selectAll, selectVisible)),
		nil, nil, nil, container.NewVScroll(checks),
	)
	right := container.NewVBox(
		heading("Natija"),
		widget.NewForm(
			widget.NewFormItem("Format", format),
			widget.NewFormItem("Fayl nomi", name),
		),
		filteredOnly,
		widget.NewLabel("Natija papkasi"),
		outputDir,
		chooseFolder,
		widget.NewLabel("Papka tanlanmasa standart Downloads/Futsuga Office/Exports ishlatiladi."),
	)
	split := container.NewHSplit(left, container.NewPadded(right))
	split.Offset = 0.52
	cancel := widget.NewButton("Bekor qilish", exportWindow.Close)
	run := widget.NewButtonWithIcon("Eksport qilish", theme.UploadIcon(), func() {
		if len(checks.Selected) == 0 || outputDir.Text == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "Kamida bitta ustunni tanlang.", exportWindow)
			return
		}
		ids := make([]int64, 0, len(checks.Selected))
		chosen := map[int64]struct{}{}
		for _, label := range checks.Selected {
			chosen[e.labels[label]] = struct{}{}
		}
		for _, column := range e.dataset.Columns {
			if _, ok := chosen[column.ID]; ok {
				ids = append(ids, column.ID)
			}
		}
		rows := make([]int, len(e.dataset.Rows))
		for i := range rows {
			rows[i] = i
		}
		if filteredOnly.Checked {
			rows = append([]int(nil), e.filtered...)
		}
		extension := ".xlsx"
		if strings.HasPrefix(format.Selected, "CSV") {
			extension = ".csv"
		}
		output := operations.UniqueOutput(outputDir.Text, name.Text, extension)
		e.ui.runTask(exportWindow, "Eksport qilinmoqda", func() (string, error) {
			if extension == ".csv" {
				return output, datamaster.ExportCSV(e.dataset, rows, ids, output)
			}
			return output, datamaster.ExportXLSX(e.dataset, rows, ids, output)
		}, func(result string) {
			_ = e.ui.store.Add(history.Item{Action: "data_master_export", Title: "Data Master eksport", Output: result, Kind: "excel", Success: true})
			dialog.ShowInformation("Tayyor", "Natija yaratildi:\n"+result, exportWindow)
		})
	})
	run.Importance = widget.HighImportance
	exportWindow.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), cancel, run), nil, nil, split))
	exportWindow.Show()
}
