package httpapi

import (
	"fmt"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// RenderQRSVG generates a crisp, scalable SVG QR code with a quiet zone.
func RenderQRSVG(content string) (string, error) {
	qr, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return "", fmt.Errorf("generate qr matrix: %w", err)
	}
	qr.DisableBorder = false
	bitmap := qr.Bitmap()
	size := len(bitmap)

	var path strings.Builder
	path.Grow(size * size * 8)
	for y, row := range bitmap {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}

	svg := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR Code"><rect width="%d" height="%d" fill="#ffffff"/><path d="%s" fill="#09090b"/></svg>`,
		size, size, size, size, path.String(),
	)
	return svg, nil
}
