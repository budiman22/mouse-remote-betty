package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
)

// bgraToPNG mengubah piksel BGRA 32-bit (stride = w*4, tanpa padding
// karena 32 bpp) menjadi PNG. topDown=true: baris pertama = baris atas
// layar. topDown=false (DIB bottom-up dari GetDIBits): baris dibalik.
func bgraToPNG(buf []byte, w, h int, topDown bool) ([]byte, error) {
	if len(buf) < w*h*4 {
		return nil, fmt.Errorf("buffer piksel kurang: %d byte untuk %dx%d", len(buf), w, h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srcY := y
		if !topDown {
			srcY = h - 1 - y
		}
		src := buf[srcY*w*4 : (srcY+1)*w*4]
		dst := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for i := 0; i < len(src); i += 4 {
			dst[i+0] = src[i+2] // R (dari BGRA)
			dst[i+1] = src[i+1] // G
			dst[i+2] = src[i+0] // B
			dst[i+3] = 0xFF     // alpha layar tidak bermakna, paksa opak
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
