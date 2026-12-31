//go:build windows

// Ikon system tray (pojok kanan bawah, dekat jam) seperti Tailscale:
// menutup jendela hanya menyembunyikannya ke tray, agen tetap jalan.
// Berhenti sungguhan hanya lewat menu tray "Hentikan".
// Murni Win32 Shell_NotifyIcon via syscall, tanpa dependensi luar.
package main

import (
	"syscall"
	"unsafe"
)

var (
	shell32 = syscall.NewLazyDLL("shell32.dll")

	procShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	procLoadIconW             = user32.NewProc("LoadIconW")
	procCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	procAppendMenuW           = user32.NewProc("AppendMenuW")
	procTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	procDestroyMenu           = user32.NewProc("DestroyMenu")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	procFindWindowW           = user32.NewProc("FindWindowW")
)

const (
	wmTrayCallback = 0x8001 // WM_APP + 1

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	idTrayOpen = 201
	idTrayStop = 203

	swHide    = 0
	swShow    = 5
	swRestore = 9
)

// notifyIconData meniru NOTIFYICONDATAW (976 byte di amd64).
type notifyIconData struct {
	Size        uint32
	_           uint32
	Wnd         uintptr
	ID          uint32
	Flags       uint32
	CallbackMsg uint32
	_           uint32
	Icon        uintptr
	Tip         [128]uint16
	State       uint32
	StateMask   uint32
	Info        [256]uint16
	Timeout     uint32 // union dengan Version
	InfoTitle   [64]uint16
	InfoFlags   uint32
	GUID        [16]byte
	BalloonIcon uintptr
}

var (
	trayAdded        bool
	trayBalloonShown bool
	lastTrayTip      string
	// Pesan "TaskbarCreated" dikirim Windows bila Explorer restart;
	// ikon tray harus didaftarkan ulang saat itu.
	wmTaskbarCreated uint32
)

func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := copy(dst, u)
	if n < len(dst) {
		dst[n] = 0
	} else {
		dst[len(dst)-1] = 0
	}
}

func trayTip() string {
	if serverErr != "" {
		return appTitle + " — belum jalan"
	}
	return appTitle + " — jalan"
}

func trayData(flags uint32) notifyIconData {
	icon := appIcon(32) // ikon Bengkel C, sama dengan jendela/shortcut
	d := notifyIconData{
		Wnd:         hwndMain,
		ID:          1,
		Flags:       flags,
		CallbackMsg: wmTrayCallback,
		Icon:        icon,
	}
	d.Size = uint32(unsafe.Sizeof(d))
	copyUTF16(d.Tip[:], trayTip())
	return d
}

func addTrayIcon() {
	if unsafe.Sizeof(notifyIconData{}) != 976 {
		return // ukuran struct salah, jangan panggil Shell_NotifyIcon
	}
	d := trayData(nifMessage | nifIcon | nifTip)
	r, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	trayAdded = r != 0
	lastTrayTip = trayTip()
}

// updateTrayTip memperbarui tooltip hanya bila status berubah.
func updateTrayTip() {
	if !trayAdded || trayTip() == lastTrayTip {
		return
	}
	d := trayData(nifTip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	lastTrayTip = trayTip()
}

func removeTrayIcon() {
	if !trayAdded {
		return
	}
	d := trayData(0)
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	trayAdded = false
}

func showMainWindow() {
	procShowWindow.Call(hwndMain, swRestore)
	procSetForegroundWindow.Call(hwndMain)
	refreshLabels()
}

// hideToTray menyembunyikan jendela; agen dan server tetap jalan.
func hideToTray() {
	if !trayAdded {
		addTrayIcon()
	}
	procShowWindow.Call(hwndMain, swHide)
	if trayAdded && !trayBalloonShown {
		trayBalloonShown = true
		d := trayData(nifInfo)
		copyUTF16(d.InfoTitle[:], appTitle)
		copyUTF16(d.Info[:], "Masih jalan di sini (dekat jam). Klik ikonnya untuk membuka, klik kanan lalu Hentikan untuk berhenti.")
		d.InfoFlags = niifInfo
		procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	}
}

// stopAgent berhenti sungguhan: cabut ikon tray lalu tutup jendela.
func stopAgent() {
	removeTrayIcon()
	procDestroyWindow.Call(hwndMain)
}

func showTrayMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	status := "Status: jalan — siap diperintah Betty (v" + appVersion + ")"
	if serverErr != "" {
		status = "Status: belum jalan (v" + appVersion + ")"
	}
	procAppendMenuW.Call(menu, mfString, idTrayOpen, uintptr(unsafe.Pointer(utf16Ptr("Buka Jendela"))))
	procAppendMenuW.Call(menu, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(utf16Ptr(status))))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	procAppendMenuW.Call(menu, mfString, idTrayStop, uintptr(unsafe.Pointer(utf16Ptr("Hentikan"))))

	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	// Wajib supaya menu tertutup saat klik di luar menu.
	procSetForegroundWindow.Call(hwndMain)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd,
		uintptr(p.X), uintptr(p.Y), 0, hwndMain, 0)
	switch cmd {
	case idTrayOpen:
		showMainWindow()
	case idTrayStop:
		stopAgent()
	}
}

// handleTrayEvent menangani klik pada ikon tray.
// lParam berisi pesan mouse (WM_LBUTTONUP, WM_RBUTTONUP, ...).
func handleTrayEvent(lParam uintptr) {
	switch lParam & 0xFFFF {
	case 0x0202, 0x0203: // WM_LBUTTONUP, WM_LBUTTONDBLCLK
		showMainWindow()
	case 0x0205, 0x007B: // WM_RBUTTONUP, WM_CONTEXTMENU
		showTrayMenu()
	}
}
