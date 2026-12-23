package qr

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	zxing "github.com/makiuchi-d/gozxing/qrcode"
)

// Decodes the image with an independent reader, as a phone would.
func TestPNGScansBack(t *testing.T) {
	for _, content := range []string{
		"https://example.com/",
		"https://example.com/a?b=c&d=%20#frag",
		"https://example.com/" + strings.Repeat("long/", 400),
	} {
		data, err := PNG(content, DefaultSize)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != DefaultSize {
			t.Errorf("width = %d", img.Bounds().Dx())
		}
		bmp, err := gozxing.NewBinaryBitmapFromImage(img)
		if err != nil {
			t.Fatal(err)
		}
		got, err := zxing.NewQRCodeReader().Decode(bmp, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_PURE_BARCODE: true})
		if err != nil {
			t.Fatalf("decode %.40q: %v", content, err)
		}
		if got.GetText() != content {
			t.Errorf("scanned %.60q, want %.60q", got.GetText(), content)
		}
	}
}
