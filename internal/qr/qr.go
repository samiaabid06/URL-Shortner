// Package qr renders QR codes as PNG images.
package qr

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	MinSize     = 256
	MaxSize     = 2048
	DefaultSize = 1024
)

// PNG encodes content as a black-on-white QR code of size×size pixels,
// including the quiet zone that scanners need around it.
//
// Modules are drawn at a whole number of pixels and centred. The library's own
// renderer stretches them unevenly, which makes dense codes hard to scan.
func PNG(content string, size int) ([]byte, error) {
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	modules := code.Bitmap() // includes a quiet zone of four modules
	size = max(size, len(modules))
	scale := size / len(modules)
	margin := (size - scale*len(modules)) / 2

	img := image.NewPaletted(image.Rect(0, 0, size, size), color.Palette{color.White, color.Black})
	for y, row := range modules {
		for x, dark := range row {
			if dark {
				at := image.Pt(margin+x*scale, margin+y*scale)
				draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(scale, scale))}, image.Black, image.Point{}, draw.Src)
			}
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, img)
	return out.Bytes(), err
}
