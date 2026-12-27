//go:build windows

package winui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"fotolista/internal/converter"
)

const (
	idBtnAddFiles   = 1001
	idBtnAddFolder  = 1002
	idBtnRemoveSel  = 1003
	idBtnClearList  = 1004
	idListFiles     = 1005
	idEditDest      = 1006
	idBtnBrowseDest = 1007
	idTrackQuality  = 1008
	idCheckStrip    = 1009
	idProgress      = 1010
	idBtnOpenDest   = 1011
	idBtnCancel     = 1012
	idBtnConvert    = 1013
)

type appWindow struct {
	hwnd      windows.Handle
	hInstance windows.Handle
	dpi       int

	fontRegular windows.Handle
	fontBold    windows.Handle
	bgBrush     windows.Handle

	// Controles
	lblTitle        windows.Handle
	lblSubtitle     windows.Handle
	lblSourceTitle  windows.Handle
	btnAddFiles     windows.Handle
	btnAddFolder    windows.Handle
	btnRemoveSel    windows.Handle
	btnClearList    windows.Handle
	listFiles       windows.Handle
	lblCount        windows.Handle
	lblDestTitle    windows.Handle
	editDest        windows.Handle
	btnBrowseDest   windows.Handle
	lblQualityTitle windows.Handle
	trackQuality    windows.Handle
	lblQualityVal   windows.Handle
	checkStripEXIF  windows.Handle
	progressBar     windows.Handle
	lblStatus       windows.Handle
	btnOpenDest     windows.Handle
	btnCancel       windows.Handle
	btnConvert      windows.Handle

	// Estado de la aplicación (solo accedido desde el hilo de la UI salvo campos protegidos por mu)
	items      []converter.SourceItem
	converting bool
	cancelFunc context.CancelFunc
	lastDest   string

	mu             sync.Mutex
	latestProgress *converter.ProgressEvent
	finalSummary   *converter.Summary
}

var activeApp *appWindow

// Run inicializa y ejecuta la ventana principal nativa de FotoLista.
func Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableDPIAwareness()
	initCommonControls()

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOle1DDE)
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	}

	app := &appWindow{
		hInstance: getModuleHandle(),
		dpi:       getWindowDPI(0),
	}
	activeApp = app
	defer func() {
		activeApp = nil
		app.cleanupResources()
	}()

	bgBrush, _, _ := procGetSysColorBrush.Call(colorBtnFace)
	app.bgBrush = windows.Handle(bgBrush)

	className := utf16Ptr("FotoListaMainWindow")
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	icon, _, _ := procLoadIconW.Call(0, idiApplication)

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         0x0003, // CS_HREDRAW | CS_VREDRAW
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     app.hInstance,
		HIcon:         windows.Handle(icon),
		HIconSm:       windows.Handle(icon),
		HCursor:       windows.Handle(cursor),
		HbrBackground: app.bgBrush,
		LpszClassName: className,
	}

	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("no se pudo registrar la clase de ventana: %w", err)
	}

	initW := app.scale(700)
	initH := app.scale(580)
	screenW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	screenH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int(screenW) - initW) / 2
	posY := (int(screenH) - initH) / 2
	if posX < 20 {
		posX = 20
	}
	if posY < 20 {
		posY = 20
	}

	hwnd, _, err := procCreateWindowExW.Call(
		wsExControlPar,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr("FotoLista — Conversor HEIC a JPG"))),
		wsOverlappedWindow|wsClipChildren,
		uintptr(posX),
		uintptr(posY),
		uintptr(initW),
		uintptr(initH),
		0, 0,
		uintptr(app.hInstance),
		0,
	)
	if hwnd == 0 {
		return fmt.Errorf("no se pudo crear la ventana principal: %w", err)
	}

	app.hwnd = windows.Handle(hwnd)
	app.dpi = getWindowDPI(app.hwnd)
	app.createFonts()
	app.createControls()
	app.layout()

	procDragAcceptFiles.Call(uintptr(app.hwnd), 1)
	procShowWindow.Call(uintptr(app.hwnd), swShowNormal)
	procUpdateWindow.Call(uintptr(app.hwnd))

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessageW.Call(uintptr(app.hwnd), uintptr(unsafe.Pointer(&m)))
		if handled == 0 {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}

	return nil
}

