//go:build windows

// Mouse Remote Betty v4.8 — agen mouse/keyboard/screenshot lewat Tailscale.
// Satu file .exe, tanpa instalasi. Protokol HTTP port 8765 dengan token
// unik per komputer; sejak v4.5 token hanya lewat header
// Authorization: Bearer (tidak lagi ?token= di URL), ada rate limit
// per IP, timeout server, dan validasi parameter ketat (400 bila salah).
// Bedanya dari v3:
// jendela ramah, token tidak ditampilkan (tombol salin), autostart
// menyala secara bawaan, dan ikon tray: tutup jendela = sembunyi,
// berhenti hanya lewat tombol/menu tray "Hentikan" (seperti Tailscale).
// Tidak ada kemampuan menghapus berkas apa pun.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const port = 8765

// Versi yang ditampilkan ke pemilik (judul jendela, status, tray, /ping)
// supaya jelas terlihat bila .exe sudah diperbarui.
const appVersion = "4.8"
const appTitle = "Mouse Remote Betty v" + appVersion

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procSetCursorPos     = user32.NewProc("SetCursorPos")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procMouseEvent       = user32.NewProc("mouse_event")
	procSendInput        = user32.NewProc("SendInput")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procEnumWindows      = user32.NewProc("EnumWindows")
	// InternalGetWindowText membaca teks jendela TANPA mengirim
	// WM_GETTEXT ke utas pemiliknya. GetWindowTextW mengirim pesan
	// sinkron: satu aplikasi yang macet (atau jendela agen sendiri
	// saat utas UI sibuk) cukup untuk menggantung /windows dan
	// instansi kedua (cacat uji v4.7 2026-12-31).
	procInternalGetWindowText = user32.NewProc("InternalGetWindowText")
	procShowWindowAsync       = user32.NewProc("ShowWindowAsync")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procGetWindowThreadProcID = user32.NewProc("GetWindowThreadProcessId")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procShowWindow            = user32.NewProc("ShowWindow")
	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procGetMessageW           = user32.NewProc("GetMessageW")
	procTranslateMessage      = user32.NewProc("TranslateMessage")
	procDispatchMessageW      = user32.NewProc("DispatchMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procSetWindowTextW        = user32.NewProc("SetWindowTextW")
	// SendMessageW hanya dipakai ke kontrol milik utas UI sendiri
	// (WM_SETFONT, BM_GETCHECK, BM_SETCHECK) dari utas UI — tidak
	// pernah dari handler HTTP, jadi tidak bisa deadlock lintas utas.
	procSendMessageW       = user32.NewProc("SendMessageW")
	procMessageBoxW        = user32.NewProc("MessageBoxW")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procSetTimer           = user32.NewProc("SetTimer")
	procOpenClipboard      = user32.NewProc("OpenClipboard")
	procEmptyClipboard     = user32.NewProc("EmptyClipboard")
	procSetClipboardData   = user32.NewProc("SetClipboardData")
	procCloseClipboard     = user32.NewProc("CloseClipboard")
	procSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procGdiFlush               = gdi32.NewProc("GdiFlush")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procGetStockObject         = gdi32.NewProc("GetStockObject")

	procCreateMutexW               = kernel32.NewProc("CreateMutexW")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")

	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type keybdInput struct {
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
}

type input struct {
	Type uint32
	_    uint32
	KI   keybdInput
	_    [8]byte // samakan ukuran union INPUT (40 byte di amd64)
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// ---- keadaan global ----
var (
	tokenMu    sync.RWMutex
	token      string
	tokenPath  string
	listenIP   string
	serverErr  string
	tokenErr   string // token gagal disimpan: server tidak boleh jalan
	reqCount   atomic.Int64
	lastReq    atomic.Int64 // unix detik, 0 = belum pernah
	httpServer *http.Server
)

func currentToken() string {
	tokenMu.RLock()
	defer tokenMu.RUnlock()
	return token
}

func setToken(t string) {
	tokenMu.Lock()
	token = t
	tokenMu.Unlock()
}

// ---- token: pakai token v3 yang sudah ada bila ada, supaya pasangan lama tetap jalan ----
func tokenFilePath() string {
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		return filepath.Join(la, "MouseRemoteBetty", "token.txt")
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "token.txt")
}

// tokenSource menjelaskan dari mana token berasal (tanpa menampilkan tokennya),
// ditampilkan di jendela supaya pemilik bisa memastikan token lama v3 terpakai.
var tokenSource string

func readTokenFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	// v3 menulis ASCII, tapi berkas bisa saja tersimpan ulang sebagai
	// UTF-16LE (Notepad/PowerShell) atau ber-BOM. Buang BOM dan byte NUL,
	// lalu ambil kata pertama yang cukup panjang sebagai token.
	s := string(b)
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.TrimPrefix(s, "\ufeff")
	for _, field := range strings.Fields(s) {
		if len(field) >= 16 {
			return field
		}
	}
	return ""
}

func newToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func saveToken(t string) error {
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		return err
	}
	return os.WriteFile(tokenPath, []byte(t), 0o600)
}

