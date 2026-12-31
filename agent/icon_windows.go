//go:build windows

// Ikon Bengkel C komputer (logo lingkaran hijau huruf K) tertanam di
// resource .exe (bengkel-c.ico -> rsrc_windows_amd64.syso, RT_GROUP_ICON
// ID 1). Ikon yang sama dipakai jendela, tray, dan shortcut Desktop
// (shortcut menunjuk ikon .exe). Bila resource gagal dimuat, kembali ke
// ikon bawaan Windows supaya aplikasi tetap jalan.
package main

var (
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procLoadImageW       = user32.NewProc("LoadImageW")
)

const (
	imageIcon      = 1     // IMAGE_ICON
	idiApplication = 32512 // IDI_APPLICATION
	// ID resource grup ikon dari rsrc (tanpa manifest, ID pertama = 1).
	iconResourceID = 1
)

var iconCache = map[int32]uintptr{}

// appIcon memuat ikon Bengkel C dari resource .exe sendiri pada ukuran
// yang diminta (Windows memilih entri .ico terdekat). Hasil di-cache
// supaya tidak membuat HICON baru tiap pemanggilan.
func appIcon(size int32) uintptr {
	if icon, ok := iconCache[size]; ok {
		return icon
	}
	var icon uintptr
	if hInst, _, _ := procGetModuleHandleW.Call(0); hInst != 0 {
		icon, _, _ = procLoadImageW.Call(hInst, iconResourceID,
			imageIcon, uintptr(size), uintptr(size), 0)
	}
	if icon == 0 {
		icon, _, _ = procLoadIconW.Call(0, idiApplication)
	}
	iconCache[size] = icon
	return icon
}
