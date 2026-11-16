package application

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"inviprog.uz/futsuga-office/internal/history"
	"inviprog.uz/futsuga-office/internal/operations"
)

type fileList struct {
	paths []string
	box   *fyne.Container
}

func newFileList() *fileList {
	l := &fileList{box: container.NewVBox()}
	l.refresh()
	return l
}

func (l *fileList) add(path string) {
	for _, existing := range l.paths {
		if strings.EqualFold(existing, path) {
			return
		}
	}
	l.paths = append(l.paths, path)
	l.refresh()
}

func (l *fileList) move(index, offset int) {
	target := index + offset
	if index < 0 || index >= len(l.paths) || target < 0 || target >= len(l.paths) {
		return
	}
	l.paths[index], l.paths[target] = l.paths[target], l.paths[index]
	l.refresh()
}

func (l *fileList) refresh() {
	l.box.RemoveAll()
	if len(l.paths) == 0 {
		l.box.Add(widget.NewLabel("Hali fayl tanlanmagan."))
		return
	}
	for i := range l.paths {
		index := i
		name := filepath.Base(l.paths[index])
		up := widget.NewButton("↑", func() { l.move(index, -1) })
		up.Disable()
		if index > 0 {
			up.Enable()
		}
		down := widget.NewButton("↓", func() { l.move(index, 1) })
		down.Disable()
		if index < len(l.paths)-1 {
			down.Enable()
		}
		remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			l.paths = append(l.paths[:index], l.paths[index+1:]...)
			l.refresh()
		})
		actions := container.NewHBox(up, down, remove)
		l.box.Add(container.NewBorder(nil, nil, widget.NewIcon(theme.FileIcon()), actions, widget.NewLabel(name)))
	}
	l.box.Refresh()
}

func timestampedName(prefix, extension string) string {
	return prefix + "_" + time.Now().Format("2006-01-02_15-04-05") + extension
}

func encodePowerShellCommand(script string) string {
	encoded := utf16.Encode([]rune(script))
	data := make([]byte, len(encoded)*2)
	for i, value := range encoded {
		binary.LittleEndian.PutUint16(data[i*2:], value)
	}
	return base64.StdEncoding.EncodeToString(data)
}

func powershellString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func openMultipleFiles(title string, patterns []string) ([]string, error) {
	filterName := "Ruxsat etilgan fayllar (" + strings.Join(patterns, ", ") + ")"
	filterPattern := strings.Join(patterns, ";")
	script := strings.Join([]string{
		"Add-Type -AssemblyName System.Windows.Forms",
		"$dialog = New-Object System.Windows.Forms.OpenFileDialog",
		"$dialog.Title = " + powershellString(title),
		"$dialog.Filter = " + powershellString(filterName+"|"+filterPattern),
		"$dialog.Multiselect = $true",
		"if ($dialog.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {",
		"  foreach ($path in $dialog.FileNames) {",
		"    [Console]::WriteLine([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($path)))",
		"  }",
		"}",
	}, "\r\n")

	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", encodePowerShellCommand(script))
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("Windows fayl tanlovchisini ochib bo‘lmadi: %s", message)
	}

	lines := strings.Fields(string(output))
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		decoded, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			return nil, fmt.Errorf("tanlangan fayl manzilini o‘qib bo‘lmadi: %w", err)
		}
		paths = append(paths, string(decoded))
	}
	return paths, nil
}

func pickFiles(parent fyne.Window, title string, extensions []string, callback func([]string)) {
	patterns := make([]string, 0, len(extensions))
	allowed := make(map[string]struct{}, len(extensions))
	for _, extension := range extensions {
		extension = strings.ToLower(strings.TrimSpace(extension))
		if extension == "" {
			continue
		}
		if !strings.HasPrefix(extension, ".") {
			extension = "." + extension
		}
		allowed[extension] = struct{}{}
		patterns = append(patterns, "*"+extension)
	}

	go func() {
		// Tanlovchi alohida STA jarayonda ishlaydi. Windows dialogidagi
		// native crash asosiy Futsuga Office jarayonini yiqita olmaydi.
		paths, err := openMultipleFiles(title, patterns)

		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(err, parent)
				return
			}
			if len(paths) == 0 {
				return
			}

			for _, path := range paths {
				if _, ok := allowed[strings.ToLower(filepath.Ext(path))]; !ok {
					dialog.ShowError(fmt.Errorf("ruxsat etilmagan fayl turi: %s", filepath.Base(path)), parent)
					return
				}
			}
			callback(paths)
		})
	}()
}

