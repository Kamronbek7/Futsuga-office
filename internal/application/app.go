package application

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	native "github.com/sqweek/dialog"

	"inviprog.uz/futsuga-office/assets"
	"inviprog.uz/futsuga-office/internal/datamaster"
	"inviprog.uz/futsuga-office/internal/history"
)

type actionDef struct {
	title    string
	detail   string
	keywords string
	open     func()
}

type UI struct {
	app        fyne.App
	window     fyne.Window
	store      *history.Store
	dataStore  *datamaster.Store
	activeData *dataEditor
	content    *fyne.Container
	sidebar    *container.Scroll
	body       *fyne.Container
	sideOpen   bool
	actions    []actionDef
	search     *widget.Entry
	themeMode  string
	logo       fyne.Resource
}

func Run() error {
	store, err := history.Open()
	if err != nil {
		return fmt.Errorf("tarix bazasini ochish: %w", err)
	}
	defer store.Close()
	dataStore, err := datamaster.Open()
	if err != nil {
		return fmt.Errorf("Data Master bazasini ochish: %w", err)
	}
	defer dataStore.Close()

	a := app.NewWithID("uz.inviprog.futsugaoffice")
	logo := fyne.NewStaticResource("futsuga-office.png", assets.LogoPNG)
	a.SetIcon(logo)
	mode := a.Preferences().StringWithFallback("theme", "system")
	a.Settings().SetTheme(futsugaTheme{mode: mode})
	w := a.NewWindow("Futsuga Office")
	w.SetIcon(logo)
	w.Resize(fyne.NewSize(1152, 864))
	w.SetMaster()

	u := &UI{app: a, window: w, store: store, dataStore: dataStore, themeMode: mode, logo: logo}
	u.actions = []actionDef{
		{title: "Excel fayllarni birlashtirish", detail: "Bir nechta XLSX jadvalini ustun nomlari böyicha jamlash", keywords: "excel xlsx jadval qöshish jamlash merge", open: u.showExcelMerge},
		{title: "Jadvalni töldirish", detail: "Boshqa Excel fayldagi qiymatlar bilan bösh kataklarni töldirish", keywords: "excel manba ustun mapping töldirish", open: u.showExcelFill},
		{title: "PDF va rasmlarni birlashtirish", detail: "PDF, JPG va PNG fayllaridan tartiblangan PDF yaratish", keywords: "pdf rasm jpg png birlashtirish qöshish", open: u.showPDFMerge},
		{title: "PDF’ni ajratish", detail: "PDF sahifalarini alohida yoki guruhlab saqlash", keywords: "pdf split bölish sahifa ajratish", open: u.showPDFSplit},
		{title: "Shablondan hujjat yaratish", detail: "DOCX shablondagi {{maydon}}larni XLSX yoki CSV bilan töldirish", keywords: "word docx shablon excel csv hujjat", open: u.showTemplateFill},
		{title: "Data Master", detail: "Markazlashgan bazalar, import, filtr va eksport", keywords: "data master baza csv excel sqlite jadval ma'lumot", open: u.showDataMaster},
		{title: "SQLite ish maydoni", detail: "SQLite faylini faqat o‘qish rejimida SQL orqali ko‘rish", keywords: "sqlite sql select query database jadval", open: u.showSQLiteWorkspace},
	}
	u.build()
	w.ShowAndRun()
	return nil
}