func (a *appWindow) scale(px int) int {
	return (px*a.dpi + 48) / 96
}

func (a *appWindow) createFonts() {
	if a.fontRegular != 0 {
		procDeleteObject.Call(uintptr(a.fontRegular))
	}
	if a.fontBold != 0 {
		procDeleteObject.Call(uintptr(a.fontBold))
	}
	a.fontRegular = createUIFont(a.dpi, 9, fwNormal)
	a.fontBold = createUIFont(a.dpi, 10, fwSemiBold)
}

func (a *appWindow) cleanupResources() {
	if a.fontRegular != 0 {
		procDeleteObject.Call(uintptr(a.fontRegular))
		a.fontRegular = 0
	}
	if a.fontBold != 0 {
		procDeleteObject.Call(uintptr(a.fontBold))
		a.fontBold = 0
	}
}

func (a *appWindow) newControl(exStyle uint32, className, text string, style uint32, id uintptr, font windows.Handle) windows.Handle {
	h, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(utf16Ptr(className))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(wsChild|wsVisible|style),
		0, 0, 100, 24,
		uintptr(a.hwnd),
		id,
		uintptr(a.hInstance),
		0,
	)
	hwnd := windows.Handle(h)
	if font != 0 {
		sendMsg(hwnd, wmSetFont, uintptr(font), 1)
	}
	return hwnd
}

func (a *appWindow) createControls() {
	a.lblTitle = a.newControl(0, "STATIC", "FotoLista — Conversor local de fotos HEIC / HEIF a JPG", ssLeft|ssNoPrefix, 0, a.fontBold)
	a.lblSubtitle = a.newControl(0, "STATIC", "Convierte en tu ordenador sin subir fotos a internet. Conserva siempre los originales y omite JPG ya existentes.", ssLeft|ssNoPrefix, 0, a.fontRegular)

	a.lblSourceTitle = a.newControl(0, "STATIC", "1. Fotos o carpetas de origen (también puedes arrastrar y soltar aquí):", ssLeft|ssNoPrefix, 0, a.fontBold)
	a.btnAddFiles = a.newControl(0, "BUTTON", "Añadir fotos...", bsPushButton|wsTabStop, idBtnAddFiles, a.fontRegular)
	a.btnAddFolder = a.newControl(0, "BUTTON", "Añadir carpeta...", bsPushButton|wsTabStop, idBtnAddFolder, a.fontRegular)
	a.btnRemoveSel = a.newControl(0, "BUTTON", "Quitar selección", bsPushButton|wsTabStop, idBtnRemoveSel, a.fontRegular)
	a.btnClearList = a.newControl(0, "BUTTON", "Limpiar lista", bsPushButton|wsTabStop, idBtnClearList, a.fontRegular)

	a.listFiles = a.newControl(
		wsExClientEdge,
		"LISTBOX",
		"",
		wsTabStop|wsVScroll|wsHScroll|lbsNotify|lbsNoIntegralHeight|lbsExtendedSel,
		idListFiles,
		a.fontRegular,
	)
	a.lblCount = a.newControl(0, "STATIC", "0 fotos seleccionadas.", ssLeft|ssNoPrefix, 0, a.fontRegular)

	a.lblDestTitle = a.newControl(0, "STATIC", "2. Carpeta de destino (replica subcarpetas automáticamente):", ssLeft|ssNoPrefix, 0, a.fontBold)
	a.editDest = a.newControl(wsExClientEdge, "EDIT", "", wsTabStop|esLeft|esAutoHScroll, idEditDest, a.fontRegular)
	a.btnBrowseDest = a.newControl(0, "BUTTON", "Elegir carpeta...", bsPushButton|wsTabStop, idBtnBrowseDest, a.fontRegular)

	a.lblQualityTitle = a.newControl(0, "STATIC", "3. Calidad JPG y privacidad:", ssLeft|ssNoPrefix, 0, a.fontBold)
	a.trackQuality = a.newControl(0, "msctls_trackbar32", "", wsTabStop|tbsAutoTicks, idTrackQuality, a.fontRegular)
	sendMsg(a.trackQuality, tbmSetRange, 1, uintptr((100<<16)|1))
	sendMsg(a.trackQuality, tbmSetTicFrq, 10, 0)
	sendMsg(a.trackQuality, tbmSetPos, 1, 90)
	a.lblQualityVal = a.newControl(0, "STATIC", "Calidad: 90 %", ssLeft|ssNoPrefix, 0, a.fontRegular)

	a.checkStripEXIF = a.newControl(
		0,
		"BUTTON",
		"Eliminar metadatos EXIF y GPS por privacidad (si se desmarca, conserva fecha y cámara)",
		bsAutoCheckBox|wsTabStop,
		idCheckStrip,
		a.fontRegular,
	)

	a.progressBar = a.newControl(0, "msctls_progress32", "", pbsSmooth, idProgress, a.fontRegular)
	sendMsg(a.progressBar, pbmSetRng32, 0, 100)
	sendMsg(a.progressBar, pbmSetPos, 0, 0)

	a.lblStatus = a.newControl(0, "STATIC", "Listo. Añade fotos HEIC o una carpeta y elige dónde guardar los JPG.", ssLeft|ssNoPrefix|ssEndEllipsis, 0, a.fontRegular)

	a.btnOpenDest = a.newControl(0, "BUTTON", "Abrir destino", bsPushButton|wsTabStop, idBtnOpenDest, a.fontRegular)
	a.btnCancel = a.newControl(0, "BUTTON", "Cancelar", bsPushButton|wsTabStop, idBtnCancel, a.fontRegular)
	a.btnConvert = a.newControl(0, "BUTTON", "Convertir a JPG", bsDefPushButton|wsTabStop, idBtnConvert, a.fontBold)

	a.updateControlStates()
}

