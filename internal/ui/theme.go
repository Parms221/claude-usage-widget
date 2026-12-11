//go:build windows

package ui

import "github.com/Parms221/claude-usage-widget/internal/d2d"

// theme is the palette of the dashboard: a monochrome scheme where black
// (white in the dark variant) is the data ink and Claude's orange the only
// accent.
type theme struct {
	dark bool

	bg      d2d.Color // window, behind the sidebar
	panel   d2d.Color // main surface
	card    d2d.Color // cards on the main surface
	well    d2d.Color // plot areas inside a card
	cell    d2d.Color // empty cell of a pixel chart
	line    d2d.Color // hairlines
	text    d2d.Color
	sub     d2d.Color // secondary text
	faint   d2d.Color // tertiary text, disabled marks
	ink     d2d.Color // data ink and primary buttons
	onInk   d2d.Color // text over ink
	hover   d2d.Color
	accent  d2d.Color
	good    d2d.Color
	goodBg  d2d.Color
	warn    d2d.Color
	bad     d2d.Color
	tip     d2d.Color // tooltip background
	onTip   d2d.Color
	subTip  d2d.Color
	series  []d2d.Color
	shadow  d2d.Color
	scrollC d2d.Color
}

const claudeOrange = 0xD97757

func lightTheme() *theme {
	return &theme{
		bg:      d2d.RGB(0xF1F1F2),
		panel:   d2d.RGB(0xFFFFFF),
		card:    d2d.RGB(0xF5F5F6),
		well:    d2d.RGB(0xFFFFFF),
		cell:    d2d.RGB(0xECECEE),
		line:    d2d.RGB(0xE6E6E8),
		text:    d2d.RGB(0x18181B),
		sub:     d2d.RGB(0x6F6F78),
		faint:   d2d.RGB(0xA6A6AE),
		ink:     d2d.RGB(0x18181B),
		onInk:   d2d.RGB(0xFFFFFF),
		hover:   d2d.RGB(0xE7E7E9),
		accent:  d2d.RGB(claudeOrange),
		good:    d2d.RGB(0x15803D),
		goodBg:  d2d.RGB(0xDCF5E3),
		warn:    d2d.RGB(0xC2760A),
		bad:     d2d.RGB(0xC62828),
		tip:     d2d.RGB(0x18181B),
		onTip:   d2d.RGB(0xFFFFFF),
		subTip:  d2d.RGB(0xA1A1AA),
		series:  []d2d.Color{d2d.RGB(0x18181B), d2d.RGB(claudeOrange), d2d.RGB(0x8B8B94), d2d.RGB(0xBDBDC4), d2d.RGB(0xD8D8DC)},
		shadow:  d2d.RGBA(0x000000, 0.06),
		scrollC: d2d.RGB(0xCFCFD4),
	}
}

func darkTheme() *theme {
	return &theme{
		dark:    true,
		bg:      d2d.RGB(0x101012),
		panel:   d2d.RGB(0x18181B),
		card:    d2d.RGB(0x212125),
		well:    d2d.RGB(0x18181B),
		cell:    d2d.RGB(0x2C2C31),
		line:    d2d.RGB(0x2E2E33),
		text:    d2d.RGB(0xF4F4F5),
		sub:     d2d.RGB(0xA1A1AA),
		faint:   d2d.RGB(0x6B6B74),
		ink:     d2d.RGB(0xF4F4F5),
		onInk:   d2d.RGB(0x18181B),
		hover:   d2d.RGB(0x2A2A2F),
		accent:  d2d.RGB(0xE38B6D),
		good:    d2d.RGB(0x5FCB80),
		goodBg:  d2d.RGB(0x1D3324),
		warn:    d2d.RGB(0xE5A83B),
		bad:     d2d.RGB(0xF0605D),
		tip:     d2d.RGB(0xF4F4F5),
		onTip:   d2d.RGB(0x18181B),
		subTip:  d2d.RGB(0x6F6F78),
		series:  []d2d.Color{d2d.RGB(0xF4F4F5), d2d.RGB(0xE38B6D), d2d.RGB(0x8E8E97), d2d.RGB(0x5C5C64), d2d.RGB(0x43434A)},
		shadow:  d2d.RGBA(0x000000, 0.3),
		scrollC: d2d.RGB(0x4A4A52),
	}
}

func themeFor(dark bool) *theme {
	if dark {
		return darkTheme()
	}
	return lightTheme()
}

// levelColor is the color of a limit meter: ink while there is room, amber
// and red as it runs out.
func (t *theme) levelColor(level int) d2d.Color {
	switch level {
	case 2:
		return t.bad
	case 1:
		return t.warn
	}
	return t.ink
}

// Icons from Segoe Fluent Icons (Windows 11) / Segoe MDL2 Assets (Windows 10).
const (
	icoHome     = ""
	icoGauge    = ""
	icoModels   = ""
	icoFolder   = ""
	icoChat     = ""
	icoCalendar = ""
	icoTheme    = ""
	icoStartup  = ""
	icoLink     = ""
	icoExit     = ""
	icoRefresh  = ""
	icoPin      = ""
	icoPinned   = ""
	icoClose    = ""
)

// sparkPath is the Claude mark, drawn in a 24×24 box.
const sparkPath = "m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z"
