package brand

import (
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	black = "#000000"
	white = "#FFFFFF"
)

func TestIdentity(t *testing.T) {
	t.Parallel()

	assert.NotEmpty(t, Name)
	assert.NotEmpty(t, Tagline)
	assert.Equal(t, Slug, strings.ToLower(Name), "slug must be the lowercase name")
	assert.Regexp(t, `^[a-z][a-z0-9-]*$`, Slug)
	assert.True(t, strings.HasSuffix(BundleID, "."+Slug), "bundle ID must end with the slug")
	assert.Regexp(t, `^[a-z0-9]+(\.[a-z0-9-]+)+$`, BundleID)
	assert.True(t, strings.HasPrefix(DevName, Name+" "), "a build from source reads as the app's")
	assert.NotEqual(t, BundleID, DevBundleID, "macOS tells a build from source apart from the release")
	assert.True(t, strings.HasPrefix(DevBundleID, BundleID+"."), "under the release's own identifier")
	assert.Regexp(t, `^[a-z0-9]+(\.[a-z0-9-]+)+$`, DevBundleID)
	assert.Equal(t, Name, DataDirName)
	assert.NotEqual(t, DataDirName, RehearsalDataDirName, "a rehearsal keeps its data apart from the user's")
	assert.True(t, strings.HasPrefix(RehearsalDataDirName, DataDirName+" "), "it reads as the app's, beside it")
	assert.Equal(t, Slug+"-rehearsal", RehearsalSlug, "named as the slug names the user's")
	assert.Regexp(t, `^[a-z][a-z0-9-]*$`, RehearsalSlug)
}

func TestPalettesAreCompleteAndValid(t *testing.T) {
	t.Parallel()

	hexColor := regexp.MustCompile(`^#[0-9A-F]{6}$`)

	for name, p := range map[string]Palette{"Dark": Dark, "Light": Light} {
		v := reflect.ValueOf(p)
		for i := range v.NumField() {
			field := v.Type().Field(i).Name
			value := v.Field(i).String()
			assert.Regexpf(t, hexColor, value, "%s.%s must be uppercase #RRGGBB", name, field)
		}
	}
}

// TestPaletteTextContrast enforces WCAG AA (4.5:1) for every text-bearing token against
// both background layers it can sit on, in both themes. A palette tweak that hurts
// readability fails here instead of shipping.
func TestPaletteTextContrast(t *testing.T) {
	t.Parallel()

	for name, p := range map[string]Palette{"Dark": Dark, "Light": Light} {
		for token, fg := range p.TextTokens() {
			for layer, bg := range map[string]string{"Background": p.Background, "Surface": p.Surface} {
				ratio, err := ContrastRatio(fg, bg)
				require.NoError(t, err)
				assert.GreaterOrEqualf(t, ratio, MinTextContrast,
					"%s.%s %s on %s %s is %.2f:1", name, token, fg, layer, bg, ratio)
			}
		}
	}
}

// minRampStep is the contrast between two neighboring steps of the severity ramp, so a
// severity bar's parts stay apart side by side.
const minRampStep = 1.3

// maxRampHueDrift is how far, in degrees, a step of the severity ramp may turn from Danger's
// hue while it stays one hue to the eye.
const maxRampHueDrift = 8.0

