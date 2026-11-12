package application

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

type futsugaTheme struct {
	mode string
}

func (t futsugaTheme) variant(system fyne.ThemeVariant) fyne.ThemeVariant {
	switch t.mode {
	case "light":
		return theme.VariantLight
	case "dark":
		return theme.VariantDark
	default:
		return system
	}
}

func (t futsugaTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	v := t.variant(variant)
	switch name {
	case theme.ColorNamePrimary:
		return color.NRGBA{R: 79, G: 96, B: 238, A: 255}
	case theme.ColorNameFocus:
		return color.NRGBA{R: 124, G: 77, B: 255, A: 110}
	case theme.ColorNameSelection:
		return color.NRGBA{R: 53, G: 120, B: 246, A: 90}
	case theme.ColorNameBackground:
		if v == theme.VariantDark {
			return color.NRGBA{R: 17, G: 18, B: 22, A: 255}
		}
		return color.NRGBA{R: 247, G: 248, B: 250, A: 255}
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground:
		if v == theme.VariantDark {
			return color.NRGBA{R: 26, G: 28, B: 33, A: 255}
		}
		return color.White
	case theme.ColorNameSeparator:
		if v == theme.VariantDark {
			return color.NRGBA{R: 48, G: 52, B: 60, A: 255}
		}
		return color.NRGBA{R: 222, G: 226, B: 233, A: 255}
	default:
		return theme.DefaultTheme().Color(name, v)
	}
}

func (t futsugaTheme) Font(style fyne.TextStyle) fyne.Resource {
	return theme.DefaultTheme().Font(style)
}

func (t futsugaTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return theme.DefaultTheme().Icon(name)
}

func (t futsugaTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameInputRadius:
		return 8
	case theme.SizeNamePadding:
		return 8
	default:
		return theme.DefaultTheme().Size(name)
	}
}