func (a *appWindow) applyFonts() {
	regularControls := []windows.Handle{
		a.lblSubtitle, a.btnAddFiles, a.btnAddFolder, a.btnRemoveSel, a.btnClearList,
		a.listFiles, a.lblCount, a.editDest, a.btnBrowseDest, a.lblQualityVal,
		a.checkStripEXIF, a.lblStatus, a.btnOpenDest, a.btnCancel,
	}
	boldControls := []windows.Handle{
		a.lblTitle, a.lblSourceTitle, a.lblDestTitle, a.lblQualityTitle, a.btnConvert,
	}
	for _, h := range regularControls {
		if h != 0 {
			sendMsg(h, wmSetFont, uintptr(a.fontRegular), 1)
		}
	}
	for _, h := range boldControls {
		if h != 0 {
			sendMsg(h, wmSetFont, uintptr(a.fontBold), 1)
		}
	}
}

func (a *appWindow) move(hwnd windows.Handle, x, y, w, h int) {
	if hwnd == 0 {
		return
	}
	if w < 10 {
		w = 10
	}
	if h < 10 {
		h = 10
	}
	procMoveWindow.Call(uintptr(hwnd), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

func (a *appWindow) layout() {
	if a.hwnd == 0 {
		return
	}
	var rc rect
	procGetClientRect.Call(uintptr(a.hwnd), uintptr(unsafe.Pointer(&rc)))
	cw := int(rc.Right - rc.Left)
	ch := int(rc.Bottom - rc.Top)

	pad := a.scale(16)
	gap := a.scale(8)
	btnH := a.scale(30)
	editH := a.scale(26)
	lblH := a.scale(20)
	innerW := cw - pad*2

	// Reservamos altura para la zona inferior (destino + opciones + progreso + botones).
	bottomReserved :=
		lblH + gap/2 + editH + gap*2 + // Destino
			lblH + gap/2 + a.scale(30) + gap/2 + a.scale(22) + gap*2 + // Calidad + EXIF
			a.scale(20) + gap/2 + lblH + gap*2 + // Progreso + estado
			a.scale(34) + pad // Botones inferiores

	y := pad
	a.move(a.lblTitle, pad, y, innerW, a.scale(22))
	y += a.scale(22)
	a.move(a.lblSubtitle, pad, y, innerW, lblH)
	y += lblH + gap*2

	a.move(a.lblSourceTitle, pad, y, innerW, lblH)
	y += lblH + gap/2

	btnW1 := a.scale(120)
	btnW2 := a.scale(130)
	btnW3 := a.scale(125)
	btnW4 := a.scale(105)
	a.move(a.btnAddFiles, pad, y, btnW1, btnH)
	a.move(a.btnAddFolder, pad+btnW1+gap, y, btnW2, btnH)
	a.move(a.btnRemoveSel, pad+btnW1+btnW2+gap*2, y, btnW3, btnH)
	a.move(a.btnClearList, pad+btnW1+btnW2+btnW3+gap*3, y, btnW4, btnH)
	y += btnH + gap

	listH := ch - y - (lblH + gap*2) - bottomReserved
	if listH < a.scale(90) {
		listH = a.scale(90)
	}
	a.move(a.listFiles, pad, y, innerW, listH)
	y += listH + a.scale(4)
	a.move(a.lblCount, pad, y, innerW, lblH)
	y += lblH + gap*2

	// Destino
	a.move(a.lblDestTitle, pad, y, innerW, lblH)
	y += lblH + gap/2
	browseW := a.scale(130)
	a.move(a.editDest, pad, y+a.scale(2), innerW-browseW-gap, editH)
	a.move(a.btnBrowseDest, pad+innerW-browseW, y, browseW, btnH)
	y += btnH + gap*2

	// Calidad y EXIF
	a.move(a.lblQualityTitle, pad, y, innerW, lblH)
	y += lblH + gap/2
	qValW := a.scale(115)
	a.move(a.lblQualityVal, pad, y+a.scale(5), qValW, lblH)
	a.move(a.trackQuality, pad+qValW+gap, y, innerW-qValW-gap, a.scale(30))
	y += a.scale(30) + gap/2
	a.move(a.checkStripEXIF, pad, y, innerW, a.scale(22))
	y += a.scale(22) + gap*2

	// Progreso y estado
	a.move(a.progressBar, pad, y, innerW, a.scale(20))
	y += a.scale(20) + gap/2
	a.move(a.lblStatus, pad, y, innerW, lblH)
	y += lblH + gap*2

	// Botones inferiores
	actionH := a.scale(34)
	openW := a.scale(130)
	cancelW := a.scale(110)
	convertW := a.scale(155)
	a.move(a.btnOpenDest, pad, y, openW, actionH)
	a.move(a.btnConvert, pad+innerW-convertW, y, convertW, actionH)
	a.move(a.btnCancel, pad+innerW-convertW-gap-cancelW, y, cancelW, actionH)

	procInvalidateRect.Call(uintptr(a.hwnd), 0, 1)
}

func (a *appWindow) refreshFileList() {
	sendMsg(a.listFiles, lbResetContent, 0, 0)
	maxChars := 0
	for _, it := range a.items {
		label := it.RelPath
		if len(label) > maxChars {
			maxChars = len(label)
		}
		sendMsg(a.listFiles, lbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(label))))
	}
	sendMsg(a.listFiles, lbSetHorizontalExt, uintptr(a.scale(maxChars*7+20)), 0)

	if len(a.items) == 1 {
		setWindowText(a.lblCount, "1 foto HEIC/HEIF lista para convertir.")
	} else {
		setWindowText(a.lblCount, fmt.Sprintf("%d fotos HEIC/HEIF listas para convertir.", len(a.items)))
	}
	a.updateControlStates()
}

