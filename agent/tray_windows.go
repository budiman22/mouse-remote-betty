//go:build windows

// Ikon system tray (pojok kanan bawah, dekat jam) seperti Tailscale:
// menutup jendela hanya menyembunyikannya ke tray, agen tetap jalan.
// Berhenti sungguhan hanya lewat menu tray "Hentikan".
// Murni Win32 Shell_NotifyIcon via syscall, tanpa dependensi luar.
package main

import (
	"sync"
	"sync/atomic"
	"syscall"
	"time"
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
	procPostMessageW          = user32.NewProc("PostMessageW")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procBringWindowToTop      = user32.NewProc("BringWindowToTop")
	procIsIconic              = user32.NewProc("IsIconic")
)

const (
	wmTrayCallback = 0x8001 // WM_APP + 1
	// wmShowRequest: permintaan menampilkan jendela dari utas HTTP
	// (endpoint /show). Jendela hanya boleh disentuh utas pemiliknya,
	// jadi handler HTTP cukup mem-posting pesan ini.
	wmShowRequest = 0x8002 // WM_APP + 2
	// wmTrayFailed: goroutine tray melaporkan ikon gagal
	// didaftarkan berulang kali; utas jendela yang menampilkan
	// jendela + kotak pesan.
	wmTrayFailed = 0x8003 // WM_APP + 3
	// wmShortcutDone: hasil pembuatan shortcut dari goroutine COM.
	wmShortcutDone = 0x8004 // WM_APP + 4
	// wmStopNow: ikon tray sudah dicabut (atau menyerah menunggu),
	// utas jendela boleh menghancurkan jendela.
	wmStopNow = 0x8005 // WM_APP + 5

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

// Keadaan tray. Semua panggilan Shell_NotifyIcon dikerjakan SATU
// goroutine khusus (trayWorker), tidak pernah utas jendela dan tidak
// pernah handler HTTP: Shell_NotifyIcon adalah IPC sinkron ke
// Explorer, jadi Explorer yang sibuk/macet akan menggantung siapa pun
// yang memanggilnya. Di v4.7 verifikasi NIM_MODIFY tiap 5 detik jalan
// di utas jendela (WM_TIMER) — jendela jadi "Not responding" padahal
// server HTTP tetap menjawab ping. Utas lain hanya membaca atomik di
// bawah ini dan menitip permintaan lewat kanal trayJobs (tidak
// pernah menunggu).
var (
	trayAddedFlag  atomic.Bool
	trayFailStreak atomic.Int64
	trayErrMu      sync.Mutex
	trayLastErr    string
	// Hanya disentuh utas jendela.
	trayBalloonShown bool
	trayErrorShown   bool
	// wmShowRegistered: pesan terdaftar "tampilkan jendelamu" yang
	// disiarkan instansi kedua (klik shortcut saat agen sembunyi di
	// tray). ShowWindow dari proses lain sering tidak mengangkat
	// jendela ke depan (pembatasan foreground Windows), jadi instansi
	// pertama sendiri yang menampilkan jendelanya saat pesan ini tiba.
	wmShowRegistered uint32
	// Pesan "TaskbarCreated" dikirim Windows bila Explorer restart;
	// ikon tray harus didaftarkan ulang saat itu.
	wmTaskbarCreated uint32
)

func trayIsAdded() bool { return trayAddedFlag.Load() }

func trayLastError() string {
	trayErrMu.Lock()
	defer trayErrMu.Unlock()
	return trayLastErr
}

func setTrayError(s string) {
	trayErrMu.Lock()
	trayLastErr = s
	trayErrMu.Unlock()
}

// trayJob: permintaan untuk goroutine tray. Semua pengiriman tidak
// memblokir (kanal berpenyangga, permintaan berlebih dibuang karena
// pekerjaan berikutnya memeriksa keadaan terbaru juga).
type trayJob int

const (
	trayJobSync    trayJob = iota // pastikan ikon terdaftar + tooltip benar
	trayJobBalloon                // tampilkan balon "masih jalan di sini"
	trayJobDelete                 // cabut ikon (berhenti)
)

var trayJobs = make(chan trayJob, 8)

func enqueueTrayJob(j trayJob) {
	select {
	case trayJobs <- j:
	default: // goroutine tray sedang sibuk; permintaan ini terwakili yang lain
	}
}

// requestTraySync meminta goroutine tray memastikan ikon terdaftar.
// Aman dari utas mana pun, tidak pernah menunggu Explorer.
func requestTraySync() { enqueueTrayJob(trayJobSync) }

func requestTrayDelete() { enqueueTrayJob(trayJobDelete) }

// startTrayWorker menjalankan goroutine tray: mendaftarkan ikon,
// memverifikasinya tiap 5 detik (NIM_MODIFY; gagal = ikon hilang,
// daftar ulang), dan mengerjakan permintaan dari utas lain. Inilah
// satu-satunya tempat Shell_NotifyIcon dipanggil.
func startTrayWorker() {
	go func() {
		addTrayIcon()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				verifyTrayIcon()
			case job := <-trayJobs:
				switch job {
				case trayJobSync:
					if trayIsAdded() {
						verifyTrayIcon()
					} else {
						addTrayIcon()
					}
				case trayJobBalloon:
					showTrayBalloon()
				case trayJobDelete:
					removeTrayIcon()
				}
			}
		}
	}()
}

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