func (u *UI) build() {
	u.content = container.NewMax()
	u.search = widget.NewEntry()
	u.search.SetPlaceHolder("Amalni qidiring…")
	u.search.OnChanged = func(query string) {
		if strings.TrimSpace(query) == "" {
			u.showHome()
			return
		}
		u.showSearch(query)
	}

	brand := container.NewHBox(widget.NewIcon(u.logo), widget.NewLabelWithStyle("Futsuga Office", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	dataMasterButton := widget.NewButton("Data Master", u.showDataMaster)
	dataMasterButton.Importance = widget.HighImportance
	sidebar := container.NewVBox(
		brand,
		widget.NewSeparator(),
		sectionLabel("ASOSIY"),
		widget.NewButtonWithIcon("Bosh sahifa", theme.HomeIcon(), func() { u.search.SetText(""); u.showHome() }),
		sectionLabel("MA’LUMOT MARKAZI"),
		dataMasterButton,
		widget.NewButtonWithIcon("SQLite", theme.StorageIcon(), u.showSQLiteWorkspace),
		sectionLabel("VOSITALAR"),
		widget.NewButton("Excel", u.showExcelPage),
		widget.NewButton("PDF", u.showPDFPage),
		widget.NewButton("Hujjat yaratish", u.showTemplateFill),
		sectionLabel("KUTUBXONA"),
		widget.NewButton("Shablonlar", u.showTemplatesPage),
		widget.NewButton("Natijalar", u.showHistory),
		widget.NewSeparator(),
		widget.NewButtonWithIcon("Sozlamalar", theme.SettingsIcon(), u.showSettings),
	)
	sideScroll := container.NewVScroll(sidebar)
	sideScroll.SetMinSize(fyne.NewSize(230, 0))
	u.sidebar = sideScroll
	u.sideOpen = true

	searchIcon := widget.NewIcon(theme.SearchIcon())
	menuButton := widget.NewButtonWithIcon("", theme.MenuIcon(), func() { u.setSidebarVisible(!u.sideOpen) })
	top := container.NewBorder(nil, nil, container.NewHBox(menuButton, searchIcon), widget.NewLabel("Ctrl+K"), u.search)
	body := container.NewBorder(top, nil, sideScroll, nil, u.content)
	u.body = body
	u.window.SetContent(body)
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { u.window.Canvas().Focus(u.search) })
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.activeData != nil {
			u.activeData.save()
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.activeData != nil {
			u.activeData.showFindReplace(false)
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyH, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.activeData != nil {
			u.activeData.showFindReplace(true)
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyZ, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.activeData != nil {
			u.activeData.undo()
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyY, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.activeData != nil {
			u.activeData.redo()
		}
	})
	u.window.Canvas().AddShortcut(&fyne.ShortcutCopy{}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.copySelection()
		}
	})
	u.window.Canvas().AddShortcut(&fyne.ShortcutCut{}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.cutSelection()
		}
	})
	u.window.Canvas().AddShortcut(&fyne.ShortcutPaste{}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.pasteSelection()
		}
	})
	u.window.Canvas().AddShortcut(&fyne.ShortcutSelectAll{}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.selectAllCells()
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyDelete}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.clearSelectedCells()
		}
	})
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyEnter, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if u.dataGridShortcutAllowed() {
			u.activeData.fillSelectionWithActiveValue()
		}
	})
	for _, movement := range []struct {
		key      fyne.KeyName
		modifier fyne.KeyModifier
		row, col int
		extend   bool
	}{
		{fyne.KeyUp, 0, -1, 0, false}, {fyne.KeyDown, 0, 1, 0, false},
		{fyne.KeyLeft, 0, 0, -1, false}, {fyne.KeyRight, 0, 0, 1, false},
		{fyne.KeyEnter, 0, 1, 0, false},
		{fyne.KeyTab, 0, 0, 1, false}, {fyne.KeyTab, fyne.KeyModifierShift, 0, -1, false},
		{fyne.KeyUp, fyne.KeyModifierShift, -1, 0, true}, {fyne.KeyDown, fyne.KeyModifierShift, 1, 0, true},
		{fyne.KeyLeft, fyne.KeyModifierShift, 0, -1, true}, {fyne.KeyRight, fyne.KeyModifierShift, 0, 1, true},
	} {
		move := movement
		u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: move.key, Modifier: move.modifier}, func(fyne.Shortcut) {
			if u.dataGridShortcutAllowed() {
				u.activeData.moveActiveCell(move.row, move.col, move.extend)
			}
		})
	}
	for _, edge := range []struct {
		key              fyne.KeyName
		modifier         fyne.KeyModifier
		rowEdge, colEdge int
	}{
		{fyne.KeyHome, 0, 0, -1}, {fyne.KeyEnd, 0, 0, 1},
		{fyne.KeyHome, fyne.KeyModifierControl, -1, -1}, {fyne.KeyEnd, fyne.KeyModifierControl, 1, 1},
		{fyne.KeyUp, fyne.KeyModifierControl, -1, 0}, {fyne.KeyDown, fyne.KeyModifierControl, 1, 0},
		{fyne.KeyLeft, fyne.KeyModifierControl, 0, -1}, {fyne.KeyRight, fyne.KeyModifierControl, 0, 1},
	} {
		target := edge
		u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: target.key, Modifier: target.modifier}, func(fyne.Shortcut) {
			if u.dataGridShortcutAllowed() {
				u.activeData.moveActiveToEdge(target.rowEdge, target.colEdge)
			}
		})
	}
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyB, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		u.setSidebarVisible(!u.sideOpen)
	})
	u.showHome()
}

