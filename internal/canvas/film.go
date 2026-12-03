package canvas

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
)

// stripColumns is how many frames sit side by side before a strip wraps.
const stripColumns = 8

// Strip lays frames out left to right on one canvas, a black line between them, so a
// model can compare poses in a single picture.
func Strip(frames []*Canvas) *Canvas {
	w, h := frames[0].W, frames[0].H
	cols := min(len(frames), stripColumns)
	rows := (len(frames) + cols - 1) / cols
	out := NewCanvas(cols*(w+1)-1, rows*(h+1)-1)
	for i := range out.Cells {
		x, y := i%out.W, i/out.W
		if x%(w+1) == w || y%(h+1) == h {
			out.Cells[i] = 1
		}
	}
	for i, f := range frames {
		ox, oy := i%cols*(w+1), i/cols*(h+1)
		for y := 0; y < h; y++ {
			copy(out.Cells[(oy+y)*out.W+ox:], f.Cells[y*w:(y+1)*w])
		}
	}
	return out
}

// StripScale lets a strip run wider than a single canvas, or six frames come back too small to judge a foot.
func StripScale(strip *Canvas) int {
	return min(8, max(2, 1536/max(strip.W, strip.H)))
}

func gifPalette(pal []RGB) color.Palette {
	out := make(color.Palette, len(pal))
	out[0] = color.NRGBA{}
	for i := 1; i < len(pal); i++ {
		out[i] = color.NRGBA{pal[i].R, pal[i].G, pal[i].B, 255}
	}
	return out
}

// paletted draws c at px pixels per cell with the cell values as palette indexes.
func paletted(c *Canvas, pal color.Palette, px int) *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, c.W*px, c.H*px), pal)
	for y := 0; y < c.H; y++ {
		row := img.Pix[y*px*img.Stride : y*px*img.Stride+img.Stride]
		for x := 0; x < c.W; x++ {
			for dx := 0; dx < px; dx++ {
				row[x*px+dx] = c.At(x, y)
			}
		}
		for dy := 1; dy < px; dy++ {
			copy(img.Pix[(y*px+dy)*img.Stride:], row)
		}
	}
	return img
}

// RenderGIF is a looping animation with empty pixels transparent.
func RenderGIF(frames []*Canvas, pal []RGB, px, fps int) ([]byte, error) {
	colors := gifPalette(pal)
	// GIF counts delays in hundredths of a second, and players treat under 2 as slow.
	delay := max(2, (100+fps/2)/max(fps, 1))
	out := &gif.GIF{}
	for _, c := range frames {
		out.Image = append(out.Image, paletted(c, colors, px))
		out.Delay = append(out.Delay, delay)
		// Without this a transparent pixel would show the frame before it.
		out.Disposal = append(out.Disposal, gif.DisposalBackground)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderSheet is a sprite sheet: the frames in one row, empty pixels transparent.
func RenderSheet(frames []*Canvas, pal []RGB, px int) []byte {
	w, h := frames[0].W, frames[0].H
	sheet := NewCanvas(w*len(frames), h)
	for i, f := range frames {
		for y := 0; y < h; y++ {
			copy(sheet.Cells[y*sheet.W+i*w:], f.Cells[y*w:(y+1)*w])
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, paletted(sheet, gifPalette(pal), px))
	return buf.Bytes()
}