// loadOrCreateToken memuat token lama atau membuat baru. Bila token baru
// gagal disimpan, tokenErr diisi dan startServer menolak jalan — agen
// tidak boleh hidup dengan token yang hanya ada di memori lalu berubah
// diam-diam sesudah restart (temuan review Copilot 2026-12-31).
func loadOrCreateToken() {
	tokenPath = tokenFilePath()
	// Cari token lama v3 di semua tempat yang mungkin SEBELUM membuat baru.
	// v3 permanen (Pasang_Permanen.bat): %LOCALAPPDATA%\MouseRemoteBetty\token.txt
	// v3 dari folder zip: token.txt di samping MouseRemoteBetty.ps1,
	// yang bisa berarti di samping .exe ini atau di subfolder MouseRemoteBetty.
	candidates := []struct{ path, label string }{
		{tokenPath, "token lama v3 (folder MouseRemoteBetty)"},
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			struct{ path, label string }{filepath.Join(dir, "token.txt"), "token lama di samping .exe"},
			struct{ path, label string }{filepath.Join(dir, "MouseRemoteBetty", "token.txt"), "token lama di subfolder MouseRemoteBetty"},
		)
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		candidates = append(candidates,
			struct{ path, label string }{filepath.Join(ad, "MouseRemoteBetty", "token.txt"), "token lama v3 (AppData Roaming)"})
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			struct{ path, label string }{filepath.Join(home, "MouseRemoteBetty", "token.txt"), "token lama v3 (folder pengguna)"})
	}
	for _, c := range candidates {
		if t := readTokenFile(c.path); t != "" {
			setToken(t)
			tokenSource = c.label
			if c.path != tokenPath {
				// Salin ke tempat tetap, berkas lama tidak disentuh.
				// Bila salinan gagal, pakai berkas lama itu sendiri
				// sebagai tempat tetap (tokennya sudah tersimpan di
				// sana, jadi pasangan tetap aman).
				if err := saveToken(t); err != nil {
					tokenPath = c.path
				}
			}
			return
		}
	}
	// Tidak ada token lama yang terbaca. JANGAN menimpa berkas token yang
	// sudah ada tapi tidak terbaca — itu bisa menghancurkan pasangan lama.
	// Token baru disimpan terpisah bila berkas lama ada.
	t := newToken()
	setToken(t)
	if _, err := os.Stat(tokenPath); err == nil {
		tokenPath = filepath.Join(filepath.Dir(tokenPath), "token-v4.txt")
		tokenSource = "token BARU (berkas token lama ada tapi tidak terbaca, tidak ditimpa)"
	} else {
		tokenSource = "token BARU (tidak ada token lama ditemukan)"
	}
	if err := saveToken(t); err != nil {
		tokenErr = fmt.Sprintf("Token gagal disimpan ke %s (%v). Agen tidak dijalankan supaya token tidak berubah diam-diam sesudah restart. Periksa izin folder itu, lalu jalankan lagi.", tokenPath, err)
		setToken("")
	}
}

// ---- IP Tailscale (100.64.0.0/10) ----
func tailscaleIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip != nil && ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127 {
				return ip.String()
			}
		}
	}
	return ""
}

// ---- mouse & keyboard ----
func setCursor(x, y int) {
	procSetCursorPos.Call(uintptr(x), uintptr(y))
}

func cursorPos() (int, int) {
	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

func mouseEvent(flags uint32, data int32) {
	procMouseEvent.Call(uintptr(flags), 0, 0, uintptr(uint32(data)), 0)
}

const (
	mouseLeftDown  = 0x0002
	mouseLeftUp    = 0x0004
	mouseRightDown = 0x0008
	mouseRightUp   = 0x0010
	mouseWheel     = 0x0800
)

func sendKeyEvents(events []keyEvent) {
	if len(events) == 0 {
		return
	}
	inputs := make([]input, 0, len(events)*2)
	for _, ev := range events {
		if ev.VK != 0 {
			var flags uint32
			if ev.Up {
				flags = 0x0002 // KEYEVENTF_KEYUP
			}
			inputs = append(inputs, input{Type: 1, KI: keybdInput{VK: ev.VK, Flags: flags}})
		} else {
			for _, u := range utf16.Encode([]rune{ev.Rune}) {
				flags := uint32(0x0004) // KEYEVENTF_UNICODE
				if ev.Up {
					flags |= 0x0002
				}
				inputs = append(inputs, input{Type: 1, KI: keybdInput{Scan: u, Flags: flags}})
			}
		}
	}
	procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), uintptr(unsafe.Sizeof(inputs[0])))
}

func screenSize() (int, int) {
	w, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
	h, _, _ := procGetSystemMetrics.Call(1) // SM_CYSCREEN
	return int(w), int(h)
}

var shotMu sync.Mutex