func (a *appWindow) updateControlStates() {
	idle := !a.converting
	enableControl(a.btnAddFiles, idle)
	enableControl(a.btnAddFolder, idle)
	enableControl(a.btnClearList, idle && len(a.items) > 0)
	enableControl(a.editDest, idle)
	enableControl(a.btnBrowseDest, idle)
	enableControl(a.trackQuality, idle)
	enableControl(a.checkStripEXIF, idle)
	enableControl(a.btnConvert, idle && len(a.items) > 0)
	enableControl(a.btnCancel, a.converting)

	selCount := int(sendMsg(a.listFiles, lbGetSelCount, 0, 0))
	enableControl(a.btnRemoveSel, idle && selCount > 0)

	destText := strings.TrimSpace(getWindowText(a.editDest))
	destValid := false
	if destText != "" {
		if info, err := os.Stat(destText); err == nil && info.IsDir() {
			destValid = true
		}
	}
	enableControl(a.btnOpenDest, destValid)
}

func (a *appWindow) addPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	found, err := converter.ScanPaths(paths)
	if err != nil {
		showMessageBox(a.hwnd, "FotoLista", fmt.Sprintf("No se pudieron leer algunos archivos:\n%v", err), mbOK|mbIconWarning)
	}
	if len(found) == 0 {
		showMessageBox(a.hwnd, "FotoLista", "No se encontraron fotos .heic o .heif en la selección.", mbOK|mbIconInformation)
		return
	}
	before := len(a.items)
	a.items = converter.MergeItems(a.items, found)
	added := len(a.items) - before
	a.refreshFileList()

	if added == 0 {
		setWindowText(a.lblStatus, "Las fotos seleccionadas ya estaban en la lista.")
	} else if added == 1 {
		setWindowText(a.lblStatus, "Se añadió 1 foto a la lista.")
	} else {
		setWindowText(a.lblStatus, fmt.Sprintf("Se añadieron %d fotos a la lista.", added))
	}
}

