package devtools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/mrz1836/nilbox/internal/github"
)

// The pictures of a build from source's sample mode: each login or address gets one of
// its own, a five-by-five pattern mirrored down its middle in a color its name picks, on a
// light ground, as GitHub draws an account's default picture. They are drawn here, so the
// cards and the sheets show faces without asking the avatar host for any.
const (
	// pictureSize is the picture's side, in pixels: more than the 40 a card asks for
	// (github.LoginAvatarSize), and a few hundred bytes as a PNG.
	pictureSize = 64

	// pictureCells is how many cells a side of the pattern holds, and pictureCell each
	// cell's side, in pixels; picturePad is the ground around the pattern.
	pictureCells = 5
	pictureCell  = 10
	picturePad   = (pictureSize - pictureCells*pictureCell) / 2
)

// SamplePictures draws the profile pictures of sample mode (avatars.Fetcher): a picture of
// its own for each login and each address, the same each time, whatever it names.
type SamplePictures struct{}

// FetchLoginAvatar draws the picture of the account with login, ignoring case, as GitHub
// matches logins, unless ctx is done.
func (SamplePictures) FetchLoginAvatar(ctx context.Context, login string) (*github.Avatar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return samplePicture(strings.ToLower(login))
}

// FetchAvatar draws the picture at rawURL, as a bot's is asked for, unless ctx is done.
func (SamplePictures) FetchAvatar(ctx context.Context, rawURL string) (*github.Avatar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return samplePicture(rawURL)
}

// samplePicture is the picture of seed as a PNG: the hash of seed picks the color and
// which cells of each row's left half are filled, and the right half mirrors them.
func samplePicture(seed string) (*github.Avatar, error) {
	sum := sha256.Sum256([]byte(seed))
	colors := pictureColors()
	img := image.NewPaletted(image.Rect(0, 0, pictureSize, pictureSize),
		color.Palette{color.RGBA{R: 0xf0, G: 0xf0, B: 0xf0, A: 0xff}, colors[int(sum[0])%len(colors)]})

	half := (pictureCells + 1) / 2

	for cell := range pictureCells * half {
		if sum[1+cell]&1 == 0 {
			continue
		}

		row, col := cell/half, cell%half
		fillCell(img, row, col)
		fillCell(img, row, pictureCells-1-col)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("draw the sample picture: %w", err)
	}

	return &github.Avatar{ContentType: "image/png", Data: out.Bytes()}, nil
}

// fillCell fills the pattern's cell at row and col in img with its second color.
func fillCell(img *image.Paletted, row, col int) {
	x0, y0 := picturePad+col*pictureCell, picturePad+row*pictureCell

	for y := y0; y < y0+pictureCell; y++ {
		for x := x0; x < x0+pictureCell; x++ {
			img.SetColorIndex(x, y, 1)
		}
	}
}

// pictureColors are the colors a picture's pattern may take: strong ones, which read on
// the light ground in either of the window's themes.
func pictureColors() []color.Color {
	return []color.Color{
		color.RGBA{R: 0x2d, G: 0xa4, B: 0x4e, A: 0xff},
		color.RGBA{R: 0x21, G: 0x8b, B: 0xff, A: 0xff},
		color.RGBA{R: 0xa4, G: 0x75, B: 0xf9, A: 0xff},
		color.RGBA{R: 0xe8, G: 0x5a, B: 0xad, A: 0xff},
		color.RGBA{R: 0xe1, G: 0x6f, B: 0x24, A: 0xff},
		color.RGBA{R: 0xbf, G: 0x87, B: 0x00, A: 0xff},
		color.RGBA{R: 0x1b, G: 0x7c, B: 0x83, A: 0xff},
		color.RGBA{R: 0xcf, G: 0x22, B: 0x2e, A: 0xff},
		color.RGBA{R: 0x57, G: 0x60, B: 0x6a, A: 0xff},
		color.RGBA{R: 0x09, G: 0x69, B: 0xda, A: 0xff},
	}
}