func screenshotPNG() ([]byte, error) {
	shotMu.Lock()
	defer shotMu.Unlock()
	w, h := screenSize()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("ukuran layar tidak valid: %dx%d", w, h)
	}
	screenDC, _, e := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC gagal: %v", e)
	}
	defer procReleaseDC.Call(0, screenDC)
	memDC, _, e := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC gagal: %v", e)
	}
	defer procDeleteDC.Call(memDC)

	// Jalur utama: DIB section. Pikselnya tinggal di memori yang
	// penunjuknya kita pegang, jadi sesudah BitBlt kita membaca
	// langsung dari sana — tidak perlu GetDIBits sama sekali.
	// (GetDIBits terbukti gagal di PC pemilik 2026-12-31: balas 0
	// baris dengan last-error 0, "The operation completed
	// successfully", meski BITMAPINFO sudah benar dan bitmap sudah
	// dilepas dari DC. DIB section menghindari jalur rapuh itu.)
	bi := bitmapInfo{Header: bitmapInfoHeader{
		Size:        40, // sizeof(BITMAPINFOHEADER)
		Width:       int32(w),
		Height:      -int32(h), // negatif = top-down, baris atas dulu
		Planes:      1,
		BitCount:    32,
		Compression: 0, // BI_RGB
		SizeImage:   uint32(w * h * 4),
	}}
	var bits unsafe.Pointer
	bmp, _, e := procCreateDIBSection.Call(memDC,
		uintptr(unsafe.Pointer(&bi)), 0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp != 0 && bits != nil {
		defer procDeleteObject.Call(bmp)
		old, _, e := procSelectObject.Call(memDC, bmp)
		if old == 0 || old == ^uintptr(0) { // NULL atau HGDI_ERROR
			return nil, fmt.Errorf("SelectObject DIB section gagal: %v", e)
		}
		// SRCCOPY | CAPTUREBLT supaya jendela berlapis ikut tertangkap.
		r, _, e := procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, 0, 0, 0x00CC0020|0x40000000)
		if r == 0 {
			procSelectObject.Call(memDC, old)
			return nil, fmt.Errorf("BitBlt %dx%d gagal: %v", w, h, e)
		}
		procGdiFlush.Call() // pastikan BitBlt selesai sebelum membaca bits
		procSelectObject.Call(memDC, old)
		// Salin keluar dari memori DIB sebelum DeleteObject di defer.
		buf := make([]byte, w*h*4)
		copy(buf, unsafe.Slice((*byte)(bits), w*h*4))
		return bgraToPNG(buf, w, h, true)
	}
	dibErr := e
	if bmp != 0 {
		procDeleteObject.Call(bmp)
	}

	// Cadangan: bitmap kompatibel + GetDIBits bottom-up (tinggi
	// positif). Sebagian driver menolak tinggi negatif pada
	// GetDIBits, jadi jalur cadangan ini sengaja memakai bentuk
	// klasiknya dan barisnya dibalik saat konversi.
	bmp2, _, e := procCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if bmp2 == 0 {
		return nil, fmt.Errorf("CreateDIBSection gagal (%v) dan CreateCompatibleBitmap %dx%d gagal: %v", dibErr, w, h, e)
	}
	defer procDeleteObject.Call(bmp2)
	old, _, e := procSelectObject.Call(memDC, bmp2)
	if old == 0 || old == ^uintptr(0) {
		return nil, fmt.Errorf("SelectObject bitmap gagal: %v", e)
	}
	r, _, e := procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, 0, 0, 0x00CC0020|0x40000000)
	if r == 0 {
		procSelectObject.Call(memDC, old)
		return nil, fmt.Errorf("BitBlt %dx%d gagal: %v", w, h, e)
	}
	procGdiFlush.Call()
	// GetDIBits menolak bitmap yang masih terpilih di sebuah DC.
	procSelectObject.Call(memDC, old)
	bi2 := bitmapInfo{Header: bitmapInfoHeader{
		Size: 40, Width: int32(w), Height: int32(h), // positif = bottom-up
		Planes: 1, BitCount: 32, Compression: 0, SizeImage: uint32(w * h * 4),
	}}
	buf := make([]byte, w*h*4)
	r, _, e = procGetDIBits.Call(memDC, bmp2, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi2)), 0)
	if r == 0 {
		return nil, fmt.Errorf("CreateDIBSection gagal (%v); GetDIBits %dx%d juga gagal: %v", dibErr, w, h, e)
	}
	if int(r) != h {
		return nil, fmt.Errorf("GetDIBits hanya membaca %d dari %d baris", r, h)
	}
	return bgraToPNG(buf, w, h, false)
}

// ---- daftar jendela ----
type windowInfo struct {
	PID   uint32
	Name  string
	Title string
	Hwnd  uintptr
}

var enumResult []windowInfo

var enumCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	// Jendela sendiri SELALU ikut terdaftar, termasuk saat sembunyi di
	// tray. Menyaringnya membuat /windows dan /focus buta terhadap
	// jendela agen sendiri (cacat uji 2026-12-31: /focus NOTFOUND
	// padahal agen hidup).
	if vis == 0 && hwnd != hwndMain {
		return 1
	}
	buf := make([]uint16, 512)
	n, _, _ := procInternalGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return 1
	}
	title := syscall.UTF16ToString(buf[:n])
	var pid uint32
	procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	enumResult = append(enumResult, windowInfo{PID: pid, Name: processName(pid), Title: title, Hwnd: hwnd})
	return 1
})

func processName(pid uint32) string {
	h, _, _ := procOpenProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return ""
	}
	name := filepath.Base(syscall.UTF16ToString(buf[:size]))
	return strings.TrimSuffix(name, filepath.Ext(name))
}

var enumMu sync.Mutex

func listWindows() []windowInfo {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumResult = nil
	procEnumWindows.Call(enumCallback, 0)
	out := make([]windowInfo, len(enumResult))
	copy(out, enumResult)
	return out
}

// ---- server HTTP ----
// v4.5: token hanya header Authorization: Bearer, rate limit per IP
// (umum 50/detik, /shot lebih ketat 5/detik), validasi parameter
// ketat (salah = 400, bukan nol diam-diam).
var (
	generalLimiter = newRateLimiter(50, 50)
	shotLimiter    = newRateLimiter(5, 5)
)

func writeText(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(s))
}