// addTrayIcon mendaftarkan ikon tray dan melaporkan keberhasilannya.
// Kegagalan dicatat (trayFailStreak/trayLastErr), bukan ditelan: /ping
// tray=ada tidak boleh berbohong dan pemilik harus tahu bila ikonnya
// tidak diterima Explorer.
func addTrayIcon() bool {
	if unsafe.Sizeof(notifyIconData{}) != 976 {
		trayAddedFlag.Store(false)
		setTrayError("ukuran struct NOTIFYICONDATA salah")
		return false
	}
	d := trayData(nifMessage | nifIcon | nifTip)
	r, _, e := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	if r == 0 {
		// Mungkin ikon lama masih terdaftar (Explorer restart tidak
		// selalu membersihkannya): hapus lalu tambah sekali lagi.
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
		r, _, e = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	}
	if r == 0 {
		trayAddedFlag.Store(false)
		streak := trayFailStreak.Add(1)
		setTrayError(e.Error())
		if streak >= 10 {
			// Beri tahu utas jendela; dia yang memutuskan
			// menampilkan jendela + sebabnya.
			procPostMessageW.Call(hwndMain, wmTrayFailed, 0, 0)
		}
		return false
	}
	// NIM_MODIFY sesudah ADD memastikan ikon, tooltip, dan pesan
	// callback benar-benar terpasang di shell.
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	trayAddedFlag.Store(true)
	trayFailStreak.Store(0)
	setTrayError("")
	return true
}

// verifyTrayIcon memeriksa ikon tray masih dikenal Explorer. NIM_MODIFY
// pada ikon yang sudah hilang (Explorer restart, ikon dibersihkan)
// mengembalikan FALSE; saat itu ikon didaftarkan ulang. Tanpa ini
// trayAdded bisa tetap true padahal ikonnya sudah tidak ada — persis
// cacat uji 2026-12-31: /ping bilang tray=ada, ikon tidak kelihatan,
// jendela tidak bisa dibuka lagi.
// verifyTrayIcon hanya boleh dipanggil goroutine tray.
func verifyTrayIcon() {
	if !trayIsAdded() {
		addTrayIcon()
		return
	}
	d := trayData(nifTip)
	r, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	if r == 0 {
		trayAddedFlag.Store(false)
		addTrayIcon()
	}
}

var lastTrayTip atomic.Value // string; tooltip terakhir yang diminta

// updateTrayTip dipanggil utas jendela (refreshLabels): hanya
// menitip permintaan ke goroutine tray bila status berubah, tidak
// pernah memanggil Shell_NotifyIcon sendiri.
func updateTrayTip() {
	tip := trayTip()
	if prev, _ := lastTrayTip.Load().(string); prev == tip {
		return
	}
	lastTrayTip.Store(tip)
	requestTraySync()
}