func (a *appWindow) onAddFiles() {
	files, err := OpenHEICFiles(a.hwnd)
	if err != nil {
		showMessageBox(a.hwnd, "FotoLista", fmt.Sprintf("Error abriendo selector de fotos:\n%v", err), mbOK|mbIconError)
		return
	}
	a.addPaths(files)
}

func (a *appWindow) onAddFolder() {
	folder, err := PickFolder(a.hwnd, "Seleccionar carpeta con fotos HEIC/HEIF")
	if err != nil {
		showMessageBox(a.hwnd, "FotoLista", fmt.Sprintf("Error abriendo selector de carpetas:\n%v", err), mbOK|mbIconError)
		return
	}
	if folder == "" {
		return
	}
	a.addPaths([]string{folder})
}

func (a *appWindow) onRemoveSelected() {
	selCount := int(sendMsg(a.listFiles, lbGetSelCount, 0, 0))
	if selCount <= 0 {
		return
	}
	indices := make([]int32, selCount)
	got := int(sendMsg(a.listFiles, lbGetSelItems, uintptr(selCount), uintptr(unsafe.Pointer(&indices[0]))))
	if got <= 0 {
		return
	}

	removeSet := make(map[int]struct{}, got)
	for _, idx := range indices[:got] {
		removeSet[int(idx)] = struct{}{}
	}
	kept := make([]converter.SourceItem, 0, len(a.items)-got)
	for i, it := range a.items {
		if _, rm := removeSet[i]; !rm {
			kept = append(kept, it)
		}
	}
	a.items = kept
	a.refreshFileList()
}

func (a *appWindow) onClearList() {
	a.items = nil
	a.refreshFileList()
	sendMsg(a.progressBar, pbmSetPos, 0, 0)
	setWindowText(a.lblStatus, "Lista limpiada.")
}

func (a *appWindow) onBrowseDest() {
	folder, err := PickFolder(a.hwnd, "Seleccionar carpeta de destino para los JPG")
	if err != nil {
		showMessageBox(a.hwnd, "FotoLista", fmt.Sprintf("Error abriendo selector de carpetas:\n%v", err), mbOK|mbIconError)
		return
	}
	if folder == "" {
		return
	}
	setWindowText(a.editDest, folder)
	a.updateControlStates()
}

func (a *appWindow) onOpenDest() {
	dest := strings.TrimSpace(getWindowText(a.editDest))
	if dest == "" {
		dest = a.lastDest
	}
	if dest == "" {
		return
	}
	OpenFolderInExplorer(dest)
}

func (a *appWindow) onQualityChanged() {
	q := int(sendMsg(a.trackQuality, tbmGetPos, 0, 0))
	setWindowText(a.lblQualityVal, fmt.Sprintf("Calidad: %d %%", q))
}

