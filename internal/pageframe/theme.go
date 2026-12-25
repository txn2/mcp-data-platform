package pageframe

import (
	"strings"
)

// Color is one color of the portal in both themes, written as ui/src/theme.css
// writes it: hue, saturation and lightness, the form hsl() takes.
type Color struct {
	Name, Light, Dark string
}

// colors are the colors these pages use, under the portal's own names.
// TestColorsMatchThePortal fails when one differs from ui/src/theme.css.
var colors = []Color{
	{"background", "210.0 20.0% 96.1%", "217.5 16.0% 9.8%"},
	{"foreground", "215.0 18.8% 12.5%", "213.3 20.0% 91.2%"},
	{"soft-foreground", "213.3 14.3% 24.7%", "213.8 15.4% 79.6%"},
	{"muted-foreground", "211.4 10.8% 38.2%", "212.7 13.1% 67.1%"},
	{"card", "0.0 0.0% 100.0%", "216.0 15.6% 12.5%"},
	{"card-foreground", "215.0 18.8% 12.5%", "213.3 20.0% 91.2%"},
	{"muted", "210.0 22.2% 92.9%", "213.8 16.0% 19.6%"},
	{"accent", "210.0 21.4% 94.5%", "213.8 17.4% 18.0%"},
	{"selected", "189.5 48.7% 92.4%", "191.7 43.9% 16.1%"},
	{"border", "212.7 16.4% 86.9%", "214.7 15.4% 24.1%"},
	{"input", "211.3 9.7% 53.5%", "212.5 9.5% 50.6%"},
	{"ring", "189.9 86.4% 28.8%", "188.1 56.5% 51.4%"},
	{"primary", "189.9 86.4% 28.8%", "188.1 56.5% 51.4%"},
	{"primary-foreground", "0.0 0.0% 100.0%", "214.3 17.9% 7.6%"},
	{"link", "188.0 87.6% 25.3%", "187.6 61.8% 65.1%"},
	{"destructive", "3.2 71.3% 41.0%", "5.4 100.0% 78.2%"},
	{"warn", "39.0 100.0% 26.3%", "40.9 71.8% 59.6%"},
	{"error-surface", "6.3 82.6% 95.5%", "3.9 34.8% 17.5%"},
	{"ok", "152.5 67.6% 27.8%", "152.5 50.4% 53.3%"},
	{"warn-surface", "41.8 89.2% 92.7%", "41.8 45.2% 14.3%"},
}

// The portal's typefaces. Nothing here loads a font: a reader who does not
// have the first one gets their system's.
const (
	fontSans = `"IBM Plex Sans Variable", system-ui, -apple-system, sans-serif`
	fontMono = `"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace`
)

// Colors returns the colors, for a page or an email that cannot use ThemeCSS.
func Colors() []Color { return append([]Color(nil), colors...) }

// ThemeCSS declares the colors and typefaces as custom properties of the
// document. The reader's system chooses the theme; data-theme on the root
// element, "light" or "dark", overrules it.
func ThemeCSS() string {
	light, dark := declarations(false), declarations(true)
	return ":root{--font-sans:" + fontSans + ";--font-mono:" + fontMono + ";" + light + "}\n" +
		"@media (prefers-color-scheme: dark){:root:not([data-theme=\"light\"]){" + dark + "}}\n" +
		":root[data-theme=\"dark\"]{" + dark + "}\n"
}

func declarations(dark bool) string {
	var b strings.Builder
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	_, _ = b.WriteString("color-scheme:" + scheme)
	for _, c := range colors {
		value := c.Light
		if dark {
			value = c.Dark
		}
		_, _ = b.WriteString(";--" + c.Name + ":" + value)
	}
	return b.String()
}
