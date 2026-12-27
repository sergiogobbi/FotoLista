//go:build windows

package winui

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW             = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW             = user32.NewProc("RegisterClassExW")
	procCreateWindowExW              = user32.NewProc("CreateWindowExW")
	procDefWindowProcW               = user32.NewProc("DefWindowProcW")
	procDestroyWindow                = user32.NewProc("DestroyWindow")
	procShowWindow                   = user32.NewProc("ShowWindow")
	procUpdateWindow                 = user32.NewProc("UpdateWindow")
	procGetMessageW                  = user32.NewProc("GetMessageW")
	procIsDialogMessageW             = user32.NewProc("IsDialogMessageW")
	procTranslateMessage             = user32.NewProc("TranslateMessage")
	procDispatchMessageW             = user32.NewProc("DispatchMessageW")
	procPostQuitMessage              = user32.NewProc("PostQuitMessage")
	procPostMessageW                 = user32.NewProc("PostMessageW")
	procSendMessageW                 = user32.NewProc("SendMessageW")
	procLoadCursorW                  = user32.NewProc("LoadCursorW")
	procLoadIconW                    = user32.NewProc("LoadIconW")
	procGetSysColorBrush             = user32.NewProc("GetSysColorBrush")
	procGetSysColor                  = user32.NewProc("GetSysColor")
	procGetClientRect                = user32.NewProc("GetClientRect")
	procMoveWindow                   = user32.NewProc("MoveWindow")
	procSetWindowTextW               = user32.NewProc("SetWindowTextW")
	procGetWindowTextLengthW         = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW               = user32.NewProc("GetWindowTextW")
	procEnableWindow                 = user32.NewProc("EnableWindow")
	procMessageBoxW                  = user32.NewProc("MessageBoxW")
	procSetProcessDpiAwarenessCtx    = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware           = user32.NewProc("SetProcessDPIAware")
	procGetDpiForWindow              = user32.NewProc("GetDpiForWindow")
	procGetDC                        = user32.NewProc("GetDC")
	procReleaseDC                    = user32.NewProc("ReleaseDC")
	procInvalidateRect               = user32.NewProc("InvalidateRect")
	procGetSystemMetrics             = user32.NewProc("GetSystemMetrics")
	procCreateFontW                  = gdi32.NewProc("CreateFontW")
	procDeleteObject                 = gdi32.NewProc("DeleteObject")
	procSetBkMode                    = gdi32.NewProc("SetBkMode")
	procSetTextColor                 = gdi32.NewProc("SetTextColor")
	procGetDeviceCaps                = gdi32.NewProc("GetDeviceCaps")
	procInitCommonControlsEx         = comctl32.NewProc("InitCommonControlsEx")
	procGetOpenFileNameW             = comdlg32.NewProc("GetOpenFileNameW")
	procDragAcceptFiles              = shell32.NewProc("DragAcceptFiles")
	procDragQueryFileW               = shell32.NewProc("DragQueryFileW")
	procDragFinish                   = shell32.NewProc("DragFinish")
	procShellExecuteW                = shell32.NewProc("ShellExecuteW")
	procCoInitializeEx               = ole32.NewProc("CoInitializeEx")
	procCoUninitialize               = ole32.NewProc("CoUninitialize")
	procCoCreateInstance             = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree                = ole32.NewProc("CoTaskMemFree")
)