func (u *UI) newToolWindow(title string) fyne.Window {
	w := u.app.NewWindow(title)
	w.Resize(fyne.NewSize(780, 620))
	return w
}

func (u *UI) runTask(parent fyne.Window, title string, work func() (string, error), done func(string)) {
	progress := widget.NewProgressBarInfinite()
	d := dialog.NewCustomWithoutButtons(title, container.NewVBox(progress, widget.NewLabel("Iltimos, oynani yopmang…")), parent)
	d.Show()
	go func() {
		result, err := work()
		fyne.Do(func() {
			d.Hide()
			if err != nil {
				dialog.ShowError(err, parent)
				return
			}
			if done != nil {
				done(result)
			}
		})
	}()
}

func (u *UI) chooseRecent(parent fyne.Window, kind string, callback func(string)) {
	items, err := u.store.Recent(50, kind)
	if err != nil {
		dialog.ShowError(err, parent)
		return
	}
	labels := []string{}
	paths := map[string]string{}
	for _, item := range items {
		if item.Output == "" {
			continue
		}
		if _, err := os.Stat(item.Output); err != nil {
			continue
		}
		label := fmt.Sprintf("%s — %s", filepath.Base(item.Output), item.CreatedAt.Format("02.01.2006 15:04"))
		labels = append(labels, label)
		paths[label] = item.Output
	}
	if len(labels) == 0 {
		dialog.ShowInformation("Oxirgi natijalar", "Mos turdagi mavjud natija topilmadi.", parent)
		return
	}
	selectBox := widget.NewSelect(labels, nil)
	selectBox.SetSelected(labels[0])
	dialog.NewCustomConfirm("Oxirgi natijadan tanlaş", "Tanlaş", "Bekor qiliş", selectBox, func(ok bool) {
		if ok {
			callback(paths[selectBox.Selected])
		}
	}, parent).Show()
}

func (u *UI) showExcelMerge() {
	w := u.newToolWindow("Excel fayllarni birlaştiriş")
	files := newFileList()
	outputDir := widget.NewEntry()
	outputDir.Disable()
	name := widget.NewEntry()
	name.SetText(timestampedName("excel_doc", ".xlsx"))
	add := widget.NewButtonWithIcon("Fayl qöşiş", theme.ContentAddIcon(), func() {
		pickFiles(w, "Excel fayllarni tanlash", []string{".xlsx"}, func(paths []string) {
			for _, path := range paths {
				files.add(path)
			}
		})
	})
	recent := widget.NewButton("Oxirgi natijadan", func() { u.chooseRecent(w, "excel", files.add) })
	chooseOutput := widget.NewButton("Natija papkasi", func() { pickFolder(w, outputDir.SetText) })
	run := widget.NewButton("Birlaştiriş", func() {
		if len(files.paths) < 2 || outputDir.Text == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "Kamida 2 ta fayl va natija papkasini tanlang.", w)
			return
		}
		filename := name.Text
		if !strings.HasSuffix(strings.ToLower(filename), ".xlsx") {
			filename += ".xlsx"
		}
		output := operations.UniqueOutput(outputDir.Text, filename, ".xlsx")
		inputs := append([]string(nil), files.paths...)
		u.runTask(w, "Excel birlaştirilmoqda", func() (string, error) {
			err := operations.MergeExcel(inputs, output)
			return output, err
		}, func(result string) {
			_ = u.store.Add(history.Item{Action: "excel_merge", Title: "Excel fayllarni birlaştiriş", Inputs: inputs, Output: result, Kind: "excel", Success: true})
			dialog.ShowInformation("Tayyor", "Natija yaratildi:\n"+result, w)
		})
	})
	run.Importance = widget.HighImportance
	w.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), run), nil, nil,
		container.NewVScroll(container.NewVBox(
			heading("Excel fayllarni birlaştiriş"),
			widget.NewLabel("Birinchi varaqdagi jadvallar ustun nomlari böyicha birlaştiriladi. Qiymatlar olinadi, murakkab format va formulalar köchirilmaydi."),
			container.NewHBox(add, recent),
			files.box,
			widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, chooseOutput, outputDir),
			widget.NewForm(widget.NewFormItem("Fayl nomi", name)),
		))))
	w.Show()
}

