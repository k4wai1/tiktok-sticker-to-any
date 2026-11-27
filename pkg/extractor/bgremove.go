package extractor

import (
	"image"
)

// FloodRemover removes a uniform border-connected background with a BFS.
// All buffers are reused so one sticker frame costs O(pixels) memory, never
// O(frames).
type FloodRemover struct {
	w, h  int
	queue []int32
	seen  []uint32
	gen   uint32
}

func NewFloodRemover(w, h int) *FloodRemover {
	return &FloodRemover{
		w: w, h: h,
		queue: make([]int32, w*h),
		seen:  make([]uint32, w*h),
	}
}

// Apply zeroes the alpha of pixels connected to the crop border whose colour
// is almost exactly seed: max(|dR|,|dG|,|dB|) <= tol. tol is PER CHANNEL (5 for
// PNG, 8 for lossy video), never the old 18-25 Euclidean budget. A short BFS
// cannot leak into dark areas that belong to the artwork. It returns the
// removed fraction. A 1 px feather softens the silhouette.
func (fr *FloodRemover) Apply(img *image.RGBA, seed Color, tol int) float64 {
	w, h := fr.w, fr.h
	if w < 2 || h < 2 {
		return 0
	}
	if perimeterMatch(img, seed, tol) < 0.10 {
		return 0
	}
	fr.gen++
	gen := fr.gen
	head, tail := 0, 0

	push := func(i int) {
		if fr.seen[i] != gen {
			fr.seen[i] = gen
			fr.queue[tail] = int32(i)
			tail++
		}
	}
	match := func(i int) bool {
		p := i * 4
		c := Color{img.Pix[p], img.Pix[p+1], img.Pix[p+2]}
		return channelDist(c, seed) <= tol
	}

	for x := 0; x < w; x++ {
		if match(x) {
			push(x)
		}
		y := (h - 1) * w
		if match(y + x) {
			push(y + x)
		}
	}
	for y := 0; y < h; y++ {
		if match(y * w) {
			push(y * w)
		}
		if match(y*w + w - 1) {
			push(y*w + w - 1)
		}
	}

	for head < tail {
		i := int(fr.queue[head])
		head++
		x, y := i%w, i/w
		if x > 0 && fr.seen[i-1] != gen && match(i-1) {
			push(i - 1)
		}
		if x < w-1 && fr.seen[i+1] != gen && match(i+1) {
			push(i + 1)
		}
		if y > 0 && fr.seen[i-w] != gen && match(i-w) {
			push(i - w)
		}
		if y < h-1 && fr.seen[i+w] != gen && match(i+w) {
			push(i + w)
		}
	}

	// Feather: opaque pixels touching a removed pixel become semi-transparent.
	for i := 0; i < tail; i++ {
		p := int(fr.queue[i])
		x, y := p%w, p/w
		img.Pix[p*4+3] = 0
		neighbors := [4]int{}
		n := 0
		if x > 0 {
			neighbors[n] = p - 1
			n++
		}
		if x < w-1 {
			neighbors[n] = p + 1
			n++
		}
		if y > 0 {
			neighbors[n] = p - w
			n++
		}
		if y < h-1 {
			neighbors[n] = p + w
			n++
		}
		for _, nb := range neighbors[:n] {
			if fr.seen[nb] != gen && img.Pix[nb*4+3] > 180 {
				img.Pix[nb*4+3] = 180
			}
		}
	}
	return float64(tail) / float64(w*h)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// channelDist is the Chebyshev distance used by the strict flood-fill.
func channelDist(a, b Color) int {
	d := absInt(int(a.R) - int(b.R))
	if v := absInt(int(a.G) - int(b.G)); v > d {
		d = v
	}
	if v := absInt(int(a.B) - int(b.B)); v > d {
		d = v
	}
	return d
}

// perimeterMatch measures how much of the outer 1 px ring really is the
// sampled modal colour. Solid stickers have no removable border; running the
// flood-fill there would only waste time and risk eating their own dark areas.
func perimeterMatch(img *image.RGBA, seed Color, tol int) float64 {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	perimeter := 2*w + 2*h - 4
	hits := 0
	hit := func(p int) {
		if channelDist(Color{img.Pix[p], img.Pix[p+1], img.Pix[p+2]}, seed) <= tol {
			hits++
		}
	}
	for x := 0; x < w; x++ {
		hit(x * 4)
		hit(((h-1)*w + x) * 4)
	}
	for y := 1; y < h-1; y++ {
		hit(y * w * 4)
		hit((y*w + w - 1) * 4)
	}
	return float64(hits) / float64(perimeter)
}

// RemoveBackground is the one-shot helper used for still images.
func RemoveBackground(img *image.RGBA, seed Color, tol int) float64 {
	return NewFloodRemover(img.Bounds().Dx(), img.Bounds().Dy()).Apply(img, seed, tol)
}

// DecideBG maps the --bg flag plus the measured removal to an action.
// auto keeps opaque rectangles, removes dark-mode silhouettes and keeps both
// light-mode versions when a background was actually removed.
func DecideBG(mode string, dark bool, removed float64) string {
	switch mode {
	case "remove", "both", "keep":
		return mode
	default:
		if removed < 0.02 {
			return "keep"
		}
		if dark {
			return "remove"
		}
		return "both"
	}
}

// Composite flattens an RGBA frame over an opaque background (used for mp4,
// which cannot carry an alpha channel).
func Composite(img *image.RGBA, bg Color) {
	for i := 0; i < len(img.Pix); i += 4 {
		a := int(img.Pix[i+3])
		if a == 255 {
			continue
		}
		inv := 255 - a
		img.Pix[i] = uint8((int(img.Pix[i])*a + int(bg.R)*inv) / 255)
		img.Pix[i+1] = uint8((int(img.Pix[i+1])*a + int(bg.G)*inv) / 255)
		img.Pix[i+2] = uint8((int(img.Pix[i+2])*a + int(bg.B)*inv) / 255)
		img.Pix[i+3] = 255
	}
}