const (
	// Window styles
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsTabStop          = 0x00010000
	wsGroup            = 0x00020000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	wsHScroll          = 0x00100000
	wsClipChildren     = 0x02000000

	wsExClientEdge = 0x00000200
	wsExControlPar = 0x00010000

	// Button styles
	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003
	bsGroupBox      = 0x00000007

	// Static styles
	ssLeft         = 0x00000000
	ssRight        = 0x00000002
	ssNoPrefix     = 0x00000080
	ssEndEllipsis  = 0x00004000
	ssPathEllipsis = 0x00004000

	// Edit styles
	esLeft        = 0x0000
	esAutoHScroll = 0x0080

	// ListBox styles & messages
	lbsNotify           = 0x0001
	lbsNoIntegralHeight = 0x0100
	lbsExtendedSel      = 0x0800
	lbAddString         = 0x0180
	lbResetContent      = 0x0184
	lbGetCount          = 0x018B
	lbGetSelCount       = 0x0190
	lbGetSelItems       = 0x0191
	lbSetHorizontalExt  = 0x0194

	// Trackbar styles & messages
	tbsAutoTicks = 0x0001
	tbmGetPos    = 0x0400
	tbmSetPos    = 0x0405
	tbmSetRange  = 0x0406
	tbmSetTicFrq = 0x0414

	// Progress bar styles & messages
	pbsSmooth   = 0x01
	pbmSetRange = 0x0401
	pbmSetPos   = 0x0402
	pbmSetRng32 = 0x0406

	// Button messages
	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstUnchecked = 0
	bstChecked   = 1

	// Common messages
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmClose          = 0x0010
	wmGetMinMaxInfo  = 0x0024
	wmSetFont        = 0x0030
	wmCommand        = 0x0111
	wmHScroll        = 0x0114
	wmCtlColorStatic = 0x0138
	wmDropFiles      = 0x0233
	wmDpiChanged     = 0x02E0
	wmApp            = 0x8000

	// Custom app messages
	wmAppProgress = wmApp + 1
	wmAppDone     = wmApp + 2

	// Misc constants
	swShowNormal       = 1
	idcArrow           = 32512
	idiApplication     = 32512
	colorBtnFace       = 15
	colorWindowText    = 8
	colorGrayText      = 17
	transparentBk      = 1
	logPixelsX         = 88
	smCxScreen         = 0
	smCyScreen         = 1
	mbOK               = 0x00000000
	mbIconInformation  = 0x00000040
	mbIconWarning      = 0x00000030
	mbIconError        = 0x00000010
	iccStandardClasses = 0x00004000
	iccProgressClass   = 0x00000020
	iccBarClasses      = 0x00000004
	fwNormal           = 400
	fwSemiBold         = 600
	defaultCharset     = 1
	clearTypeQuality   = 5
	bnClicked          = 0
	lbnSelChange       = 1

	coinitApartmentThreaded = 0x2
	coinitDisableOle1DDE    = 0x4
)

type point struct {
	X int32
	Y int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type minMaxInfo struct {
	PtReserved     point
	PtMaxSize      point
	PtMaxPosition  point
	PtMinTrackSize point
	PtMaxTrackSize point
}

type msg struct {
	Hwnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type initCommonControlsEx struct {
	DwSize uint32
	DwICC  uint32
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func getModuleHandle() windows.Handle {
	h, _, _ := procGetModuleHandleW.Call(0)
	return windows.Handle(h)
}

func enableDPIAwareness() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		neg4 := ^uintptr(3)
		r, _, _ := procSetProcessDpiAwarenessCtx.Call(neg4)
		if r != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

func getWindowDPI(hwnd windows.Handle) int {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		dpi, _, _ := procGetDpiForWindow.Call(uintptr(hwnd))
		if dpi >= 72 && dpi <= 480 {
			return int(dpi)
		}
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc != 0 {
		defer procReleaseDC.Call(0, hdc)
		dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
		if dpi >= 72 && dpi <= 480 {
			return int(dpi)
		}
	}
	return 96
}

func initCommonControls() {
	icc := initCommonControlsEx{
		DwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})),
		DwICC:  iccStandardClasses | iccProgressClass | iccBarClasses,
	}
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))
}

func createUIFont(dpi int, pt int, weight int32) windows.Handle {
	height := -int32((pt*dpi + 36) / 72)
	h, _, _ := procCreateFontW.Call(
		uintptr(height),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		defaultCharset,
		0, 0,
		clearTypeQuality,
		0,
		uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))),
	)
	return windows.Handle(h)
}

func setWindowText(hwnd windows.Handle, text string) {
	procSetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(utf16Ptr(text))))
}

func getWindowText(hwnd windows.Handle) string {
	n, _, _ := procGetWindowTextLengthW.Call(uintptr(hwnd))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func enableControl(hwnd windows.Handle, enabled bool) {
	var v uintptr
	if enabled {
		v = 1
	}
	procEnableWindow.Call(uintptr(hwnd), v)
}

func sendMsg(hwnd windows.Handle, m uint32, wParam, lParam uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(uintptr(hwnd), uintptr(m), wParam, lParam)
	return r
}

func postMsg(hwnd windows.Handle, m uint32, wParam, lParam uintptr) {
	procPostMessageW.Call(uintptr(hwnd), uintptr(m), wParam, lParam)
}

func showMessageBox(owner windows.Handle, title, text string, flags uint32) {
	procMessageBoxW.Call(
		uintptr(owner),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(flags),
	)
}

func loWord(v uintptr) uint16 {
	return uint16(v & 0xFFFF)
}

func hiWord(v uintptr) uint16 {
	return uint16((v >> 16) & 0xFFFF)
}

func ptrFromLParam[T any](lParam uintptr) *T {
	return *(**T)(unsafe.Pointer(&lParam))
}
