//go:build windows

package winui

import (
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ofnAllowMultiSelect = 0x00000200
	ofnExplorer         = 0x00080000
	ofnFileMustExist    = 0x00001000
	ofnPathMustExist    = 0x00000800
	ofnHideReadOnly     = 0x00000004
	ofnNoChangeDir      = 0x00000008

	clsctxInprocServer = 0x1
	fosPickFolders     = 0x00000020
	fosForceFileSystem = 0x00000040
	fosPathMustExist   = 0x00000800
	sigdnFileSysPath   = 0x80058000
	hrErrorCancelled   = 0x800704C7
)

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         windows.Handle
	HInstance         windows.Handle
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        unsafe.Pointer
	DwReserved        uint32
	FlagsEx           uint32
}

// OpenHEICFiles muestra el selector nativo de Windows para elegir múltiples fotos HEIC/HEIF.
func OpenHEICFiles(owner windows.Handle) ([]string, error) {
	// Buffer amplio (~256 KiB) para poder seleccionar cientos de archivos a la vez.
	const bufChars = 131072
	buf := make([]uint16, bufChars)

	filter := buildDoubleNullFilter(
		"Fotos HEIC/HEIF (*.heic;*.heif)", "*.heic;*.heif",
		"Todos los archivos (*.*)", "*.*",
	)
	title := utf16Ptr("Seleccionar fotos HEIC/HEIF")

	ofn := openFileNameW{
		LStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		HwndOwner:   owner,
		LpstrFilter: &filter[0],
		LpstrFile:   &buf[0],
		NMaxFile:    bufChars,
		LpstrTitle:  title,
		Flags:       ofnExplorer | ofnAllowMultiSelect | ofnFileMustExist | ofnPathMustExist | ofnHideReadOnly | ofnNoChangeDir,
	}

	ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return nil, nil
	}

	return parseMultiSelectBuffer(buf), nil
}

func buildDoubleNullFilter(pairs ...string) []uint16 {
	var out []uint16
	for _, s := range pairs {
		u, _ := syscall.UTF16FromString(s)
		out = append(out, u...)
	}
	out = append(out, 0)
	return out
}

func parseMultiSelectBuffer(buf []uint16) []string {
	var parts []string
	start := 0
	for i := 0; i < len(buf); i++ {
		if buf[i] == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		return parts
	}
	dir := parts[0]
	files := make([]string, 0, len(parts)-1)
	for _, name := range parts[1:] {
		files = append(files, filepath.Join(dir, name))
	}
	return files
}

var (
	clsidFileOpenDialog = windows.GUID{
		Data1: 0xDC1C5A9C,
		Data2: 0xE88A,
		Data3: 0x4DDE,
		Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7},
	}
	iidIFileOpenDialog = windows.GUID{
		Data1: 0xD57C7288,
		Data2: 0xD4AD,
		Data3: 0x4768,
		Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60},
	}
)

type comObject struct {
	vtbl *[32]uintptr
}

func (o *comObject) release() {
	if o == nil {
		return
	}
	syscall.SyscallN(o.vtbl[2], uintptr(unsafe.Pointer(o)))
}

// PickFolder abre el selector moderno de carpetas de Windows (IFileOpenDialog).
func PickFolder(owner windows.Handle, title string) (string, error) {
	var dialog *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
		uintptr(unsafe.Pointer(&dialog)),
	)
	if int32(hr) < 0 || dialog == nil {
		return "", fmt.Errorf("no se pudo crear el diálogo de carpetas (0x%08x)", uint32(hr))
	}
	defer dialog.release()

	// IFileDialog::GetOptions (vtable index 10)
	var opts uint32
	hr, _, _ = syscall.SyscallN(dialog.vtbl[10], uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&opts)))
	if int32(hr) >= 0 {
		opts |= fosPickFolders | fosForceFileSystem | fosPathMustExist
		// IFileDialog::SetOptions (vtable index 9)
		syscall.SyscallN(dialog.vtbl[9], uintptr(unsafe.Pointer(dialog)), uintptr(opts))
	}

	if title != "" {
		// IFileDialog::SetTitle (vtable index 17)
		syscall.SyscallN(dialog.vtbl[17], uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(utf16Ptr(title))))
	}

	// IModalWindow::Show (vtable index 3)
	hr, _, _ = syscall.SyscallN(dialog.vtbl[3], uintptr(unsafe.Pointer(dialog)), uintptr(owner))
	if uint32(hr) == hrErrorCancelled {
		return "", nil
	}
	if int32(hr) < 0 {
		return "", fmt.Errorf("error mostrando diálogo de carpetas (0x%08x)", uint32(hr))
	}

	// IFileDialog::GetResult (vtable index 20) -> IShellItem
	var item *comObject
	hr, _, _ = syscall.SyscallN(dialog.vtbl[20], uintptr(unsafe.Pointer(dialog)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return "", fmt.Errorf("no se pudo leer la carpeta seleccionada (0x%08x)", uint32(hr))
	}
	defer item.release()

	// IShellItem::GetDisplayName (vtable index 5)
	var pathPtr *uint16
	hr, _, _ = syscall.SyscallN(
		item.vtbl[5],
		uintptr(unsafe.Pointer(item)),
		uintptr(uint32(sigdnFileSysPath)),
		uintptr(unsafe.Pointer(&pathPtr)),
	)
	if int32(hr) < 0 || pathPtr == nil {
		return "", fmt.Errorf("no se pudo obtener la ruta de la carpeta (0x%08x)", uint32(hr))
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pathPtr)))

	return windows.UTF16PtrToString(pathPtr), nil
}

// OpenFolderInExplorer abre una carpeta en el Explorador de Windows.
func OpenFolderInExplorer(path string) {
	if path == "" {
		return
	}
	procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("open"))),
		uintptr(unsafe.Pointer(utf16Ptr(path))),
		0,
		0,
		swShowNormal,
	)
}
