//go:build windows

package main

// Shortcut Desktop: dibuat lewat COM IShellLinkW + IPersistFile
// (cara resmi Windows), tanpa PowerShell/wscript dan tanpa dependensi
// luar — cukup syscall ke ole32/shell32 seperti bagian lain agen ini.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	ole32 = syscall.NewLazyDLL("ole32.dll")
	// shell32 sudah dideklarasikan di tray_windows.go.

	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procSHGetFolderPathW = shell32.NewProc("SHGetFolderPathW")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	// CLSID_ShellLink {00021401-0000-0000-C000-000000000046}
	clsidShellLink = guid{0x00021401, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	// IID_IShellLinkW {000214F9-0000-0000-C000-000000000046}
	iidShellLinkW = guid{0x000214F9, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	// IID_IPersistFile {0000010B-0000-0000-C000-000000000046}
	iidPersistFile = guid{0x0000010B, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// Indeks vtable. IShellLinkW: IUnknown 0-2, lalu GetPath 3,
// GetIDList 4, SetIDList 5, GetDescription 6, SetDescription 7,
// GetWorkingDirectory 8, SetWorkingDirectory 9, GetArguments 10,
// SetArguments 11, GetHotkey 12, SetHotkey 13, GetShowCmd 14,
// SetShowCmd 15, GetIconLocation 16, SetIconLocation 17,
// SetRelativePath 18, Resolve 19, SetPath 20.
// IPersistFile: IUnknown 0-2, GetClassID 3, IsDirty 4, Load 5, Save 6.
const (
	vtblQueryInterface      = 0
	vtblRelease             = 2
	vtblSetDescription      = 7
	vtblSetWorkingDirectory = 9
	vtblSetIconLocation     = 17
	vtblSetPath             = 20
	vtblPersistSave         = 6
)

type comObject struct{ vtbl *[64]uintptr }

// comCall memanggil metode vtable ke-index pada objek COM this.
func comCall(this unsafe.Pointer, index int, args ...uintptr) uintptr {
	fn := (*comObject)(this).vtbl[index]
	all := append([]uintptr{uintptr(this)}, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func hresultErr(what string, hr uintptr) error {
	if int32(hr) >= 0 { // S_OK / S_FALSE
		return nil
	}
	return fmt.Errorf("%s gagal (HRESULT 0x%08X)", what, uint32(hr))
}

// desktopDir: folder Desktop pemilik, mengikuti pengalihan OneDrive
// bila ada (SHGetFolderPathW CSIDL_DESKTOPDIRECTORY), cadangan
// %USERPROFILE%\Desktop.
func desktopDir() (string, error) {
	buf := make([]uint16, 1024)
	const csidlDesktopDirectory = 0x0010
	r, _, _ := procSHGetFolderPathW.Call(0, csidlDesktopDirectory, 0, 0,
		uintptr(unsafe.Pointer(&buf[0])))
	if int32(r) >= 0 {
		if dir := syscall.UTF16ToString(buf); dir != "" {
			return dir, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("folder Desktop tidak ketemu: %w", err)
	}
	return filepath.Join(home, "Desktop"), nil
}

// createDesktopShortcut membuat/menimpa "Mouse Remote Betty v<versi>.lnk"
// di Desktop, menunjuk ke .exe yang sedang jalan. Mengembalikan jalur
// berkas shortcut-nya.
func createDesktopShortcut() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("alamat .exe tidak ketemu: %w", err)
	}
	desktop, err := desktopDir()
	if err != nil {
		return "", err
	}
	lnkPath := filepath.Join(desktop, appTitle+".lnk")

	// COINIT_APARTMENTTHREADED = 0x2. S_FALSE (sudah terinisialisasi)
	// tetap boleh lanjut; RPC_E_CHANGED_MODE berarti thread ini sudah
	// memakai model lain — COM tetap bisa dipakai, tapi jangan
	// CoUninitialize yang bukan milik kita.
	hr, _, _ := procCoInitializeEx.Call(0, 0x2)
	ownInit := int32(hr) >= 0
	if ownInit {
		defer procCoUninitialize.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE
		return "", hresultErr("CoInitializeEx", hr)
	}

	var link unsafe.Pointer
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidShellLinkW)),
		uintptr(unsafe.Pointer(&link)))
	if err := hresultErr("CoCreateInstance(ShellLink)", hr); err != nil {
		return "", err
	}
	defer comCall(link, vtblRelease)

	set := func(index int, what, value string) error {
		p, err := syscall.UTF16PtrFromString(value)
		if err != nil {
			return err
		}
		return hresultErr(what, comCall(link, index, uintptr(unsafe.Pointer(p))))
	}
	if err := set(vtblSetPath, "IShellLink.SetPath", exe); err != nil {
		return "", err
	}
	// Folder kerja = folder .exe, ikon = ikon .exe itu sendiri.
	_ = set(vtblSetWorkingDirectory, "IShellLink.SetWorkingDirectory", filepath.Dir(exe))
	_ = set(vtblSetDescription, "IShellLink.SetDescription",
		"Mouse Remote Betty v"+appVersion+" — agen mouse/keyboard/screenshot lewat Tailscale")
	if p, err := syscall.UTF16PtrFromString(exe); err == nil {
		_ = hresultErr("IShellLink.SetIconLocation",
			comCall(link, vtblSetIconLocation, uintptr(unsafe.Pointer(p)), 0))
	}

	var persist unsafe.Pointer
	hr = comCall(link, vtblQueryInterface,
		uintptr(unsafe.Pointer(&iidPersistFile)),
		uintptr(unsafe.Pointer(&persist)))
	if err := hresultErr("QueryInterface(IPersistFile)", hr); err != nil {
		return "", err
	}
	defer comCall(persist, vtblRelease)

	p, err := syscall.UTF16PtrFromString(lnkPath)
	if err != nil {
		return "", err
	}
	// IPersistFile.Save(path, fRemember=TRUE): menimpa shortcut lama
	// dengan nama sama, jadi tombol ini juga memperbaiki shortcut
	// yang alamatnya sudah basi sesudah .exe dipindah.
	hr = comCall(persist, vtblPersistSave, uintptr(unsafe.Pointer(p)), 1)
	if err := hresultErr("IPersistFile.Save", hr); err != nil {
		return "", err
	}
	// Satu shortcut saja: hapus shortcut versi lama
	// ("Mouse Remote Betty v*.lnk" selain yang baru dibuat ini),
	// supaya Desktop tidak menumpuk tiap versi. Kegagalan menghapus
	// dilaporkan bersama jalur shortcut yang sudah jadi, bukan
	// menyembunyikan keberhasilannya.
	if err := removeOldShortcuts(desktop, filepath.Base(lnkPath)); err != nil {
		return lnkPath, err
	}
	return lnkPath, nil
}

// removeOldShortcuts menghapus shortcut Mouse Remote versi lama di
// folder Desktop, menyisakan keepName.
func removeOldShortcuts(desktop, keepName string) error {
	entries, err := os.ReadDir(desktop)
	if err != nil {
		return fmt.Errorf("membaca folder Desktop: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	var failed []string
	for _, name := range oldShortcutNames(names, keepName) {
		if err := os.Remove(filepath.Join(desktop, name)); err != nil {
			failed = append(failed, name)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("shortcut lama tidak terhapus: %s", strings.Join(failed, ", "))
	}
	return nil
}

// ensureDesktopShortcutFirstRun: pada jalan pertama versi ini, buat
// shortcut Desktop sekali. Penanda per versi supaya menghapus shortcut
// tidak membuatnya muncul lagi tiap jalan, tapi versi baru tetap
// membuat shortcut-nya sendiri. Sesudah itu tombol di jendela yang
// berkuasa.
func ensureDesktopShortcutFirstRun() {
	marker := filepath.Join(filepath.Dir(tokenPath), "shortcut-"+appVersion+"-diatur.txt")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	if lnk, err := createDesktopShortcut(); err != nil && lnk == "" {
		return // coba lagi jalan berikutnya; tombol manual tetap ada
	}
	_ = os.MkdirAll(filepath.Dir(tokenPath), 0o700)
	_ = os.WriteFile(marker, []byte("sudah diatur\n"), 0o600)
}