func (a *appWindow) onStartConvert() {
	if a.converting {
		return
	}
	if len(a.items) == 0 {
		showMessageBox(a.hwnd, "FotoLista", "Añade primero una o más fotos HEIC/HEIF o una carpeta.", mbOK|mbIconInformation)
		return
	}

	destDir := strings.TrimSpace(getWindowText(a.editDest))
	if destDir == "" {
		showMessageBox(a.hwnd, "FotoLista", "Elige una carpeta de destino antes de convertir.", mbOK|mbIconInformation)
		return
	}

	quality := int(sendMsg(a.trackQuality, tbmGetPos, 0, 0))
	if quality < 1 || quality > 100 {
		quality = 90
	}
	stripEXIF := sendMsg(a.checkStripEXIF, bmGetCheck, 0, 0) == bstChecked

	itemsCopy := make([]converter.SourceItem, len(a.items))
	copy(itemsCopy, a.items)

	ctx, cancel := context.WithCancel(context.Background())
	a.converting = true
	a.cancelFunc = cancel
	a.lastDest = destDir

	sendMsg(a.progressBar, pbmSetRng32, 0, uintptr(len(itemsCopy)))
	sendMsg(a.progressBar, pbmSetPos, 0, 0)
	setWindowText(a.lblStatus, fmt.Sprintf("Iniciando conversión de %d fotos (calidad %d %%)...", len(itemsCopy), quality))
	a.updateControlStates()

	opts := converter.Options{
		DestDir:   destDir,
		Quality:   quality,
		StripEXIF: stripEXIF,
	}

	go func() {
		summary := converter.ConvertBatch(ctx, itemsCopy, opts, func(ev converter.ProgressEvent) {
			evCopy := ev
			a.mu.Lock()
			a.latestProgress = &evCopy
			a.mu.Unlock()
			postMsg(a.hwnd, wmAppProgress, 0, 0)
		})

		a.mu.Lock()
		a.finalSummary = &summary
		a.mu.Unlock()
		postMsg(a.hwnd, wmAppDone, 0, 0)
	}()
}

func (a *appWindow) onCancelConvert() {
	if !a.converting || a.cancelFunc == nil {
		return
	}
	a.cancelFunc()
	enableControl(a.btnCancel, false)
	setWindowText(a.lblStatus, "Cancelando conversión... esperando a terminar las fotos en curso.")
}

func (a *appWindow) onProgressMessage() {
	a.mu.Lock()
	ev := a.latestProgress
	a.latestProgress = nil
	a.mu.Unlock()

	if ev == nil || !a.converting {
		return
	}
	sendMsg(a.progressBar, pbmSetPos, uintptr(ev.Completed), 0)
	setWindowText(
		a.lblStatus,
		fmt.Sprintf(
			"Procesando %d/%d — %s (convertidas: %d, omitidas: %d, errores: %d)",
			ev.Completed, ev.Total, ev.CurrentFile, ev.Converted, ev.Skipped, ev.Errors,
		),
	)
}

func (a *appWindow) onDoneMessage() {
	a.mu.Lock()
	summary := a.finalSummary
	a.finalSummary = nil
	a.mu.Unlock()

	if a.cancelFunc != nil {
		a.cancelFunc()
		a.cancelFunc = nil
	}
	a.converting = false
	a.updateControlStates()

	if summary == nil {
		return
	}

	if summary.Canceled {
		setWindowText(
			a.lblStatus,
			fmt.Sprintf(
				"Cancelado: %d convertidas, %d omitidas, %d errores.",
				summary.Converted, summary.Skipped, summary.Errors,
			),
		)
	} else {
		sendMsg(a.progressBar, pbmSetPos, uintptr(summary.Total), 0)
		setWindowText(
			a.lblStatus,
			fmt.Sprintf(
				"Completado: %d convertidas, %d omitidas (ya existían), %d errores.",
				summary.Converted, summary.Skipped, summary.Errors,
			),
		)
	}

	if summary.Errors > 0 {
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf(
			"Conversión finalizada con %d error(es).\nConvertidas: %d | Omitidas: %d\n\nDetalles:\n",
			summary.Errors, summary.Converted, summary.Skipped,
		))
		failures := append([]converter.FileFailure(nil), summary.Failures...)
		sort.Slice(failures, func(i, j int) bool {
			return failures[i].SourcePath < failures[j].SourcePath
		})
		limit := len(failures)
		if limit > 10 {
			limit = 10
		}
		for i := 0; i < limit; i++ {
			sb.WriteString(fmt.Sprintf("- %s: %v\n", failures[i].SourcePath, failures[i].Err))
		}
		if len(failures) > limit {
			sb.WriteString(fmt.Sprintf("... y %d error(es) más.", len(failures)-limit))
		}
		showMessageBox(a.hwnd, "FotoLista — Errores en la conversión", sb.String(), mbOK|mbIconWarning)
	}
}