func (u *UI) showPDFMerge() {
	w := u.newToolWindow("PDF va rasmlarni birlaştiriş")
	files := newFileList()
	outputDir := widget.NewEntry()
	outputDir.Disable()
	name := widget.NewEntry()
	name.SetText(timestampedName("pdf_hujjat", ".pdf"))
	add := widget.NewButtonWithIcon("PDF yoki rasm qöşiş", theme.ContentAddIcon(), func() {
		pickFiles(w, "PDF va rasmlarni tanlash", []string{".pdf", ".jpg", ".jpeg", ".png", ".tif", ".tiff"}, func(paths []string) {
			for _, path := range paths {
				files.add(path)
			}
		})
	})
	recent := widget.NewButton("Oxirgi PDF natijasi", func() { u.chooseRecent(w, "pdf", files.add) })
	chooseOutput := widget.NewButton("Natija papkasi", func() { pickFolder(w, outputDir.SetText) })
	run := widget.NewButton("PDF yaratiş", func() {
		if len(files.paths) < 2 || outputDir.Text == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "Kamida 2 ta PDF/rasm va natija papkasini tanlang.", w)
			return
		}
		filename := name.Text
		if !strings.HasSuffix(strings.ToLower(filename), ".pdf") {
			filename += ".pdf"
		}
		output := operations.UniqueOutput(outputDir.Text, filename, ".pdf")
		inputs := append([]string(nil), files.paths...)
		u.runTask(w, "PDF yaratilmoqda", func() (string, error) {
			return output, operations.MergePDFAndImages(inputs, output)
		}, func(result string) {
			_ = u.store.Add(history.Item{Action: "pdf_merge", Title: "PDF va rasmlarni birlaştiriş", Inputs: inputs, Output: result, Kind: "pdf", Success: true})
			dialog.ShowInformation("Tayyor", "Natija yaratildi:\n"+result, w)
		})
	})
	run.Importance = widget.HighImportance
	w.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), run), nil, nil,
		container.NewVScroll(container.NewVBox(
			heading("PDF va rasmlarni birlaştiriş"),
			widget.NewLabel("Fayllar röyxatdagi tartibda joylaştiriladi. JPG, PNG, TIFF va PDF qöllab-quvvatlanadi."),
			container.NewHBox(add, recent), files.box, widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, chooseOutput, outputDir),
			widget.NewForm(widget.NewFormItem("Fayl nomi", name)),
		))))
	w.Show()
}

func layoutSpacer() fyne.CanvasObject { return widget.NewLabel("") }

