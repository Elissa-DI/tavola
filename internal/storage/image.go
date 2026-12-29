package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg" // registers the decoders DecodeConfig uses
	_ "image/png"
	"net/http"
)

// maxPixels rejects images that are small on disk but explode in memory when a
// phone tries to show them.
const maxPixels = 60_000_000

var (
	// ErrNotImage signals bytes that are not a readable JPEG, PNG or WebP image.
	ErrNotImage = errors.New("the file is not a JPEG, PNG or WebP image")
	// ErrImageTooLarge signals dimensions beyond what clients can display.
	ErrImageTooLarge = errors.New("the image has too many pixels, use one up to 60 megapixels")
)

// ImageType decides an image's type from its bytes alone. The file name and the
// type the client claims are never consulted.
func ImageType(data []byte) (string, error) {
	kind := http.DetectContentType(data)
	var w, h int
	switch kind {
	case "image/jpeg", "image/png":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return "", ErrNotImage
		}
		w, h = cfg.Width, cfg.Height
	case "image/webp":
		w, h = webpSize(data)
	default:
		return "", ErrNotImage
	}
	if w <= 0 || h <= 0 {
		return "", ErrNotImage
	}
	if int64(w)*int64(h) > maxPixels {
		return "", ErrImageTooLarge
	}
	return kind, nil
}

// webpSize reads the dimensions from a WebP header (lossy, lossless or
// extended). It returns zeros for anything malformed.
func webpSize(d []byte) (int, int) {
	if len(d) < 30 || string(d[:4]) != "RIFF" || string(d[8:12]) != "WEBP" {
		return 0, 0
	}
	switch string(d[12:16]) {
	case "VP8 ":
		if d[23] != 0x9d || d[24] != 0x01 || d[25] != 0x2a {
			return 0, 0
		}
		return int(binary.LittleEndian.Uint16(d[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(d[28:]) & 0x3fff)
	case "VP8L":
		if d[20] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(d[21:])
		return int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1
	case "VP8X":
		u24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
		return u24(d[24:]) + 1, u24(d[27:]) + 1
	}
	return 0, 0
}