// removeTrayIcon hanya boleh dipanggil goroutine tray.
func removeTrayIcon() {
	if !trayIsAdded() {
		return
	}
	d := trayData(0)
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	trayAddedFlag.Store(false)
}

func showTrayBalloon() {
	if !trayIsAdded() {
		if !addTrayIcon() {
			return
		}
	}
	d := trayData(nifInfo)
	copyUTF16(d.InfoTitle[:], appTitle)
	copyUTF16(d.Info[:], "Masih jalan di sini (dekat jam). Klik ikonnya untuk membuka, klik kanan lalu Hentikan untuk berhenti.")
	d.InfoFlags = niifInfo
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

// showMainWindow menampilkan jendela dan mengangkatnya ke depan.
// SW_RESTORE saja tidak cukup untuk jendela yang disembunyikan dengan
// SW_HIDE (bukan diminimalkan), dan SetForegroundWindow dari proses
// latar sering ditolak Windows; urutan di bawah ini yang terbukti
// mengangkat jendela tray ke depan.
func showMainWindow() {
	procShowWindow.Call(hwndMain, swShow)
	if iconic, _, _ := procIsIconic.Call(hwndMain); iconic != 0 {
		procShowWindow.Call(hwndMain, swRestore)
	}
	const (
		hwndTopMost   = ^uintptr(0) // HWND_TOPMOST = -1
		hwndNoTopMost = ^uintptr(1) // HWND_NOTOPMOST = -2
		swpNoSize     = 0x0001
		swpNoMove     = 0x0002
		swpShowWindow = 0x0040
	)
	procSetWindowPos.Call(hwndMain, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	procSetWindowPos.Call(hwndMain, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	procBringWindowToTop.Call(hwndMain)
	procSetForegroundWindow.Call(hwndMain)
	refreshLabels()
}

// requestShowMainWindow meminta utas jendela menampilkan jendela.
// Aman dipanggil dari utas HTTP (endpoint /show, /focus ke jendela
// sendiri) karena hanya mem-posting pesan.
func requestShowMainWindow() {
	procPostMessageW.Call(hwndMain, wmShowRequest, 0, 0)
}

func mainWindowVisible() bool {
	vis, _, _ := procIsWindowVisible.Call(hwndMain)
	return vis != 0
}

// toggleMainWindow: klik kiri ikon tray membuka jendela bila sembunyi,
// menyembunyikannya lagi bila tampil.
func toggleMainWindow() {
	if mainWindowVisible() {
		hideToTray()
	} else {
		showMainWindow()
	}
}

// hideToTray menyembunyikan jendela; agen dan server tetap jalan.
// Pendaftaran ikon dititipkan ke goroutine tray (utas jendela tidak
// boleh menunggu Explorer). Bila ikon gagal didaftarkan berulang
// kali, goroutine tray melapor lewat wmTrayFailed dan jendela
// ditampilkan lagi + sebabnya — agen tidak pernah terdampar tanpa
// jalan kembali (selain itu /show dan klik shortcut juga membuka).
func hideToTray() {
	requestTraySync()
	procShowWindow.Call(hwndMain, swHide)
	if !trayBalloonShown {
		trayBalloonShown = true
		enqueueTrayJob(trayJobBalloon)
	}
}

// stopAgent berhenti sungguhan. Pencabutan ikon dikerjakan
// goroutine tray; utas jendela tidak menunggunya lebih dari
// sebentar — bila Explorer macet, jendela tetap ditutup dan
// Explorer membersihkan ikon sisa sendiri.
func stopAgent() {
	go func() {
		requestTrayDelete()
		deadline := time.Now().Add(1 * time.Second)
		for trayIsAdded() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		procPostMessageW.Call(hwndMain, wmStopNow, 0, 0)
	}()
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
	case 0x0202: // WM_LBUTTONUP: klik kiri membuka/menyembunyikan
		toggleMainWindow()
	case 0x0205, 0x007B: // WM_RBUTTONUP, WM_CONTEXTMENU
		showTrayMenu()
	}
}