func (u *UI) dataGridShortcutAllowed() bool {
	if u.activeData == nil {
		return false
	}
	switch u.window.Canvas().Focused().(type) {
	case *widget.Entry, *inlineCellEntry:
		return false
	default:
		return true
	}
}

func (u *UI) setSidebarVisible(visible bool) {
	if u.sidebar == nil {
		return
	}
	u.sideOpen = visible
	if visible {
		u.sidebar.Show()
	} else {
		u.sidebar.Hide()
	}
	if u.body != nil {
		u.body.Refresh()
	}
}

func sectionLabel(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.TextStyle = fyne.TextStyle{Bold: true}
	return l
}

func heading(text string) *widget.Label {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.Importance = widget.HighImportance
	return l
}

func (u *UI) setPage(object fyne.CanvasObject) {
	u.activeData = nil
	u.content.RemoveAll()
	u.content.Add(container.NewPadded(object))
	u.content.Refresh()
}

func (u *UI) showHome() {
	cards := make([]fyne.CanvasObject, 0, 4)
	for _, action := range u.actions {
		if action.title == "Jadvalni töldirish" {
			continue
		}
		cards = append(cards, actionCard(action))
		if len(cards) == 4 {
			break
		}
	}
	recent := u.recentList(4, "")
	u.setPage(container.NewVScroll(container.NewVBox(
		heading("Xayrli kun"),
		widget.NewLabel("Kerakli amalni tanlang yoki yuqoridan qidiring."),
		widget.NewSeparator(),
		heading("Ma’lumot markazi"),
		actionCard(u.actions[5]),
		heading("Tezkor amallar"),
		container.NewGridWithColumns(2, cards...),
		heading("Oxirgi natijalar"),
		recent,
	)))
}

func actionCard(action actionDef) fyne.CanvasObject {
	button := widget.NewButtonWithIcon("Boshlash", theme.NavigateNextIcon(), action.open)
	button.Importance = widget.HighImportance
	return widget.NewCard(action.title, action.detail, button)
}

func (u *UI) showSearch(query string) {
	query = strings.ToLower(strings.TrimSpace(query))
	var results []fyne.CanvasObject
	for _, action := range u.actions {
		haystack := strings.ToLower(action.title + " " + action.detail + " " + action.keywords)
		if strings.Contains(haystack, query) {
			results = append(results, actionCard(action))
		}
	}
	if len(results) == 0 {
		results = append(results, widget.NewLabel("Mos amal topilmadi."))
	}
	u.setPage(container.NewVScroll(container.NewVBox(append([]fyne.CanvasObject{heading("Qidiruv natijalari")}, results...)...)))
}

func (u *UI) showExcelPage() {
	u.setPage(container.NewVScroll(container.NewVBox(
		heading("Excel vositalari"),
		container.NewGridWithColumns(2,
			actionCard(u.actions[0]),
			actionCard(u.actions[1]),
		),
	)))
}