func (u *UI) showPDFSplit() {
	w := u.newToolWindow("PDF’ni ajratiş")
	input := widget.NewEntry()
	input.Disable()
	outputDir := widget.NewEntry()
	outputDir.Disable()
	span := widget.NewEntry()
	span.SetText("1")
	pickInput := widget.NewButton("PDF tanlaş", func() { pickFile(w, []string{".pdf"}, input.SetText) })
	recent := widget.NewButton("Oxirgi natijadan", func() { u.chooseRecent(w, "pdf", input.SetText) })
	pickOutput := widget.NewButton("Natija papkasi", func() { pickFolder(w, outputDir.SetText) })
	run := widget.NewButton("Ajratiş", func() {
		n, err := strconv.Atoi(span.Text)
		if err != nil || n < 1 {
			dialog.ShowError(fmt.Errorf("sahifalar soni 1 yoki undan katta bölsin"), w)
			return
		}
		if input.Text == "" || outputDir.Text == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "PDF va natija papkasini tanlang.", w)
			return
		}
		in := input.Text
		out := outputDir.Text
		u.runTask(w, "PDF ajratilmoqda", func() (string, error) {
			return out, operations.SplitPDF(in, out, n)
		}, func(result string) {
			_ = u.store.Add(history.Item{Action: "pdf_split", Title: "PDF’ni ajratiş", Inputs: []string{in}, Output: result, Kind: "folder", Success: true})
			dialog.ShowInformation("Tayyor", "Sahifalar saqlandi:\n"+result, w)
		})
	})
	run.Importance = widget.HighImportance
	w.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), run), nil, nil,
		container.NewVScroll(container.NewVBox(
			heading("PDF’ni ajratiş"),
			container.NewHBox(pickInput, recent), input,
			container.NewBorder(nil, nil, nil, pickOutput, outputDir),
			widget.NewForm(widget.NewFormItem("Har bir natijadagi sahifalar", span)),
		))))
	w.Show()
}

func (u *UI) showTemplateFill() {
	w := u.newToolWindow("şablondan hujjat yaratiş")
	templatePath := widget.NewEntry()
	templatePath.Disable()
	dataPath := widget.NewEntry()
	dataPath.Disable()
	outputDir := widget.NewEntry()
	outputDir.Disable()
	fields := widget.NewLabel("Şablon hali tekşirilmagan.")
	pickTemplate := widget.NewButton("DOCX şablon", func() {
		pickFile(w, []string{".docx"}, func(path string) {
			templatePath.SetText(path)
			found, err := operations.TemplateFields(path)
			if err != nil {
				fields.SetText("Şablonni öqib bölmadi: " + err.Error())
				return
			}
			if len(found) == 0 {
				fields.SetText("Placeholder topilmadi. Belgilar bir xil formatda {{maydon}} körinişida bölişi kerak.")
				return
			}
			fields.SetText(fmt.Sprintf("Topilgan maydonlar (%d): %s", len(found), strings.Join(found, ", ")))
		})
	})
	pickData := widget.NewButton("Excel yoki CSV", func() { pickFile(w, []string{".xlsx", ".csv"}, dataPath.SetText) })
	recentData := widget.NewButton("Oxirgi Excel natijasi", func() { u.chooseRecent(w, "excel", dataPath.SetText) })
	pickOutput := widget.NewButton("Natija papkasi", func() { pickFolder(w, outputDir.SetText) })
	run := widget.NewButton("Hujjatlarni yaratiş", func() {
		if templatePath.Text == "" || dataPath.Text == "" || outputDir.Text == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "şablon, ma’lumot fayli va natija papkasini tanlang.", w)
			return
		}
		tpl, data, out := templatePath.Text, dataPath.Text, outputDir.Text
		u.runTask(w, "Hujjatlar yaratilmoqda", func() (string, error) {
			outputs, err := operations.GenerateDocuments(tpl, data, out)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s|%d", out, len(outputs)), nil
		}, func(result string) {
			parts := strings.Split(result, "|")
			count := parts[len(parts)-1]
			_ = u.store.Add(history.Item{Action: "template_fill", Title: "Şablondan hujjat yaratiş", Inputs: []string{tpl, data}, Output: out, Kind: "folder", Success: true, Message: count + " ta hujjat"})
			dialog.ShowInformation("Tayyor", count+" ta hujjat yaratildi:\n"+out, w)
		})
	})
	run.Importance = widget.HighImportance
	w.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), run), nil, nil,
		container.NewVScroll(container.NewVBox(
			heading("Şablondan hujjat yaratiş"),
			widget.NewLabel("DOCX ichiga {{ustun_nomi}} yozing. Har bir Excel/CSV qatori uchun alohida DOCX yaratiladi; birinchi ustun fayl nomi böladi."),
			container.NewBorder(nil, nil, nil, pickTemplate, templatePath), fields,
			container.NewBorder(nil, nil, nil, container.NewHBox(pickData, recentData), dataPath),
			container.NewBorder(nil, nil, nil, pickOutput, outputDir),
		))))
	w.Show()
}