// TestSeverityRamp holds the severity ramp to what it is for, in both themes: one hue,
// Danger's; the worst step the strongest on the theme's surface (the darkest in the light
// theme, the brightest in the dark), each a step apart from the next; and every step at
// least MinFillContrast against both background layers it can sit on.
func TestSeverityRamp(t *testing.T) {
	t.Parallel()

	for name, p := range map[string]Palette{"Dark": Dark, "Light": Light} {
		ramp := p.SeverityRamp()
		danger := hue(t, p.Danger)

		previous := ""

		for i, step := range ramp {
			for layer, bg := range map[string]string{"Background": p.Background, "Surface": p.Surface} {
				ratio, err := ContrastRatio(step, bg)
				require.NoError(t, err)
				assert.GreaterOrEqualf(t, ratio, MinFillContrast,
					"%s severity step %d %s on %s %s is %.2f:1", name, i, step, layer, bg, ratio)
			}

			assert.LessOrEqualf(t, hueDistance(hue(t, step), danger), maxRampHueDrift,
				"%s severity step %d %s turns from Danger's hue", name, i, step)

			if previous != "" {
				stronger, err := ContrastRatio(previous, p.Surface)
				require.NoError(t, err)

				weaker, err := ContrastRatio(step, p.Surface)
				require.NoError(t, err)
				assert.Greaterf(t, stronger, weaker, "%s severity step %d must be weaker than the one before it", name, i)

				apart, err := ContrastRatio(previous, step)
				require.NoError(t, err)
				assert.GreaterOrEqualf(t, apart, minRampStep, "%s severity step %d is %.2f:1 from the one before it",
					name, i, apart)
			}

			previous = step
		}
	}
}

// hue is a #RRGGBB color's hue, in degrees.
func hue(t *testing.T, hex string) float64 {
	t.Helper()

	red, green, blue, err := RGB(hex)
	require.NoError(t, err)

	r, g, b := float64(red)/255, float64(green)/255, float64(blue)/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	spread := hi - lo

	var h float64

	switch {
	case spread == 0:
		return 0
	case hi == r:
		h = math.Mod((g-b)/spread, 6)
	case hi == g:
		h = (b-r)/spread + 2
	default:
		h = (r-g)/spread + 4
	}

	return math.Mod(h*60+360, 360)
}

// hueDistance is how far apart two hues are, the short way round.
func hueDistance(a, b float64) float64 {
	d := math.Abs(a - b)

	return math.Min(d, 360-d)
}

func TestContrastRatio(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		a, b    string
		want    float64
		wantErr bool
	}{
		{name: "black on white is 21", a: black, b: white, want: 21},
		{name: "order does not matter", a: white, b: black, want: 21},
		{name: "same color is 1", a: "#777777", b: "#777777", want: 1},
		{name: "lowercase hex accepted", a: "#ffffff", b: black, want: 21},
		{name: "missing hash", a: "FFFFFF", b: black, wantErr: true},
		{name: "short form rejected", a: "#FFF", b: black, wantErr: true},
		{name: "non-hex digits", a: "#GGGGGG", b: black, wantErr: true},
		{name: "invalid second color", a: black, b: "#12345", wantErr: true},
		{name: "empty", a: "", b: black, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ContrastRatio(tt.a, tt.b)
			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalidHexColor)
				return
			}

			require.NoError(t, err)
			assert.InDelta(t, tt.want, got, 0.001)
		})
	}
}

func TestTextTokensCoversEveryTextField(t *testing.T) {
	t.Parallel()

	tokens := Dark.TextTokens()
	assert.Len(t, tokens, 8)

	for _, k := range []string{"Text", "Muted", "Accent", "Info", "Success", "Warning", "Caution", "Danger"} {
		assert.Containsf(t, tokens, k, "missing text token %s", k)
	}
}

func TestRGB(t *testing.T) {
	t.Parallel()

	tests := []struct {
		hex              string
		red, green, blue uint8
	}{
		{"#000000", 0, 0, 0},
		{"#FFFFFF", 255, 255, 255},
		{"#1a2B3c", 0x1a, 0x2b, 0x3c},
		{"#C2410C", 0xc2, 0x41, 0x0c},
	}

	for _, tt := range tests {
		t.Run(tt.hex, func(t *testing.T) {
			t.Parallel()

			r, g, b, err := RGB(tt.hex)
			require.NoError(t, err)
			assert.Equal(t, [3]uint8{tt.red, tt.green, tt.blue}, [3]uint8{r, g, b})
		})
	}

	for _, bad := range []string{"", "#FFF", "FFFFFF0", "#GGGGGG", "#+FFFFF"} {
		_, _, _, err := RGB(bad)
		require.ErrorIs(t, err, ErrInvalidHexColor, bad)
	}

	for _, p := range []Palette{Dark, Light} {
		_, _, _, err := RGB(p.Background)
		require.NoError(t, err)
	}
}
