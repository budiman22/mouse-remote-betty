package main

import (
	"bytes"
	"image/png"
	"testing"
)

// Layar 2x2 BGRA: baris atas merah, hijau; baris bawah biru, putih.
var shotBuf = []byte{
	0, 0, 255, 0, 0, 255, 0, 0, // atas: merah, hijau
	255, 0, 0, 0, 255, 255, 255, 0, // bawah: biru, putih
}

func TestBgraTopDown(t *testing.T) {
	data, err := bgraToPNG(shotBuf, 2, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := img.At(0, 0).RGBA()
	if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 || a>>8 != 255 {
		t.Fatalf("kiri-atas ingin merah opak, dapat %d,%d,%d,%d", r>>8, g>>8, b>>8, a>>8)
	}
	r, g, b, _ = img.At(1, 1).RGBA()
	if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Fatalf("kanan-bawah ingin putih, dapat %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func TestBgraBottomUp(t *testing.T) {
	// Buffer yang sama dibaca bottom-up: baris pertama buffer adalah
	// baris bawah layar, jadi kiri-atas hasil = biru.
	data, err := bgraToPNG(shotBuf, 2, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(0, 0).RGBA()
	if r>>8 != 0 || g>>8 != 0 || b>>8 != 255 {
		t.Fatalf("kiri-atas ingin biru, dapat %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func TestBgraBufferKurang(t *testing.T) {
	if _, err := bgraToPNG([]byte{1, 2, 3}, 2, 2, true); err == nil {
		t.Fatal("ingin error buffer kurang")
	}
}
