package overlay

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
)

// Icon draws zzz's icon: the guild skill's orange diamond on a dark one.
// The cmd/preview command writes it as the app's icon files; the tray takes it through ICO.
func Icon(px int) *image.RGBA {
	c := newCanvas(px, px, float64(px)/32)
	h := px / 2
	c.diamond(h, h, h-1, panelColor)
	c.diamond(h, h, h*7/10, skillColor)
	return c.img
}

// ICO wraps a PNG of the icon in an .ico file, which the tray wants. Windows has read PNG icons since Vista.
func ICO(px int) []byte {
	var p bytes.Buffer
	png.Encode(&p, Icon(px))
	var b bytes.Buffer
	dim := byte(px)
	if px >= 256 {
		dim = 0 // 0 means 256 in an icon directory
	}
	// The icon directory: type 1 (an icon, not a cursor), one image.
	binary.Write(&b, binary.LittleEndian, struct {
		Reserved, Type, Count uint16
	}{0, 1, 1})
	// Its one entry: no palette, 1 plane, 32 bits a pixel, and the PNG right after the 6-byte header and this 16-byte
	// entry.
	binary.Write(&b, binary.LittleEndian, struct {
		W, H, Colors, Reserved byte
		Planes, Bits           uint16
		Size, Offset           uint32
	}{dim, dim, 0, 0, 1, 32, uint32(p.Len()), 6 + 16})
	b.Write(p.Bytes())
	return b.Bytes()
}
