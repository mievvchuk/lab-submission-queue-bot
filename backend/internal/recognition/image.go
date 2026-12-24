package recognition

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Telegram інколи віддає PNG.
	"math"
)

const (
	readableSide = 2400 // За такої довшої сторони дрібний текст таблиці лишається читабельним.
	maxPixels    = 20_000_000
)

// enlarge збільшує маленьке фото. Те, що не вдалося розкодувати, лишається без змін.
func enlarge(photo []byte) []byte {
	source := decode(photo)
	if source == nil {
		return photo
	}
	longest := float64(max(source.Rect.Dx(), source.Rect.Dy()))
	if longest >= readableSide*0.8 {
		return photo
	}
	if result := encode(resize(source, min(3, readableSide/longest))); result != nil {
		return result
	}
	return photo
}

// cropHeader вирізає й збільшує верх фото з назвою таблиці.
func cropHeader(photo []byte) []byte {
	source := decode(photo)
	if source == nil {
		return nil
	}
	size := source.Rect.Size()
	header := source.SubImage(image.Rect(0, 0, size.X, max(1, size.Y*15/100))).(*image.RGBA)
	return encode(resize(header, min(3, 1600/float64(size.X))))
}

func decode(photo []byte) *image.RGBA {
	config, _, err := image.DecodeConfig(bytes.NewReader(photo))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > maxPixels/config.Height {
		return nil
	}
	source, _, err := image.Decode(bytes.NewReader(photo))
	if err != nil {
		return nil
	}
	result := image.NewRGBA(image.Rect(0, 0, config.Width, config.Height))
	draw.Draw(result, result.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(result, result.Rect, source, source.Bounds().Min, draw.Over)
	return result
}

func encode(picture image.Image) []byte {
	var result bytes.Buffer
	if err := jpeg.Encode(&result, picture, &jpeg.Options{Quality: 92}); err != nil {
		return nil
	}
	return result.Bytes()
}

// resize змінює розмір білінійно: колір кожної точки — середнє чотирьох сусідніх точок джерела.
func resize(source *image.RGBA, scale float64) *image.RGBA {
	from := source.Rect.Size()
	width, height := max(1, int(float64(from.X)*scale)), max(1, int(float64(from.Y)*scale))
	result := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom, down := neighbours(y, scale, from.Y)
		for x := range width {
			left, right, along := neighbours(x, scale, from.X)
			a, b := source.Pix[top*source.Stride+left*4:], source.Pix[top*source.Stride+right*4:]
			c, d := source.Pix[bottom*source.Stride+left*4:], source.Pix[bottom*source.Stride+right*4:]
			target := result.Pix[y*result.Stride+x*4:]
			for i := range 4 {
				upper := float64(a[i])*(1-along) + float64(b[i])*along
				lower := float64(c[i])*(1-along) + float64(d[i])*along
				target[i] = uint8(upper*(1-down) + lower*down + 0.5)
			}
		}
	}
	return result
}

// neighbours повертає дві сусідні точки джерела й вагу другої.
func neighbours(position int, scale float64, size int) (first, second int, weight float64) {
	exact := min(max((float64(position)+0.5)/scale-0.5, 0), float64(size-1))
	first = int(math.Floor(exact))
	return first, min(first+1, size-1), exact - float64(first)
}
