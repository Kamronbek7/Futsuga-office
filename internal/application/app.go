package application

import (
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
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"inviprog.uz/futsuga-office/assets"
	"inviprog.uz/futsuga-office/internal/history"
)

type actionDef struct {
	title    string
	detail   string
	keywords string
	open     func()
}

type UI struct {
	app       fyne.App
	window    fyne.Window
	store     *history.Store
	content   *fyne.Container
	actions   []actionDef
	search    *widget.Entry
	themeMode string
	logo      fyne.Resource
}

func Run() error {
	store, err := history.Open()
	if err != nil {
		return fmt.Errorf("tarix bazasini ochish: %w", err)
	}
	defer store.Close()

	a := app.NewWithID("uz.inviprog.futsugaoffice")
	logo := fyne.NewStaticResource("futsuga-office.png", assets.LogoPNG)
	a.SetIcon(logo)
	mode := a.Preferences().StringWithFallback("theme", "system")
	a.Settings().SetTheme(futsugaTheme{mode: mode})
	w := a.NewWindow("Futsuga Office")
	w.SetIcon(logo)
	w.Resize(fyne.NewSize(1152, 864))
	w.SetMaster()

	u := &UI{app: a, window: w, store: store, themeMode: mode, logo: logo}
	u.actions = []actionDef{
		{title: "Excel fayllarni birlashtirish", detail: "Bir nechta XLSX jadvalini ustun nomlari bo‘yicha jamlash", keywords: "excel xlsx jadval qo‘shish jamlash merge", open: u.showExcelMerge},
		{title: "Jadvalni to‘ldirish", detail: "Boshqa Excel fayldagi qiymatlar bilan bo‘sh kataklarni to‘ldirish", keywords: "excel manba ustun mapping to‘ldirish", open: u.showExcelFill},
		{title: "PDF va rasmlarni birlashtirish", detail: "PDF, JPG va PNG fayllaridan tartiblangan PDF yaratish", keywords: "pdf rasm jpg png birlashtirish qo‘shish", open: u.showPDFMerge},
		{title: "PDF’ni ajratish", detail: "PDF sahifalarini alohida yoki guruhlab saqlash", keywords: "pdf split bo‘lish sahifa ajratish", open: u.showPDFSplit},
		{title: "Shablondan hujjat yaratish", detail: "DOCX shablondagi {{maydon}}larni XLSX yoki CSV bilan to‘ldirish", keywords: "word docx shablon excel csv hujjat", open: u.showTemplateFill},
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
	sidebar := container.NewVBox(
		brand,
		widget.NewSeparator(),
		sectionLabel("ASOSIY"),
		widget.NewButtonWithIcon("Bosh sahifa", theme.HomeIcon(), func() { u.search.SetText(""); u.showHome() }),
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

	searchIcon := widget.NewIcon(theme.SearchIcon())
	top := container.NewBorder(nil, nil, searchIcon, widget.NewLabel("Ctrl+K"), u.search)
	body := container.NewBorder(top, nil, sideScroll, nil, u.content)
	u.window.SetContent(body)
	u.window.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { u.window.Canvas().Focus(u.search) })
	u.showHome()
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
	u.content.RemoveAll()
	u.content.Add(container.NewPadded(object))
	u.content.Refresh()
}

func (u *UI) showHome() {
	cards := make([]fyne.CanvasObject, 0, 4)
	for _, action := range u.actions {
		if action.title == "Jadvalni to‘ldirish" {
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
		widget.NewCard("Shaxsiy DOCX shablon", "Word fayliga {{maydon_nomi}} belgilarini yozing va Excel/CSV ustunlari bilan to‘ldiring.", widget.NewButton("Hujjat yaratish", u.showTemplateFill)),
		widget.NewCard("Shablon paketlari", "Tashqi katalog va .futsuga-template paketlari keyingi versiyada qo‘shiladi.", nil),
	)))
}

func (u *UI) showSettings() {
	selectTheme := widget.NewSelect([]string{"Tizim bo‘yicha", "Kunduzgi", "Tungi"}, func(value string) {
		modes := map[string]string{"Tizim bo‘yicha": "system", "Kunduzgi": "light", "Tungi": "dark"}
		u.themeMode = modes[value]
		u.app.Preferences().SetString("theme", u.themeMode)
		u.app.Settings().SetTheme(futsugaTheme{mode: u.themeMode})
	})
	labels := map[string]string{"system": "Tizim bo‘yicha", "light": "Kunduzgi", "dark": "Tungi"}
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

func pickFile(parent fyne.Window, extensions []string, callback func(string)) {
	d := dialog.NewFileOpen(func(file fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		if file == nil {
			return
		}
		path := file.URI().Path()
		_ = file.Close()
		callback(path)
	}, parent)
	d.SetFilter(storage.NewExtensionFileFilter(extensions))
	d.Show()
}

func pickFolder(parent fyne.Window, callback func(string)) {
	dialog.NewFolderOpen(func(folder fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, parent)
			return
		}
		if folder != nil {
			callback(folder.Path())
		}
	}, parent).Show()
}