func badParam(w http.ResponseWriter, err error) {
	w.WriteHeader(http.StatusBadRequest)
	writeText(w, "ERROR parameter: "+err.Error())
}

func handler(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !generalLimiter.allow(ip) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		writeText(w, "ERROR terlalu banyak permintaan, coba lagi sebentar")
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	if q.Has("token") {
		// Token di URL tercatat di log; sejak v4.5 ditolak tegas supaya
		// klien lama ketahuan dan pindah ke header.
		w.WriteHeader(http.StatusBadRequest)
		writeText(w, "ERROR token harus lewat header Authorization: Bearer, bukan ?token= di URL")
		return
	}
	if !authorized(r, currentToken()) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path == "/shot" && !shotLimiter.allow(ip) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		writeText(w, "ERROR screenshot terlalu sering, coba lagi sebentar")
		return
	}
	reqCount.Add(1)
	lastReq.Store(time.Now().Unix())
	sw, sh := screenSize()
	switch r.URL.Path {
	case "/ping":
		asal := "lama"
		if strings.Contains(tokenSource, "BARU") {
			asal = "baru"
		}
		tray := "tidak"
		if trayIsAdded() {
			tray = "ada"
		}
		jendela := "sembunyi"
		if mainWindowVisible() {
			jendela = "tampil"
		}
		writeText(w, fmt.Sprintf("OK screen=%dx%d token=%s tray=%s window=%s version=%s", sw, sh, asal, tray, jendela, appVersion))
	case "/shot":
		data, err := screenshotPNG()
		if err != nil {
			// Sertakan sebabnya di badan balasan supaya bisa didiagnosis
			// dari sisi Betty, bukan 500 kosong.
			w.WriteHeader(http.StatusInternalServerError)
			writeText(w, "ERROR shot: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	case "/move", "/click", "/rclick", "/dclick":
		x, y, err := coordParams(q, "x", "y", sw, sh)
		if err != nil {
			badParam(w, err)
			return
		}
		setCursor(x, y)
		time.Sleep(120 * time.Millisecond)
		switch r.URL.Path {
		case "/click":
			mouseEvent(mouseLeftDown, 0)
			mouseEvent(mouseLeftUp, 0)
		case "/dclick":
			mouseEvent(mouseLeftDown, 0)
			mouseEvent(mouseLeftUp, 0)
			time.Sleep(120 * time.Millisecond)
			mouseEvent(mouseLeftDown, 0)
			mouseEvent(mouseLeftUp, 0)
		case "/rclick":
			mouseEvent(mouseRightDown, 0)
			mouseEvent(mouseRightUp, 0)
		}
		cx, cy := cursorPos()
		writeText(w, fmt.Sprintf("OK x=%d y=%d", cx, cy))
	case "/drag":
		x1, y1, err := coordParams(q, "x1", "y1", sw, sh)
		if err != nil {
			badParam(w, err)
			return
		}
		x2, y2, err := coordParams(q, "x2", "y2", sw, sh)
		if err != nil {
			badParam(w, err)
			return
		}
		setCursor(x1, y1)
		time.Sleep(150 * time.Millisecond)
		mouseEvent(mouseLeftDown, 0)
		for i := 1; i <= 10; i++ {
			setCursor(x1+(x2-x1)*i/10, y1+(y2-y1)*i/10)
			time.Sleep(40 * time.Millisecond)
		}
		mouseEvent(mouseLeftUp, 0)
		writeText(w, "OK drag")
	case "/scroll":
		x, y, err := coordParams(q, "x", "y", sw, sh)
		if err != nil {
			badParam(w, err)
			return
		}
		n, err := intParam(q, "n", -maxScrollN, maxScrollN)
		if err != nil {
			badParam(w, err)
			return
		}
		setCursor(x, y)
		time.Sleep(100 * time.Millisecond)
		mouseEvent(mouseWheel, int32(n*120))
		writeText(w, "OK scroll")
	case "/type":
		text, err := textParam(q, "text", maxTextRunes)
		if err != nil {
			badParam(w, err)
			return
		}
		sendKeyEvents(parseSendKeys(text))
		writeText(w, "OK")
	case "/key":
		keys, err := textParam(q, "keys", maxKeysRunes)
		if err != nil {
			badParam(w, err)
			return
		}
		sendKeyEvents(parseSendKeys(keys))
		writeText(w, "OK")
	case "/pos":
		x, y := cursorPos()
		writeText(w, fmt.Sprintf("OK x=%d y=%d", x, y))
	case "/show":
		// Pemulihan jarak jauh: paksa jendela agen tampil, apa pun
		// keadaan ikon tray. Permintaan diteruskan ke utas jendela.
		requestShowMainWindow()
		writeText(w, "OK show "+appTitle)
	case "/windows":
		var lines []string
		for _, wi := range listWindows() {
			judul := wi.Title
			if wi.Hwnd == hwndMain && !mainWindowVisible() {
				judul += " [sembunyi di tray]"
			}
			lines = append(lines, fmt.Sprintf("%d\t%s\t%s", wi.PID, wi.Name, judul))
		}
		writeText(w, strings.Join(lines, "\n"))
	case "/focus":
		rawTitle, err := textParam(q, "title", maxTitleRunes)
		if err != nil {
			badParam(w, err)
			return
		}
		title := strings.ToLower(strings.TrimSpace(rawTitle))
		if title == "" {
			badParam(w, fmt.Errorf("parameter title wajib diisi"))
			return
		}
		for _, wi := range listWindows() {
			if titleMatches(title, wi.Title) {
				if wi.Hwnd == hwndMain {
					// Jendela sendiri: tampilkan lewat utas jendela
					// supaya terangkat ke depan walau sembunyi di tray.
					requestShowMainWindow()
				} else {
					// ShowWindowAsync: ShowWindow biasa mengirim pesan
					// sinkron ke utas jendela tujuan; jendela yang
					// macet akan menggantung handler HTTP ini.
					procShowWindowAsync.Call(wi.Hwnd, 9) // SW_RESTORE
					procSetForegroundWindow.Call(wi.Hwnd)
				}
				writeText(w, "OK focus "+wi.Title)
				return
			}
		}
		writeText(w, "NOTFOUND")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func startServer() {
	if tokenErr != "" {
		serverErr = tokenErr
		return
	}
	listenIP = tailscaleIP()
	if listenIP == "" {
		serverErr = "IP Tailscale tidak ketemu. Nyalakan Tailscale dulu, lalu klik Coba Lagi."
		return
	}
	addr := fmt.Sprintf("%s:%d", listenIP, port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		serverErr = fmt.Sprintf("Gagal membuka %s. Mungkin Mouse Remote versi lama masih jalan — tutup dulu, lalu klik Coba Lagi.", addr)
		return
	}
	serverErr = ""
	httpServer = &http.Server{
		Handler:           http.HandlerFunc(handler),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // screenshot PNG besar
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() { _ = httpServer.Serve(ln) }()
}

// ---- autostart lewat registry HKCU Run ----
const (
	hkeyCurrentUser = 0x80000001
	keyAllAccess    = 0x0003 // KEY_QUERY_VALUE | KEY_SET_VALUE, secukupnya
	regSZ           = 1
)

func autostartEnabled() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	var key uintptr
	sub, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Run`)
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(sub)), 0, keyAllAccess, uintptr(unsafe.Pointer(&key)))
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(key)
	name, _ := syscall.UTF16PtrFromString("MouseRemoteBetty")
	buf := make([]uint16, 1024)
	size := uint32(len(buf) * 2)
	r, _, _ = procRegQueryValueExW.Call(key, uintptr(unsafe.Pointer(name)), 0, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return false
	}
	val := syscall.UTF16ToString(buf)
	return strings.Contains(strings.ToLower(val), strings.ToLower(exe))
}

func setAutostart(on bool) {
	var key uintptr
	sub, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Run`)
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(sub)), 0, keyAllAccess, uintptr(unsafe.Pointer(&key)))
	if r != 0 {
		return
	}
	defer procRegCloseKey.Call(key)
	name, _ := syscall.UTF16PtrFromString("MouseRemoteBetty")
	if !on {
		procRegDeleteValueW.Call(key, uintptr(unsafe.Pointer(name)))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// --background: saat login agen langsung jalan diam-diam di tray,
	// seperti Tailscale, tanpa jendela muncul.
	val, _ := syscall.UTF16FromString(`"` + exe + `" --background`)
	procRegSetValueExW.Call(key, uintptr(unsafe.Pointer(name)), 0, regSZ,
		uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
}

// autostartMarker menandai bahwa autostart sudah pernah diatur (oleh
// bawaan pertama jalan atau oleh pemilik lewat checkbox). Tanpa penanda
// ini, pilihan pemilik mematikan autostart akan ditimpa lagi tiap jalan.
func autostartMarkerPath() string {
	return filepath.Join(filepath.Dir(tokenPath), "autostart-diatur.txt")
}

func markAutostartConfigured() {
	_ = os.MkdirAll(filepath.Dir(tokenPath), 0o700)
	_ = os.WriteFile(autostartMarkerPath(), []byte("sudah diatur\n"), 0o600)
}

// ensureDefaultAutostart: pasang sekali, sesudah itu selalu jalan sendiri
// tiap Windows login, termasuk sesudah PC mati lalu dinyalakan lagi.
// Hanya pada jalan pertama; sesudah itu checkbox pemilik yang berkuasa.
func ensureDefaultAutostart() {
	if _, err := os.Stat(autostartMarkerPath()); err == nil {
		// Sudah pernah diatur. Bila autostart menyala tapi .exe pindah
		// tempat, perbarui alamatnya supaya tetap jalan.
		if !autostartEnabled() && autostartValueExists() {
			setAutostart(true)
		}
		return
	}
	setAutostart(true)
	if autostartEnabled() {
		markAutostartConfigured()
	}
}

// autostartValueExists: ada nilai MouseRemoteBetty di Run (alamat apa pun)?
func autostartValueExists() bool {
	var key uintptr
	sub, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Run`)
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(sub)), 0, keyAllAccess, uintptr(unsafe.Pointer(&key)))
	if r != 0 {
		return false
	}
	defer procRegCloseKey.Call(key)
	name, _ := syscall.UTF16PtrFromString("MouseRemoteBetty")
	buf := make([]uint16, 1024)
	size := uint32(len(buf) * 2)
	r, _, _ = procRegQueryValueExW.Call(key, uintptr(unsafe.Pointer(name)), 0, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	return r == 0
}

// ---- clipboard ----
func copyToClipboard(text string) {
	if r, _, _ := procOpenClipboard.Call(hwndMain); r == 0 {
		return
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	u16, _ := syscall.UTF16FromString(text)
	h, _, _ := procGlobalAlloc.Call(0x0002, uintptr(len(u16)*2)) // GMEM_MOVEABLE
	if h == 0 {
		return
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return
	}
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)*2))
	procGlobalUnlock.Call(h)
	procSetClipboardData.Call(13, h) // CF_UNICODETEXT
}

// ---- jendela ----
const (
	idStatus    = 101
	idAddress   = 102
	idActivity  = 103
	idAutostart = 104
	idCopy      = 105
	idNewToken  = 106
	idRetry     = 107
	idNote      = 108
	idStop      = 109
	idShortcut  = 110
)

var (
	hwndMain     uintptr
	hwndStatus   uintptr
	hwndAddress  uintptr
	hwndActivity uintptr
	hwndRetry    uintptr
)

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func createControl(class, text string, style uint32, x, y, w, h int, id uintptr) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(utf16Ptr(class))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		hwndMain, id, 0, 0)
	font, _, _ := procGetStockObject.Call(17)    // DEFAULT_GUI_FONT
	procSendMessageW.Call(hwnd, 0x0030, font, 1) // WM_SETFONT
	return hwnd
}

func setText(hwnd uintptr, s string) {
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(s))))
}

func refreshLabels() {
	if serverErr != "" {
		setText(hwndStatus, "● Belum jalan (v"+appVersion+")")
		setText(hwndAddress, serverErr)
	} else {
		setText(hwndStatus, "● Jalan — siap diperintah Betty (v"+appVersion+")")
		setText(hwndAddress, fmt.Sprintf("Alamat: http://%s:%d/  (hanya lewat Tailscale)\r\nMemakai %s.", listenIP, port, tokenSource))
	}
	updateTrayTip()
	last := lastReq.Load()
	if last == 0 {
		setText(hwndActivity, "Aktivitas terakhir: belum ada perintah masuk")
	} else {
		setText(hwndActivity, fmt.Sprintf("Aktivitas terakhir: %s  •  total %d perintah",
			time.Unix(last, 0).Format("15:04:05"), reqCount.Load()))
	}
}

func messageBox(text, title string, flags uint32) uintptr {
	r, _, _ := procMessageBoxW.Call(hwndMain,
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr(title))), uintptr(flags))
	return r
}

// Hasil pembuatan shortcut dari goroutine COM, diambil utas jendela
// saat pesan wmShortcutDone tiba.
var (
	shortcutResultMu  sync.Mutex
	shortcutResultLnk string
	shortcutResultErr error
)

func storeShortcutResult(lnk string, err error) {
	shortcutResultMu.Lock()
	shortcutResultLnk, shortcutResultErr = lnk, err
	shortcutResultMu.Unlock()
}

func takeShortcutResult() (string, error) {
	shortcutResultMu.Lock()
	defer shortcutResultMu.Unlock()
	return shortcutResultLnk, shortcutResultErr
}

var windowProc = syscall.NewCallback(func(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if message == wmTrayCallback {
		handleTrayEvent(lParam)
		return 0
	}
	if message == wmShowRequest ||
		(wmShowRegistered != 0 && message == wmShowRegistered) {
		// /show, /focus ke jendela sendiri, atau instansi kedua
		// (klik shortcut) meminta jendela ditampilkan.
		showMainWindow()
		return 0
	}
	if wmTaskbarCreated != 0 && message == wmTaskbarCreated {
		// Explorer restart, ikon lama hilang. Pendaftaran ulang
		// dikerjakan goroutine tray, bukan utas jendela ini.
		requestTraySync()
		return 0
	}
	if message == wmTrayFailed {
		// Ikon tray gagal didaftarkan berulang kali (dilaporkan
		// goroutine tray). Bila jendela sembunyi, tampilkan +
		// sebabnya sekali, jangan diam.
		if !trayErrorShown && !mainWindowVisible() {
			trayErrorShown = true
			showMainWindow()
			messageBox("Ikon tray gagal didaftarkan berulang kali ("+trayLastError()+"). "+
				"Jendela ditampilkan supaya agen tetap bisa dibuka dan dihentikan.",
				appTitle, 0x30) // MB_ICONWARNING
		}
		return 0
	}
	if message == wmShortcutDone {
		lnk, err := takeShortcutResult()
		switch {
		case err != nil && lnk == "":
			messageBox("Shortcut gagal dibuat: "+err.Error(), appTitle, 0x10) // MB_ICONERROR
		case err != nil:
			messageBox("Shortcut sudah dibuat di Desktop:\r\n"+lnk+
				"\r\n\r\nTapi shortcut versi lama gagal dihapus: "+err.Error(), appTitle, 0x30)
		default:
			messageBox("Shortcut sudah dibuat di Desktop:\r\n"+lnk, appTitle, 0x40)
		}
		return 0
	}
	if message == wmStopNow {
		procDestroyWindow.Call(hwndMain)
		return 0
	}
	switch message {
	case 0x0010: // WM_CLOSE: tombol X hanya menyembunyikan ke tray
		// TIDAK PERNAH menghancurkan jendela di sini, apa pun keadaan
		// ikon tray. (Bug uji 2026-12-31: X membunuh aplikasi karena
		// trayAdded false — Shell_NotifyIcon bisa gagal sekali, mis.
		// Explorer belum siap saat login — lalu jatuh ke DestroyWindow.)
		// Berhenti sungguhan hanya lewat menu tray "Hentikan"
		// (stopAgent). Jalan kembali bila ikon tray belum ada:
		// ikon dicoba lagi tiap detik (WM_TIMER), dan membuka .exe
		// lagi menampilkan jendela salinan yang sembunyi ini.
		hideToTray()
		return 0
	case 0x0113: // WM_TIMER (tiap detik)
		// HANYA menyegarkan label. Pemeriksaan/pendaftaran ikon tray
		// TIDAK di sini: Shell_NotifyIcon adalah IPC sinkron ke
		// Explorer, dan menjalankannya di utas jendela membuat
		// jendela "Not responding" begitu Explorer sibuk/macet
		// (cacat v4.7). Itu tugas goroutine tray (trayWorker).
		refreshLabels()
		return 0
	case 0x0111: // WM_COMMAND
		switch wParam & 0xFFFF {
		case idCopy:
			copyToClipboard(currentToken())
			messageBox("Token sudah disalin. Tempelkan hanya ke Betty / AI agent yang kamu percaya, jangan dibagikan ke orang lain.",
				appTitle, 0x40) // MB_ICONINFORMATION
		case idNewToken:
			// MB_YESNO | MB_ICONWARNING, IDYES = 6
			if messageBox("Buat token baru? Token lama langsung tidak bisa dipakai lagi, Betty harus diberi token yang baru.",
				appTitle, 0x24) == 6 {
				t := newToken()
				if err := saveToken(t); err != nil {
					messageBox("Token baru GAGAL disimpan, token lama tetap berlaku: "+err.Error(),
						appTitle, 0x10) // MB_ICONERROR
				} else {
					setToken(t)
					tokenErr = ""
					messageBox("Token baru dibuat. Klik Salin Token untuk menyalinnya.",
						appTitle, 0x40)
				}
			}
		case idShortcut:
			// COM IShellLink di goroutine sendiri supaya utas
			// jendela tidak pernah menunggu shell; hasil kembali
			// lewat pesan wmShortcutDone.
			go func() {
				lnk, err := createDesktopShortcut()
				storeShortcutResult(lnk, err)
				procPostMessageW.Call(hwndMain, wmShortcutDone, 0, 0)
			}()
		case idStop:
			// MB_YESNO | MB_ICONWARNING, IDYES = 6. Berhenti sungguhan,
			// sama seperti menu tray Hentikan (stopAgent).
			if messageBox("Hentikan Mouse Remote Betty? Betty tidak bisa lagi menggerakkan mouse atau melihat layar sampai aplikasi ini dijalankan lagi.",
				appTitle, 0x24) == 6 {
				stopAgent()
			}
		case idRetry:
			if httpServer == nil {
				startServer()
				refreshLabels()
			}
		case idAutostart:
			// BM_GETCHECK = 0x00F0, BST_CHECKED = 1
			r, _, _ := procSendMessageW.Call(lParam, 0x00F0, 0, 0)
			setAutostart(r == 1)
			markAutostartConfigured() // pilihan pemilik, jangan ditimpa bawaan
		}
		return 0
	case 0x0002: // WM_DESTROY
		requestTrayDelete() // goroutine tray yang mencabut ikonnya
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
})

func main() {
	// Jendela dan message loop harus tetap di satu utas OS yang
	// sama; tanpa ini goroutine utama bisa berpindah utas di antara
	// panggilan Win32 dan pesan jendela jadi tidak konsisten.
	runtime.LockOSThread()
	if unsafe.Sizeof(input{}) != 40 {
		panic("ukuran struct INPUT salah")
	}
	procSetProcessDPIAware.Call()

	// Pesan terdaftar untuk meminta instansi pertama menampilkan
	// jendelanya; didaftarkan sebelum mutex supaya kedua instansi
	// memegang nomor pesan yang sama.
	if r, _, _ := procRegisterWindowMessage.Call(
		uintptr(unsafe.Pointer(utf16Ptr("MouseRemoteBettyShowWindow")))); r != 0 {
		wmShowRegistered = uint32(r)
	}

	// Satu salinan saja.
	name, _ := syscall.UTF16PtrFromString("MouseRemoteBettyV4")
	_, _, err := procCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(name)))
	if err != nil && err.(syscall.Errno) == 183 { // ERROR_ALREADY_EXISTS
		// Salinan lain sudah jalan (mungkin versi lama sembunyi di
		// tray — bug uji 2026-12-31: v4.5 diklik tidak menampilkan
		// apa-apa karena v4.4 masih hidup memegang mutex yang sama,
		// lalu v4.5 keluar diam-diam). TIDAK PERNAH keluar diam:
		// tampilkan jendela salinan itu DAN kotak pesan yang
		// menjelaskan versi mana yang masih jalan.
		// Siarkan permintaan tampil: instansi pertama yang
		// menampilkan jendelanya sendiri (ShowWindow dari proses
		// lain sering tidak mengangkatnya ke depan).
		if wmShowRegistered != 0 {
			const hwndBroadcast = 0xFFFF
			procPostMessageW.Call(hwndBroadcast, uintptr(wmShowRegistered), 0, 0)
		}
		existing, _, _ := procFindWindowW.Call(
			uintptr(unsafe.Pointer(utf16Ptr("MouseRemoteBettyWindow"))), 0)
		if existing != 0 {
			buf := make([]uint16, 256)
			procInternalGetWindowText.Call(existing,
				uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			oldTitle := syscall.UTF16ToString(buf)
			procShowWindowAsync.Call(existing, swShow)
			procShowWindowAsync.Call(existing, swRestore)
			procSetForegroundWindow.Call(existing)
			if oldTitle != "" && oldTitle != appTitle {
				messageBox("Yang masih jalan adalah versi lama: "+oldTitle+".\r\n\r\n"+
					appTitle+" belum bisa jalan selama versi lama itu hidup.\r\n"+
					"Klik tombol Hentikan pada jendela versi lama itu (sudah saya tampilkan), "+
					"lalu jalankan "+appTitle+" lagi.",
					appTitle, 0x30) // MB_ICONWARNING
			} else {
				// Versi sama: jendela yang muncul adalah umpan
				// baliknya, tanpa kotak pesan yang mengganggu.
			}
		} else {
			messageBox(appTitle+" sepertinya sudah jalan tapi jendelanya tidak ketemu. "+
				"Lihat ikonnya di pojok kanan bawah dekat jam, klik kanan lalu Hentikan, "+
				"kemudian jalankan lagi.",
				appTitle, 0x30)
		}
		return
	}

	loadOrCreateToken()
	ensureDefaultAutostart()
	ensureDesktopShortcutFirstRun()
	startServer()

	background := false
	for _, arg := range os.Args[1:] {
		if arg == "--background" || arg == "--tray" {
			background = true
		}
	}

	className := utf16Ptr("MouseRemoteBettyWindow")
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	hInst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{
		Style:      0x0003, // CS_HREDRAW | CS_VREDRAW
		WndProc:    windowProc,
		Instance:   hInst,
		Icon:       appIcon(32), // ikon Bengkel C dari resource .exe
		IconSm:     appIcon(16),
		Cursor:     cursor,
		Background: 16, // COLOR_WINDOW + 1
		ClassName:  className,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		messageBox("Gagal mendaftarkan jendela ("+e.Error()+"). Agen tidak dijalankan.",
			appTitle, 0x10) // MB_ICONERROR
		return
	}

	const (
		wsOverlappedWindow = 0x00CF0000
		wsChild            = 0x40000000
		wsVisible          = 0x10000000
		wsTabStop          = 0x00010000
		bsAutoCheckbox     = 0x00000003
		ssLeft             = 0x00000000
	)
	hwndMain, _, _ = procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr(appTitle))),
		wsOverlappedWindow&^0x00010000&^0x00040000, // tanpa maximize, ukuran tetap
		0x80000000, 0x80000000, 480, 451, // CW_USEDEFAULT
		0, 0, 0, 0)
	if hwndMain == 0 {
		messageBox("Gagal membuat jendela utama. Agen tidak dijalankan. "+
			"Coba jalankan lagi; bila tetap gagal, kabari Betty.",
			appTitle, 0x10) // MB_ICONERROR
		return
	}

	hwndStatus = createControl("STATIC", "", wsChild|wsVisible|ssLeft, 16, 14, 440, 22, idStatus)
	hwndAddress = createControl("STATIC", "", wsChild|wsVisible|ssLeft, 16, 42, 440, 36, idAddress)
	hwndActivity = createControl("STATIC", "", wsChild|wsVisible|ssLeft, 16, 82, 440, 22, idActivity)

	chk := createControl("BUTTON", "Jalan sendiri saat Windows login",
		wsChild|wsVisible|wsTabStop|bsAutoCheckbox, 16, 116, 320, 24, idAutostart)
	if autostartEnabled() {
		procSendMessageW.Call(chk, 0x00F1, 1, 0) // BM_SETCHECK, BST_CHECKED
	}

	createControl("BUTTON", "Salin Token", wsChild|wsVisible|wsTabStop, 16, 152, 130, 34, idCopy)
	createControl("BUTTON", "Token Baru", wsChild|wsVisible|wsTabStop, 158, 152, 130, 34, idNewToken)
	hwndRetry = createControl("BUTTON", "Coba Lagi", wsChild|wsVisible|wsTabStop, 300, 152, 130, 34, idRetry)
	createControl("BUTTON", "Hentikan", wsChild|wsVisible|wsTabStop, 16, 194, 414, 38, idStop)
	createControl("BUTTON", "Buat Shortcut di Desktop", wsChild|wsVisible|wsTabStop, 16, 240, 414, 34, idShortcut)

	createControl("STATIC",
		"Token tidak ditampilkan di sini. Berikan alamat + token hanya ke Betty.\r\n"+
			"Betty bisa menggerakkan mouse, mengetik, dan melihat layar lewat Tailscale.\r\n"+
			"Menutup jendela hanya menyembunyikannya ke tray (dekat jam),\r\n"+
			"agen tetap jalan. Berhenti sungguhan: tombol Hentikan di atas,\r\n"+
			"atau klik kanan ikon tray, Hentikan.",
		wsChild|wsVisible|ssLeft, 16, 286, 440, 88, idNote)

	if r, _, _ := procRegisterWindowMessage.Call(
		uintptr(unsafe.Pointer(utf16Ptr("TaskbarCreated")))); r != 0 {
		wmTaskbarCreated = uint32(r)
	}
	// Ikon tray diurus goroutine khusus sejak awal; utas jendela
	// tidak pernah memanggil Shell_NotifyIcon langsung.
	startTrayWorker()
	refreshLabels()
	if !background && serverErr != "" {
		messageBox("Agen belum jalan:\r\n\r\n"+serverErr, appTitle, 0x30)
	}
	procSetTimer.Call(hwndMain, 1, 1000, 0)
	if !background {
		procShowWindow.Call(hwndMain, swShow)
	}

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
