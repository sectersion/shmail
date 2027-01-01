package tui

import (
	"image/color"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

// Palette anchors (Oliver's Coolors board): Light Coral #EF767A, Baltic Blue
// #456990, Ocean Mist #49BEAA, Turquoise #49DCB1, Sunlit Clay #EEB868.
// Each role below is derived from those five: the dark-terminal values are
// tints that stay readable on dark, the light-terminal values are shades that
// hold contrast on white.
const (
	hexCoral  = "#EF767A"
	hexBaltic = "#456990"
	hexMist   = "#49BEAA"
	hexTurq   = "#49DCB1"
	hexClay   = "#EEB868"

	hexIndigo        = "#3D6188"
	hexIndigoDark    = "#8FB6D9"
	hexIndigoBrightL = "#294A69"
	hexIndigoBrightD = "#BBD5EC"
	hexSubtleIndigoL = "#52758F"
	hexSubtleIndigoD = "#5E86A8"
	hexFuchsiaL      = "#0F7463"
	hexFuchsiaD      = "#49DCB1"
	hexGreenL        = "#1F7466"
	hexGreenD        = "#49BEAA"
	hexRedL          = "#BE3C44"
	hexRedD          = "#F48A8D"
	hexWarnL         = "#8C5817"
	hexWarnD         = "#EEB868"
	hexTextLight     = "#1E2832"
	hexTextDark      = "#EAF0F4"
	hexBodyLight     = "#33414E"
	hexBodyDark      = "#C2CED8"
	hexDimLight      = "#586672"
	hexDimDark       = "#95A7B4"
	hexFaintLight    = "#596874"
	hexFaintDark     = "#738593"
	hexSelLight      = "#E4EEF0"
	hexSelDark       = "#1F3D52"
	hexBorderLight   = "#7F939E"
	hexBorderDark    = "#486B85"
	hexCodeBgLight   = "#E4EEF0"
	hexCodeBgDark    = "#1B2A35"
	hexWarnBorderL   = "#C7AE8B"
	hexWarnBorderD   = "#6B5636"
	hexLogoBgL       = "#456990"
	hexLogoBgD       = "#456990"
	hexLogoFg        = "#F5F2EA"
)

// Styles holds every lipgloss style used by the UI. All colors live here and
// adapt to the terminal background (dark by default).
type Styles struct {
	Dark bool

	Indigo       color.Color
	IndigoBright color.Color
	SubtleIndigo color.Color
	Fuchsia      color.Color
	Green        color.Color
	Red          color.Color
	TextPrimary  color.Color
	TextBody     color.Color
	TextDim      color.Color
	TextFaint    color.Color
	SelectionBg  color.Color
	Border       color.Color
	LogoBg       color.Color
	LogoFg       color.Color
	CodeBg       color.Color
	Code         lipgloss.Style
	Warn         color.Color

	Logo           lipgloss.Style
	AccountBox     lipgloss.Style
	AccountEmail   lipgloss.Style
	Dim            lipgloss.Style
	Faint          lipgloss.Style
	IndigoText     lipgloss.Style
	FuchsiaText    lipgloss.Style
	GreenText      lipgloss.Style
	RedText        lipgloss.Style
	WarnText       lipgloss.Style
	Bold           lipgloss.Style
	Body           lipgloss.Style
	ListHeader     lipgloss.Style
	Row            lipgloss.Style
	RowSelected    lipgloss.Style
	Marker         lipgloss.Style
	Dot            lipgloss.Style
	FromRead       lipgloss.Style
	FromUnread     lipgloss.Style
	SubjectRead    lipgloss.Style
	SubjectUnread  lipgloss.Style
	SubjectSel     lipgloss.Style
	Snippet        lipgloss.Style
	SearchMatch    lipgloss.Style
	Time           lipgloss.Style
	TimeUnread     lipgloss.Style
	Count          lipgloss.Style
	PreviewSubject lipgloss.Style
	PreviewFrom    lipgloss.Style
	PreviewAddr    lipgloss.Style
	PreviewTo      lipgloss.Style
	PreviewBody    lipgloss.Style
	PreviewQuote   lipgloss.Style
	PreviewLink    lipgloss.Style
	Mention        lipgloss.Style
	Separator      lipgloss.Style
	Avatar         lipgloss.Style
	StatusBar      lipgloss.Style
	ModalBox       lipgloss.Style
	ModalTitle     lipgloss.Style
	ModalHint      lipgloss.Style
	ToastBox       lipgloss.Style
	FieldLabel     lipgloss.Style
	FieldLabelOn   lipgloss.Style
	CommandBox     lipgloss.Style
	CheckBox       lipgloss.Style
	WarnBox        lipgloss.Style
	ErrorText      lipgloss.Style
	Spinner        lipgloss.Style

	Help     help.Styles
	Input    textinput.Styles
	TextArea textarea.Styles
}

// NewStyles builds the palette for a dark or light terminal background.
func NewStyles(isDark bool) Styles {
	ld := lipgloss.LightDark(isDark)
	c := func(light, dark string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(dark)) }

	s := Styles{Dark: isDark}
	s.Indigo = c(hexIndigo, hexIndigoDark)
	s.IndigoBright = c(hexIndigoBrightL, hexIndigoBrightD)
	s.SubtleIndigo = c(hexSubtleIndigoL, hexSubtleIndigoD)
	s.Fuchsia = c(hexFuchsiaL, hexFuchsiaD)
	s.Green = c(hexGreenL, hexGreenD)
	s.Red = c(hexRedL, hexRedD)
	s.TextPrimary = c(hexTextLight, hexTextDark)
	s.TextBody = c(hexBodyLight, hexBodyDark)
	s.TextDim = c(hexDimLight, hexDimDark)
	s.TextFaint = c(hexFaintLight, hexFaintDark)
	s.SelectionBg = c(hexSelLight, hexSelDark)
	s.Border = c(hexBorderLight, hexBorderDark)
	s.LogoBg = c(hexLogoBgL, hexLogoBgD)
	s.LogoFg = lipgloss.Color(hexLogoFg)
	s.CodeBg = c(hexCodeBgLight, hexCodeBgDark)
	s.Code = lipgloss.NewStyle().Foreground(s.TextPrimary).Background(s.CodeBg)
	s.Warn = c(hexWarnL, hexWarnD)

	base := lipgloss.NewStyle().Foreground(s.TextPrimary)

	s.Logo = lipgloss.NewStyle().Foreground(s.LogoFg).Background(s.LogoBg).Bold(true).Padding(0, 1)
	s.AccountBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.Border).Padding(0, 1)
	s.AccountEmail = base.Bold(true)
	s.Dim = lipgloss.NewStyle().Foreground(s.TextDim)
	s.Faint = lipgloss.NewStyle().Foreground(s.TextFaint)
	s.IndigoText = lipgloss.NewStyle().Foreground(s.Indigo)
	s.FuchsiaText = lipgloss.NewStyle().Foreground(s.Fuchsia)
	s.GreenText = lipgloss.NewStyle().Foreground(s.Green)
	s.RedText = lipgloss.NewStyle().Foreground(s.Red)
	s.WarnText = lipgloss.NewStyle().Foreground(s.Warn)
	s.Bold = base.Bold(true)
	s.Body = lipgloss.NewStyle().Foreground(s.TextBody)

	s.ListHeader = base.Bold(true)
	s.Row = lipgloss.NewStyle()
	s.RowSelected = lipgloss.NewStyle().Background(s.SelectionBg)
	s.Marker = lipgloss.NewStyle().Foreground(s.Fuchsia).Bold(true)
	s.Dot = lipgloss.NewStyle().Foreground(s.Fuchsia)
	s.FromRead = lipgloss.NewStyle().Foreground(s.Indigo)
	s.FromUnread = lipgloss.NewStyle().Foreground(s.IndigoBright).Bold(true)
	s.SubjectRead = lipgloss.NewStyle().Foreground(s.TextBody)
	s.SubjectUnread = lipgloss.NewStyle().Foreground(s.TextPrimary).Bold(true)
	s.SubjectSel = lipgloss.NewStyle().Foreground(s.TextPrimary).Bold(true)
	s.Snippet = lipgloss.NewStyle().Foreground(s.TextDim)
	s.SearchMatch = lipgloss.NewStyle().Foreground(s.Fuchsia).Bold(true)
	s.Time = lipgloss.NewStyle().Foreground(s.TextDim)
	s.TimeUnread = lipgloss.NewStyle().Foreground(s.TextPrimary)
	s.Count = lipgloss.NewStyle().Foreground(s.Green)

	s.PreviewSubject = lipgloss.NewStyle().Foreground(s.TextPrimary).Bold(true)
	s.PreviewFrom = lipgloss.NewStyle().Foreground(s.TextPrimary).Bold(true)
	s.PreviewAddr = lipgloss.NewStyle().Foreground(s.TextDim)
	s.PreviewTo = lipgloss.NewStyle().Foreground(s.TextFaint)
	s.PreviewBody = lipgloss.NewStyle().Foreground(s.TextBody)
	s.PreviewQuote = lipgloss.NewStyle().Foreground(s.TextDim)
	s.PreviewLink = lipgloss.NewStyle().Foreground(s.Indigo).Underline(true)
	s.Mention = lipgloss.NewStyle().Foreground(s.Fuchsia).Bold(true)
	s.Separator = lipgloss.NewStyle().Foreground(s.SubtleIndigo)
	s.Avatar = lipgloss.NewStyle().Foreground(s.Fuchsia).Background(s.SelectionBg).Bold(true).Padding(0, 1)

	s.StatusBar = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), true, false, false, false).
		BorderForeground(s.Border).
		Padding(0, 1)
	s.ModalBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Indigo).
		Padding(1, 2)
	s.ModalTitle = base.Bold(true)
	s.ModalHint = lipgloss.NewStyle().Foreground(s.TextDim)
	s.ToastBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Green).
		Padding(0, 1)
	s.FieldLabel = lipgloss.NewStyle().Foreground(s.TextDim)
	s.FieldLabelOn = lipgloss.NewStyle().Foreground(s.Fuchsia).Bold(true)
	s.CommandBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.Border).
		Padding(0, 1)
	s.CheckBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(s.SubtleIndigo).
		Padding(1, 2)
	s.WarnBox = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(c(hexWarnBorderL, hexWarnBorderD)).
		Padding(0, 1)
	s.ErrorText = lipgloss.NewStyle().Foreground(s.Red)
	s.Spinner = lipgloss.NewStyle().Foreground(s.Fuchsia)

	s.Help = help.Styles{
		ShortKey:       lipgloss.NewStyle().Foreground(s.Indigo).Bold(true),
		ShortDesc:      lipgloss.NewStyle().Foreground(s.TextDim),
		ShortSeparator: lipgloss.NewStyle().Foreground(s.TextFaint),
		FullKey:        lipgloss.NewStyle().Foreground(s.Fuchsia),
		FullDesc:       lipgloss.NewStyle().Foreground(s.TextDim),
		FullSeparator:  lipgloss.NewStyle().Foreground(s.TextFaint),
		Ellipsis:       lipgloss.NewStyle().Foreground(s.TextFaint),
	}

	s.Input = textinput.Styles{
		Focused: textinput.StyleState{
			Text:        base,
			Placeholder: lipgloss.NewStyle().Foreground(s.TextFaint),
			Suggestion:  lipgloss.NewStyle().Foreground(s.TextDim),
			Prompt:      lipgloss.NewStyle().Foreground(s.Fuchsia).Bold(true),
		},
		Blurred: textinput.StyleState{
			Text:        lipgloss.NewStyle().Foreground(s.TextDim),
			Placeholder: lipgloss.NewStyle().Foreground(s.TextFaint),
			Suggestion:  lipgloss.NewStyle().Foreground(s.TextFaint),
			Prompt:      lipgloss.NewStyle().Foreground(s.SubtleIndigo),
		},
		Cursor: textinput.CursorStyle{
			Color: s.Fuchsia,
			Shape: 1,
			Blink: true,
		},
	}

	s.TextArea = textarea.Styles{
		Focused: textarea.StyleState{
			Base:        lipgloss.NewStyle(),
			Text:        base,
			Placeholder: lipgloss.NewStyle().Foreground(s.TextFaint),
			Prompt:      lipgloss.NewStyle().Foreground(s.Fuchsia),
			CursorLine:  lipgloss.NewStyle(),
		},
		Blurred: textarea.StyleState{
			Base:        lipgloss.NewStyle(),
			Text:        lipgloss.NewStyle().Foreground(s.TextDim),
			Placeholder: lipgloss.NewStyle().Foreground(s.TextFaint),
			Prompt:      lipgloss.NewStyle().Foreground(s.SubtleIndigo),
			CursorLine:  lipgloss.NewStyle(),
		},
		Cursor: textarea.CursorStyle{
			Color: s.Fuchsia,
			Shape: 1,
			Blink: true,
		},
	}

	return s
}
