package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func webp(fourcc string, payload []byte) []byte {
	b := append([]byte("RIFF\x00\x00\x00\x00WEBP"+fourcc+"\x00\x00\x00\x00"), payload...)
	for len(b) < 40 {
		b = append(b, 0)
	}
	return b
}

func TestImageType(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	var pngBuf, jpgBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	// A PNG header that claims 20000x20000 pixels.
	bomb := bytes.Clone(pngBuf.Bytes())
	binary.BigEndian.PutUint32(bomb[16:], 20000)
	binary.BigEndian.PutUint32(bomb[20:], 20000)

	lossy := webp("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 0x40, 0x00, 0x20, 0x00})
	extended := webp("VP8X", []byte{0, 0, 0, 0, 63, 0, 0, 31, 0, 0})

	cases := []struct {
		name string
		data []byte
		want string
		err  error
	}{
		{"png", pngBuf.Bytes(), "image/png", nil},
		{"jpeg", jpgBuf.Bytes(), "image/jpeg", nil},
		{"webp lossy", lossy, "image/webp", nil},
		{"webp extended", extended, "image/webp", nil},
		{"webp without a frame", webp("JUNK", nil), "", ErrNotImage},
		{"text", []byte("just some text pretending to be a photo"), "", ErrNotImage},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`), "", ErrNotImage},
		{"gif", []byte("GIF89a\x01\x00\x01\x00"), "", ErrNotImage},
		{"png signature only", pngBuf.Bytes()[:12], "", ErrNotImage},
		{"empty", nil, "", ErrNotImage},
		{"too many pixels", bomb, "", ErrNotImage}, // the header checksum no longer matches
	}
	for _, c := range cases {
		got, err := ImageType(c.data)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", c.name, got, err, c.want, c.err)
		}
	}

	huge := webp("VP8X", []byte{0, 0, 0, 0, 0xff, 0x3f, 0, 0xff, 0x3f, 0})
	if _, err := ImageType(huge); !errors.Is(err, ErrImageTooLarge) {
		t.Errorf("huge webp: got %v, want ErrImageTooLarge", err)
	}
}
