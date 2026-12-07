package brand

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrInvalidHexColor is returned when a color is not in #RRGGBB form.
var ErrInvalidHexColor = errors.New("invalid hex color: want #RRGGBB")

// MinTextContrast is the WCAG 2.x AA minimum contrast ratio for normal-size text.
const MinTextContrast = 4.5

// MinFillContrast is the contrast ratio a fill that only orders things, such as a step of
// the severity ramp, keeps against the surfaces it sits on: enough to tell it from them,
// while the words beside it say what it means.
const MinFillContrast = 2.0

// Palette holds the semantic color tokens for one theme. Every value is an sRGB hex
// color in #RRGGBB form.
//
// Accent is both the brand color and the semantic "needs you" signal. Success, Warning,
// Caution, and Danger form an ordered status scale (green, yellow, orange, red) for
// anything that runs down, such as the API budget. Text, Muted, Accent, Info, Success,
// Warning, Caution, and Danger are text-bearing tokens and must meet MinTextContrast
// against Background and Surface.
//
// SeverityCritical, SeverityHigh, SeverityMedium, and SeverityLow are the severity ramp:
// fills that order a security alert's severities, in a severity bar and a tile's swatch,
// never text. They are one hue, Danger's, stepping in lightness, the worst the strongest
// (the darkest in the light theme, the brightest in the dark), each at least
// MinFillContrast against Background and Surface. Words always say the severity; the ramp
// only orders it, where the status scale's warning and caution would sit too close side by
// side.
type Palette struct {
	Background string // app window background
	Surface    string // cards, rows, panels
	Raised     string // popovers, menus, hovered rows
	Border     string // hairlines and dividers
	Text       string // primary text
	Muted      string // secondary text and metadata
	Accent     string // brand + "needs you"
	Info       string // neutral emphasis
	Success    string // passing checks, merged
	Warning    string // pending, attention soon
	Caution    string // running low, act soon
	Danger     string // failing checks, critical alerts

	SeverityCritical string // the severity ramp's worst step
	SeverityHigh     string
	SeverityMedium   string
	SeverityLow      string // the severity ramp's mildest step
}

// SeverityRamp returns the severity ramp's steps, the worst first.
func (p Palette) SeverityRamp() [4]string {
	return [4]string{p.SeverityCritical, p.SeverityHigh, p.SeverityMedium, p.SeverityLow}
}

// TextTokens returns the text-bearing tokens keyed by name, for contrast validation and
// for generating theme files.
func (p Palette) TextTokens() map[string]string {
	return map[string]string{
		"Text":    p.Text,
		"Muted":   p.Muted,
		"Accent":  p.Accent,
		"Info":    p.Info,
		"Success": p.Success,
		"Warning": p.Warning,
		"Caution": p.Caution,
		"Danger":  p.Danger,
	}
}

// Dark is the default theme: slate ink with a rufous accent.
//
//nolint:gochecknoglobals // immutable design tokens, read-only by convention
var Dark = Palette{
	Background: "#0F1218",
	Surface:    "#161A22",
	Raised:     "#1D222C",
	Border:     "#2A303C",
	Text:       "#E6E8EC",
	Muted:      "#9AA3B2",
	Accent:     "#E8743B",
	Info:       "#8FA4C4",
	Success:    "#3DBE8B",
	Warning:    "#E9B44C",
	Caution:    "#F28C38",
	Danger:     "#F05D5E",

	SeverityCritical: "#FD736D",
	SeverityHigh:     "#D15C56",
	SeverityMedium:   "#A64C47",
	SeverityLow:      "#7C423E",
}

// Light is the "field paper" theme: warm paper with a deeper rufous accent.
//
//nolint:gochecknoglobals // immutable design tokens, read-only by convention
var Light = Palette{
	Background: "#F7F5F2",
	Surface:    "#FFFFFF",
	Raised:     "#EFECE7",
	Border:     "#DDD8D0",
	Text:       "#1A1E26",
	Muted:      "#5B6472",
	Accent:     "#B04A1E",
	Info:       "#4A6285",
	Success:    "#17784F",
	Warning:    "#9A6200",
	Caution:    "#B54C00",
	Danger:     "#C42B2B",

	SeverityCritical: "#B51F1F",
	SeverityHigh:     "#CD4C44",
	SeverityMedium:   "#DA7369",
	SeverityLow:      "#DF9991",
}

// ContrastRatio returns the WCAG 2.x contrast ratio between two #RRGGBB colors.
// The result is in the range [1, 21] and does not depend on argument order.
func ContrastRatio(a, b string) (float64, error) {
	la, err := relativeLuminance(a)
	if err != nil {
		return 0, err
	}

	lb, err := relativeLuminance(b)
	if err != nil {
		return 0, err
	}

	hi, lo := math.Max(la, lb), math.Min(la, lb)

	return (hi + 0.05) / (lo + 0.05), nil
}

// RGB returns the red, green, and blue channels of a #RRGGBB color.
func RGB(hex string) (red, green, blue uint8, err error) {
	v, err := parseHex(hex)
	if err != nil {
		return 0, 0, 0, err
	}

	return uint8(v >> 16), uint8(v >> 8), uint8(v), nil //nolint:gosec // each channel is masked to 8 bits by the conversion
}

// parseHex returns a #RRGGBB color as a 24-bit value.
func parseHex(hex string) (uint64, error) {
	if len(hex) != 7 || !strings.HasPrefix(hex, "#") {
		return 0, fmt.Errorf("%w: %q", ErrInvalidHexColor, hex)
	}

	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrInvalidHexColor, hex)
	}

	return v, nil
}

// relativeLuminance returns the WCAG relative luminance of a #RRGGBB color.
func relativeLuminance(hex string) (float64, error) {
	v, err := parseHex(hex)
	if err != nil {
		return 0, err
	}

	channel := func(shift uint) float64 {
		c := float64((v>>shift)&0xFF) / 255
		if c <= 0.03928 {
			return c / 12.92
		}

		return math.Pow((c+0.055)/1.055, 2.4)
	}

	return 0.2126*channel(16) + 0.7152*channel(8) + 0.0722*channel(0), nil
}