func (a *appWindow) onDropFiles(hDrop uintptr) {
	defer procDragFinish.Call(hDrop)
	if a.converting {
		return
	}
	count, _, _ := procDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	if count == 0 {
		return
	}
	paths := make([]string, 0, count)
	for i := uintptr(0); i < count; i++ {
		length, _, _ := procDragQueryFileW.Call(hDrop, i, 0, 0)
		if length == 0 {
			continue
		}
		buf := make([]uint16, length+1)
		procDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		paths = append(paths, syscall.UTF16ToString(buf))
	}
	a.addPaths(paths)
}

func wndProc(hwnd windows.Handle, uMsg uint32, wParam, lParam uintptr) uintptr {
	a := activeApp
	if a == nil {
		r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(uMsg), wParam, lParam)
		return r
	}

	switch uMsg {
	case wmSize:
		a.layout()
		return 0

	case wmGetMinMaxInfo:
		mmi := ptrFromLParam[minMaxInfo](lParam)
		mmi.PtMinTrackSize.X = int32(a.scale(560))
		mmi.PtMinTrackSize.Y = int32(a.scale(480))
		return 0

	case wmDpiChanged:
		newDPI := int(loWord(wParam))
		if newDPI >= 72 && newDPI <= 480 {
			a.dpi = newDPI
			a.createFonts()
			a.applyFonts()
			suggested := ptrFromLParam[rect](lParam)
			procMoveWindow.Call(
				uintptr(hwnd),
				uintptr(suggested.Left),
				uintptr(suggested.Top),
				uintptr(suggested.Right-suggested.Left),
				uintptr(suggested.Bottom-suggested.Top),
				1,
			)
			a.layout()
		}
		return 0

	case wmCtlColorStatic:
		hdc := wParam
		procSetBkMode.Call(hdc, transparentBk)
		if windows.Handle(lParam) == a.lblSubtitle {
			c, _, _ := procGetSysColor.Call(colorGrayText)
			procSetTextColor.Call(hdc, c)
		} else {
			c, _, _ := procGetSysColor.Call(colorWindowText)
			procSetTextColor.Call(hdc, c)
		}
		return uintptr(a.bgBrush)

	case wmHScroll:
		if windows.Handle(lParam) == a.trackQuality {
			a.onQualityChanged()
		}
		return 0

	case wmCommand:
		id := loWord(wParam)
		notify := hiWord(wParam)
		switch id {
		case idBtnAddFiles:
			if notify == bnClicked {
				a.onAddFiles()
			}
		case idBtnAddFolder:
			if notify == bnClicked {
				a.onAddFolder()
			}
		case idBtnRemoveSel:
			if notify == bnClicked {
				a.onRemoveSelected()
			}
		case idBtnClearList:
			if notify == bnClicked {
				a.onClearList()
			}
		case idListFiles:
			if notify == lbnSelChange {
				a.updateControlStates()
			}
		case idEditDest:
			// EN_CHANGE = 0x0300
			if notify == 0x0300 {
				a.updateControlStates()
			}
		case idBtnBrowseDest:
			if notify == bnClicked {
				a.onBrowseDest()
			}
		case idBtnOpenDest:
			if notify == bnClicked {
				a.onOpenDest()
			}
		case idBtnConvert:
			if notify == bnClicked {
				a.onStartConvert()
			}
		case idBtnCancel:
			if notify == bnClicked {
				a.onCancelConvert()
			}
		}
		return 0

	case wmDropFiles:
		a.onDropFiles(wParam)
		return 0

	case wmAppProgress:
		a.onProgressMessage()
		return 0

	case wmAppDone:
		a.onDoneMessage()
		return 0

	case wmClose:
		if a.converting && a.cancelFunc != nil {
			a.cancelFunc()
		}
		procDestroyWindow.Call(uintptr(hwnd))
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(uMsg), wParam, lParam)
	return r
}