func (u *UI) showExcelFill() {
	w := u.newToolWindow("Jadvalni töldiriş")
	w.Resize(fyne.NewSize(900, 720))
	targetPath := widget.NewEntry()
	targetPath.Disable()
	sourcePath := widget.NewEntry()
	sourcePath.Disable()
	outputDir := widget.NewEntry()
	outputDir.Disable()
	targetKey := widget.NewSelect(nil, nil)
	sourceKey := widget.NewSelect(nil, nil)
	overwrite := widget.NewCheck("Mavjud qiymatlarni ham almaştiriş", nil)
	mappingBox := container.NewVBox(widget.NewLabel("Maqsad va manba fayllarni tanlang."))
	type mappingRow struct {
		target  string
		enabled *widget.Check
		source  *widget.Select
	}
	var mappingRows []mappingRow
	var targetInfo, sourceInfo operations.TableInfo

	refreshMappings := func() {
		if len(targetInfo.Headers) == 0 || len(sourceInfo.Headers) == 0 {
			return
		}
		targetKey.Options = targetInfo.Headers
		targetKey.Refresh()
		targetKey.SetSelected(targetInfo.Headers[0])
		sourceKey.Options = sourceInfo.Headers
		sourceKey.Refresh()
		sourceKey.SetSelected(sourceInfo.Headers[0])
		suggestions := map[string]string{}
		for _, m := range operations.SuggestMappings(targetInfo.Headers, sourceInfo.Headers) {
			suggestions[m.Target] = m.Source
		}
		mappingRows = nil
		mappingBox.RemoveAll()
		mappingBox.Add(widget.NewLabelWithStyle("Töldiriladigan ustunlar", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		for _, target := range targetInfo.Headers {
			check := widget.NewCheck(target, nil)
			selectSource := widget.NewSelect(sourceInfo.Headers, nil)
			if source, ok := suggestions[target]; ok {
				check.SetChecked(true)
				selectSource.SetSelected(source)
			} else {
				selectSource.SetSelected(sourceInfo.Headers[0])
			}
			mappingRows = append(mappingRows, mappingRow{target: target, enabled: check, source: selectSource})
			mappingBox.Add(container.NewGridWithColumns(2, check, selectSource))
		}
		mappingBox.Refresh()
	}
	inspectTarget := func(path string) {
		targetPath.SetText(path)
		info, err := operations.InspectExcel(path)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		targetInfo = info
		refreshMappings()
	}
	inspectSource := func(path string) {
		sourcePath.SetText(path)
		info, err := operations.InspectExcel(path)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		sourceInfo = info
		refreshMappings()
	}
	pickTarget := widget.NewButton("Töldiriladigan XLSX", func() { pickFile(w, []string{".xlsx"}, inspectTarget) })
	pickSource := widget.NewButton("Manba XLSX", func() { pickFile(w, []string{".xlsx"}, inspectSource) })
	recentSource := widget.NewButton("Oxirgi natijadan", func() { u.chooseRecent(w, "excel", inspectSource) })
	pickOutput := widget.NewButton("Natija papkasi", func() { pickFolder(w, outputDir.SetText) })
	run := widget.NewButton("Jadvalni töldiriş", func() {
		if targetPath.Text == "" || sourcePath.Text == "" || outputDir.Text == "" || targetKey.Selected == "" || sourceKey.Selected == "" {
			dialog.ShowInformation("Ma’lumot yetarli emas", "Fayllar, kalit ustunlar va natija papkasini tanlang.", w)
			return
		}
		var mappings []operations.ColumnMapping
		for _, row := range mappingRows {
			if row.enabled.Checked {
				mappings = append(mappings, operations.ColumnMapping{Target: row.target, Source: row.source.Selected})
			}
		}
		if len(mappings) == 0 {
			dialog.ShowInformation("Ustun tanlanmagan", "Kamida bitta töldiriladigan ustunni belgilang.", w)
			return
		}
		plan := operations.FillPlan{TargetFile: targetPath.Text, SourceFile: sourcePath.Text, TargetKey: targetKey.Selected, SourceKey: sourceKey.Selected, Mappings: mappings, Overwrite: overwrite.Checked}
		output := operations.UniqueOutput(outputDir.Text, strings.TrimSuffix(filepath.Base(targetPath.Text), filepath.Ext(targetPath.Text))+"-töldirilgan", ".xlsx")
		u.runTask(w, "Jadval töldirilmoqda", func() (string, error) {
			count, err := operations.FillExcel(plan, output)
			return fmt.Sprintf("%s|%d", output, count), err
		}, func(result string) {
			parts := strings.Split(result, "|")
			count := parts[len(parts)-1]
			_ = u.store.Add(history.Item{Action: "excel_fill", Title: "Jadvalni töldiriş", Inputs: []string{plan.TargetFile, plan.SourceFile}, Output: output, Kind: "excel", Success: true, Message: count + " ta katak"})
			dialog.ShowInformation("Tayyor", count+" ta katak töldirildi:\n"+output, w)
		})
	})
	run.Importance = widget.HighImportance
	body := container.NewVBox(
		heading("Jadvalni boşqa Excel fayldagi ma’lumot bilan töldiriş"),
		widget.NewLabel("Qatorlar tanlangan kalit ustunlari böyicha boğlanadi. Standart holatda faqat böş kataklar töldiriladi."),
		container.NewBorder(nil, nil, nil, pickTarget, targetPath),
		container.NewBorder(nil, nil, nil, container.NewHBox(pickSource, recentSource), sourcePath),
		widget.NewForm(widget.NewFormItem("Maqsad kaliti", targetKey), widget.NewFormItem("Manba kaliti", sourceKey)),
		mappingBox, overwrite,
		container.NewBorder(nil, nil, nil, pickOutput, outputDir),
	)
	w.SetContent(container.NewBorder(nil, container.NewHBox(layoutSpacer(), run), nil, nil, container.NewVScroll(body)))
	w.Show()
}

func (u *UI) recentList(limit int, kind string) fyne.CanvasObject {
	items, err := u.store.Recent(limit, kind)
	if err != nil {
		return widget.NewLabel("Tarixni öqib bölmadi: " + err.Error())
	}
	if len(items) == 0 {
		return widget.NewCard("Hali natija yöq", "Bajarilgan amallar şu yerda paydo böladi.", nil)
	}
	box := container.NewVBox()
	for _, item := range items {
		current := item
		status := "Tayyor"
		if _, err := os.Stat(current.Output); err != nil {
			status = "Fayl topilmadi"
		}
		meta := widget.NewLabel(fmt.Sprintf("%s  •  %s  •  %s", current.Title, current.CreatedAt.Format("02.01.2006 15:04"), status))
		open := widget.NewButton("Ochiş", func() { u.openPath(current.Output) })
		box.Add(container.NewBorder(nil, widget.NewSeparator(), widget.NewIcon(theme.FileIcon()), open,
			container.NewVBox(widget.NewLabelWithStyle(filepath.Base(current.Output), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), meta)))
	}
	return box
}

func (u *UI) showHistory() {
	u.setPage(container.NewVScroll(container.NewVBox(
		heading("Natijalar"),
		widget.NewLabel("Oldingi amallarda yaratilgan mavjud fayllarni oching yoki yangi amalda “Oxirgi natijadan” orqali tanlang."),
		u.recentList(100, ""),
	)))
}