func (u *UI) showPDFPage() {
	u.setPage(container.NewVScroll(container.NewVBox(
		heading("PDF vositalari"),
		container.NewGridWithColumns(2,
			actionCard(u.actions[2]),
			actionCard(u.actions[3]),
		),
	)))
}

func (u *UI) showTemplatesPage() {
	u.setPage(container.NewVScroll(container.NewVBox(
		heading("Shablonlar"),
		widget.NewCard("Shaxsiy DOCX shablon", "Word fayliga {{maydon_nomi}} belgilarini yozing va Excel/CSV ustunlari bilan töldiring.", widget.NewButton("Hujjat yaratish", u.showTemplateFill)),
		widget.NewCard("Shablon paketlari", "Tashqi katalog va .futsuga-template paketlari keyingi versiyada qöshiladi.", nil),
	)))
}

func (u *UI) showSettings() {
	selectTheme := widget.NewSelect([]string{"Tizim böyicha", "Kunduzgi", "Tungi"}, func(value string) {
		modes := map[string]string{"Tizim böyicha": "system", "Kunduzgi": "light", "Tungi": "dark"}
		u.themeMode = modes[value]
		u.app.Preferences().SetString("theme", u.themeMode)
		u.app.Settings().SetTheme(futsugaTheme{mode: u.themeMode})
	})
	labels := map[string]string{"system": "Tizim böyicha", "light": "Kunduzgi", "dark": "Tungi"}
	selectTheme.SetSelected(labels[u.themeMode])
	u.setPage(container.NewVBox(
		heading("Sozlamalar"),
		widget.NewForm(widget.NewFormItem("Mavzu", selectTheme)),
		widget.NewLabel("Standart holatda dastur Windows mavzusiga moslashadi."),
		widget.NewSeparator(),
		heading("Maxfiylik"),
		widget.NewLabel("Fayllar lokal qayta ishlanadi. Tarixda faqat amal metadata’si va fayl manzillari saqlanadi."),
		widget.NewSeparator(),
		heading("Versiya"),
		widget.NewLabel("Futsuga Office 0.1.0"),
	))
}

func (u *UI) openPath(path string) {
	path = filepath.Clean(path)
	if _, err := os.Stat(path); err != nil {
		dialog.ShowError(fmt.Errorf("fayl topilmadi: %s", path), u.window)
		return
	}
	parsed := &url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if err := u.app.OpenURL(parsed); err != nil {
		dialog.ShowError(err, u.window)
	}
}

// pickFile is the project-wide picker for every single-file input.
// Keep it backed by github.com/sqweek/dialog; multi-file inputs use pickFiles.
func pickFile(parent fyne.Window, extensions []string, callback func(string)) {
	allowed := make(map[string]struct{}, len(extensions))
	filterExtensions := make([]string, 0, len(extensions))
	for _, extension := range extensions {
		extension = strings.ToLower(strings.TrimSpace(extension))
		if extension == "" {
			continue
		}
		if !strings.HasPrefix(extension, ".") {
			extension = "." + extension
		}
		allowed[extension] = struct{}{}
		filterExtensions = append(filterExtensions, strings.TrimPrefix(extension, "."))
	}

	path, err := native.File().
		Title("Fayl tanlash").
		Filter("Ruxsat etilgan fayllar", filterExtensions...).
		Load()
	if errors.Is(err, native.ErrCancelled) {
		return
	}
	if err != nil {
		dialog.ShowError(err, parent)
		return
	}
	if _, ok := allowed[strings.ToLower(filepath.Ext(path))]; !ok {
		dialog.ShowError(fmt.Errorf("ruxsat etilmagan fayl turi: %s", filepath.Base(path)), parent)
		return
	}
	callback(path)
}

func pickFolder(parent fyne.Window, callback func(string)) {
	path, err := native.Directory().
		Title("Papka tanlash").
		Browse()
	if errors.Is(err, native.ErrCancelled) {
		return
	}
	if err != nil {
		dialog.ShowError(err, parent)
		return
	}
	callback(path)
}
