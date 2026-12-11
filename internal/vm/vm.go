// Package vm turns the raw readings (plan usage from the endpoint, local
// transcript statistics) into the model the native UI draws. Every string a
// person reads — "1,84 M", "en 2 d 14 h", "vie 11 dic" — is produced here, so
// the drawing code only places text and shapes.
package vm

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Parms221/claude-usage-widget/internal/api"
	"github.com/Parms221/claude-usage-widget/internal/history"
)

// Levels of a limit meter.
const (
	LevelOK = iota
	LevelWarn
	LevelCritical
)

// Pill is the content of the taskbar pill.
type Pill struct {
	Has   bool    // a reading exists; otherwise the pill shows "—"
	Pct   int     // 5-hour window
	Frac  float64 // Pct as 0–1
	Left  string  // "3 h 12 m" until the window resets ("" when idle)
	Live  bool    // the window is running
	Level int
}

// Limit is one plan limit: the session, the week, or the week of one model.
type Limit struct {
	Kind    string
	Title   string // "Sesión actual"
	Caption string // "Ventana de 5 horas"
	Pct     int
	Frac    float64 // Pct as 0–1
	Pace    float64 // share of the window already elapsed (0–1), -1 unknown
	Reset   string  // "Se reinicia en 2 h 12 min · 17:44"
	Short   string  // "en 2 h 12 min"
	Note    string  // "A este ritmo llegarías al 85 %"
	Level   int
}

// Share is a named portion of a whole.
type Share struct {
	Name  string
	Value string
	Pct   string
	Frac  float64
}

// Stat is a labelled figure.
type Stat struct {
	Label string
	Value string
	Hint  string
}

// KPI is one of the summary cards.
type KPI struct {
	Label string
	Value string
	Delta string // "+12 %" ("" = none)
	Dir   int    // 1 up, -1 down
	Hint  string
	Spark []float64 // 0–1, oldest first; the last bar is "now"
}

// TrendCol is one column of the usage chart.
type TrendCol struct {
	Title  string // "vie 11 dic · 12–18 h"
	Tick   string // x-axis label, "" for none
	Parts  []int64
	Texts  []string // Parts, formatted
	Total  int64
	Text   string
	Future bool // the period has not started yet
}

// Trend is tokens over the selected range, split by model.
type Trend struct {
	Legend []string // one per part, largest first
	Cols   []TrendCol
	Max    int64    // top of the scale
	Scale  []string // labels for the top, middle and bottom of the scale
	Unit   string   // "cada 6 h"
}

// ModelRow is the usage of one model in the range.
type ModelRow struct {
	Name     string
	Tokens   string
	Share    float64
	Pct      string
	In       string
	Out      string
	CacheW   string
	CacheR   string
	Msgs     string
	Sessions string
	Side     string // share of its tokens spent by subagents
	Week     string // tokens since the plan week started
}

// ProjectRow is the usage of one project in the range.
type ProjectRow struct {
	Name     string
	Path     string
	Tokens   string
	Share    float64
	Pct      string
	Sessions string
	Prompts  string
	Model    string
	Last     string
}

// SessionRow is one conversation.
type SessionRow struct {
	Title   string
	Project string
	Model   string
	When    string // "hoy 12:30"
	Dur     string
	Prompts string
	Tokens  string
	Share   float64 // relative to the largest session listed
	Sub     bool    // used subagents
	Auto    bool    // headless run without typed prompts
}

// DayCell is one day of the activity calendar.
type DayCell struct {
	Date   time.Time
	Label  string // "vie 11 dic"
	Frac   float64
	Tokens string
	Detail string // "12 prompts · 3 sesiones"
}

// Activity describes when the usage happens.
type Activity struct {
	Heat     [7][24]float64 // Monday first; 0–1
	HeatText [7][24]string
	Days     []DayCell // whole scan window, oldest first
	Stats    []Stat
	Kinds    []Share
}

// Model is everything the UI draws.
type Model struct {
	Status      string // ok | loading | auth | error | stale
	StatusTitle string
	StatusMsg   string
	HasData     bool // a plan reading exists
	HasHist     bool // the transcripts have been read at least once
	Demo        bool

	Dark      bool
	ThemeMode string // auto | dark | light
	Autostart bool
	Plan      string
	UpdatedAt string // time of the plan reading, "12:32"

	Pill     Pill
	Limits   []Limit
	Surfaces []Share

	RangeDays  int
	RangeLabel string
	KPIs       []KPI
	Totals     []Stat
	Trend      Trend
	Models     []ModelRow
	Projects   []ProjectRow
	Sessions   []SessionRow
	Activity   Activity
	ScanNote   string
}

// Inputs bundles everything Build needs.
type Inputs struct {
	Now       time.Time // zero = time.Now()
	Usage     *api.Usage
	Hist      *history.Stats
	Plan      string
	ThemeMode string // auto | dark | light
	LightOS   bool   // Windows "apps use light theme"
	Autostart bool
	Status    string
	StatusMsg string
	RangeDays int
	Demo      bool
}

// Build assembles the model.
func Build(in Inputs) *Model {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	m := &Model{
		Status:    in.Status,
		StatusMsg: in.StatusMsg,
		HasData:   in.Usage != nil,
		Demo:      in.Demo,
		ThemeMode: in.ThemeMode,
		Autostart: in.Autostart,
		Plan:      in.Plan,
		RangeDays: in.RangeDays,
	}
	if m.RangeDays <= 0 {
		m.RangeDays = 30
	}
	m.RangeLabel = fmt.Sprintf("Últimos %d días", m.RangeDays)
	switch in.ThemeMode {
	case "dark":
		m.Dark = true
	case "light":
		m.Dark = false
	default:
		m.ThemeMode = "auto"
		m.Dark = !in.LightOS
	}
	// The timestamp must describe the reading, not the render: a stale view
	// is redrawn every 30 s while its data can be hours old.
	if in.Usage != nil && !in.Usage.FetchedAt.IsZero() {
		m.UpdatedAt = in.Usage.FetchedAt.Local().Format("15:04")
	}
	m.StatusTitle = statusTitle(in.Status, in.Demo)

	if in.Usage != nil {
		m.Limits = buildLimits(in.Usage, now)
		m.Surfaces = buildSurfaces(in.Usage)
		m.Pill = buildPill(in.Usage, m.Limits, now)
	}
	if h := in.Hist; h != nil && !h.ScannedAt.IsZero() {
		m.HasHist = true
		buildHistory(m, h, now)
	}
	m.KPIs = buildKPIs(m, in.Hist, now)
	return m
}

func statusTitle(status string, demo bool) string {
	if demo {
		return "Modo demo"
	}
	switch status {
	case "ok":
		return "Conectado"
	case "stale":
		return "Datos en caché"
	case "auth":
		return "Sin sesión"
	case "error":
		return "Sin conexión"
	default:
		return "Cargando…"
	}
}

// ---- plan limits ---------------------------------------------------------------

const (
	sessionWindow = 5 * time.Hour
	weekWindow    = 7 * 24 * time.Hour
)

func level(u *api.Usage, pct float64) int {
	warn, crit := u.WarnAt, u.CriticalAt
	if warn <= 0 {
		warn = 75
	}
	if crit <= 0 {
		crit = 90
	}
	switch {
	case pct >= crit:
		return LevelCritical
	case pct >= warn:
		return LevelWarn
	}
	return LevelOK
}

// expired reports whether a window's reset time is already in the past, which
// happens when the reading comes from the cache or from a stale poll.
func expired(b *api.Bucket, now time.Time) bool {
	return b.ResetsAt != nil && !b.ResetsAt.After(now)
}

func buildLimits(u *api.Usage, now time.Time) []Limit {
	list := u.Limits
	if len(list) == 0 {
		// Older shape of the response: only the two main windows.
		if b := u.FiveHour; b != nil {
			list = append(list, api.Limit{Kind: api.KindSession, Percent: b.Utilization, ResetsAt: b.ResetsAt})
		}
		if b := u.SevenDay; b != nil {
			list = append(list, api.Limit{Kind: api.KindWeeklyAll, Percent: b.Utilization, ResetsAt: b.ResetsAt})
		}
	}
	var out []Limit
	for _, l := range list {
		lim := Limit{Kind: l.Kind, Pace: -1}
		window := weekWindow
		switch l.Kind {
		case api.KindSession:
			lim.Title, lim.Caption = "Sesión actual", "Ventana de 5 horas"
			window = sessionWindow
			if b := u.FiveHour; b != nil {
				l.Percent, l.ResetsAt = b.Utilization, b.ResetsAt
			}
		case api.KindWeeklyAll:
			lim.Title, lim.Caption = "Semana", "Todos los modelos · 7 días"
			if b := u.SevenDay; b != nil {
				l.Percent, l.ResetsAt = b.Utilization, b.ResetsAt
			}
		case api.KindWeeklyScoped:
			lim.Title, lim.Caption = "Semana · "+orDash(l.Scope), "Límite propio del modelo"
			if l.AllowancePct > 0 {
				lim.Caption = fmt.Sprintf("Hasta el %s de la semana", FmtPct(l.AllowancePct))
			}
		default:
			continue // a kind this version does not know how to explain
		}

		pct := l.Percent
		// A window whose reset time already passed has rolled over since the
		// reading was taken: showing the old percentage would be a lie.
		if l.ResetsAt != nil && !l.ResetsAt.After(now) {
			pct = 0
			lim.Reset, lim.Short = "Ventana reiniciada", "reiniciada"
		} else if l.ResetsAt != nil {
			left := l.ResetsAt.Sub(now)
			if left > window {
				left = window
			}
			lim.Pace = 1 - float64(left)/float64(window)
			lim.Short = "en " + FmtDur(left)
			when := l.ResetsAt.Local().Format("15:04")
			if left > 20*time.Hour {
				when = fmtDay(l.ResetsAt.Local()) + " " + when
			}
			lim.Reset = "Se reinicia " + lim.Short + " · " + when
			if l.Kind == api.KindSession && pct <= 0 {
				lim.Reset = "Sin actividad en la ventana"
			}
		}
		lim.Pct = int(math.Round(pct))
		lim.Frac = clamp01(pct / 100)
		lim.Level = level(u, pct)
		lim.Note = paceNote(pct, lim.Pace)
		out = append(out, lim)
	}
	return out
}

// paceNote projects the usage to the end of the window at the current rate.
func paceNote(pct, pace float64) string {
	if pct < 1 || pace < 0.08 {
		return ""
	}
	proj := pct / pace
	switch {
	case proj >= 100:
		return "A este ritmo se agota antes del reinicio"
	case proj >= 10:
		return fmt.Sprintf("A este ritmo llegarías al %s", FmtPct(proj))
	}
	return ""
}

func buildPill(u *api.Usage, limits []Limit, now time.Time) Pill {
	p := Pill{Has: u.FiveHour != nil}
	s := u.FiveHour
	if s == nil {
		return p
	}
	if !expired(s, now) {
		p.Pct = int(math.Round(s.Utilization))
		p.Frac = clamp01(s.Utilization / 100)
		p.Level = level(u, s.Utilization)
	}
	if s.ResetsAt != nil && s.ResetsAt.After(now) {
		left := s.ResetsAt.Sub(now)
		if left > sessionWindow {
			left = sessionWindow
		}
		p.Left = FmtDurPill(left)
		p.Live = s.Utilization > 0
	}
	return p
}

func buildSurfaces(u *api.Usage) []Share {
	var out []Share
	for _, s := range u.Surfaces {
		name := s.Name
		if s.Key == "other" {
			name = "Otros"
		}
		out = append(out, Share{
			Name:  name,
			Pct:   FmtPct(s.Percent),
			Frac:  clamp01(s.Percent / 100),
			Value: FmtPct(s.OfLimit) + " del límite",
		})
	}
	return out
}

// ---- local history -------------------------------------------------------------

const maxTrendSeries = 4

func buildHistory(m *Model, h *history.Stats, now time.Time) {
	total := h.Total.Total()

	m.Totals = []Stat{
		{Label: "Tokens", Value: FmtTokens(total)},
		{Label: "Prompts", Value: FmtInt(h.Prompts)},
		{Label: "Sesiones", Value: FmtInt(int64(h.SessionCount))},
		{Label: "Respuestas", Value: FmtInt(h.Total.Msgs)},
		{Label: "Días activos", Value: fmt.Sprintf("%d de %d", h.ActiveDays, h.Days)},
	}

	// ---- models ----
	for _, ms := range h.Models {
		t := ms.Total()
		row := ModelRow{
			Name:     ModelDisplayName(ms.ID),
			Tokens:   FmtTokens(t),
			Share:    frac(t, total),
			Pct:      fmtShare(t, total),
			In:       FmtTokens(ms.In),
			Out:      FmtTokens(ms.Out),
			CacheW:   FmtTokens(ms.CacheWrite),
			CacheR:   FmtTokens(ms.CacheRead),
			Msgs:     FmtInt(ms.Msgs),
			Sessions: FmtInt(int64(ms.Sessions)),
			Side:     fmtShare(ms.Side, t),
			Week:     "—",
		}
		if w := h.WeekModels[ms.ID]; w > 0 {
			row.Week = FmtTokens(w)
		}
		m.Models = append(m.Models, row)
	}

	// ---- trend ----
	m.Trend = buildTrend(h, now)

	// ---- projects ----
	for _, p := range h.Projects {
		t := p.Total()
		m.Projects = append(m.Projects, ProjectRow{
			Name:     p.Name,
			Path:     p.Path,
			Tokens:   FmtTokens(t),
			Share:    frac(t, total),
			Pct:      fmtShare(t, total),
			Sessions: FmtInt(int64(p.Sessions)),
			Prompts:  FmtInt(p.Prompts),
			Model:    ModelDisplayName(p.TopModel),
			Last:     fmtWhen(p.Last, now),
		})
	}

	// ---- sessions ----
	var biggest int64
	for _, s := range h.Sessions {
		if t := s.Total(); t > biggest {
			biggest = t
		}
	}
	for _, s := range h.Sessions {
		title := s.Title
		if title == "" {
			title = "Sin título"
		}
		row := SessionRow{
			Title:   title,
			Project: s.Project,
			Model:   ModelDisplayName(s.TopModel),
			When:    fmtWhen(s.Last, now),
			Prompts: FmtInt(s.Prompts),
			Tokens:  FmtTokens(s.Total()),
			Share:   frac(s.Total(), biggest),
			Sub:     s.Side > 0,
			Dur:     "—",
		}
		switch {
		case s.Active >= time.Minute:
			row.Dur = FmtDur(s.Active)
		case s.Active > 0:
			row.Dur = "< 1 min"
		}
		if s.Title == "" && s.Prompts == 0 {
			// Nobody typed in it: a headless run (claude -p, the SDK, a hook).
			row.Title, row.Auto = "Sesión automática", true
		}
		m.Sessions = append(m.Sessions, row)
	}

	m.Activity = buildActivity(h, now)

	m.ScanNote = fmt.Sprintf("%s conversaciones · últimos %d días · leído %s",
		FmtInt(int64(h.ScannedFiles)), h.ScanDays, h.ScannedAt.Local().Format("15:04"))
}

func buildTrend(h *history.Stats, now time.Time) Trend {
	tr := Trend{}
	ids := make([]string, 0, maxTrendSeries)
	for i, ms := range h.Models {
		if i == maxTrendSeries {
			break
		}
		ids = append(ids, ms.ID)
		tr.Legend = append(tr.Legend, ModelDisplayName(ms.ID))
	}
	others := len(h.Models) > maxTrendSeries
	if others {
		tr.Legend = append(tr.Legend, "Otros")
	}

	step := history.SeriesStep(h.Days)
	switch {
	case step < 24:
		tr.Unit = fmt.Sprintf("cada %d h", step)
	case step == 24:
		tr.Unit = "por día"
	default:
		tr.Unit = fmt.Sprintf("cada %d días", step/24)
	}

	var max int64
	n := len(h.Series)
	for i, p := range h.Series {
		col := TrendCol{Total: p.Total(), Parts: make([]int64, len(tr.Legend))}
		var named int64
		for j, id := range ids {
			col.Parts[j] = p.ByModel[id]
			named += col.Parts[j]
		}
		if others {
			col.Parts[len(col.Parts)-1] = col.Total - named
		}
		for _, v := range col.Parts {
			col.Texts = append(col.Texts, FmtTokens(v))
		}
		col.Text = FmtTokens(col.Total)
		col.Future = p.Start.After(now)
		if col.Total > max {
			max = col.Total
		}

		end := p.Start.Add(time.Duration(p.Hours) * time.Hour)
		switch {
		case step < 24:
			col.Title = fmt.Sprintf("%s · %d–%d h", fmtDay(p.Start), p.Start.Hour(), p.Start.Hour()+step)
			if p.Start.Hour() == 0 {
				col.Tick = fmtDayShort(p.Start)
			}
		case step == 24:
			col.Title = fmtDay(p.Start)
			if (n-1-i)%5 == 0 {
				col.Tick = fmtDayShort(p.Start)
			}
		default:
			last := end.Add(-time.Hour)
			col.Title = fmtDayShort(p.Start) + " – " + fmtDayShort(last)
			if (n-1-i)%7 == 0 {
				col.Tick = fmtDayShort(p.Start)
			}
		}
		tr.Cols = append(tr.Cols, col)
	}
	tr.Max = niceCeil(max)
	tr.Scale = []string{fmtScale(tr.Max), fmtScale(tr.Max / 2), "0"}
	return tr
}

func buildActivity(h *history.Stats, now time.Time) Activity {
	var a Activity
	total := h.Total.Total()

	// Heatmap, plus the busiest hour of the day across the range.
	var heatMax int64
	var byHour [24]int64
	for d := range h.Heat {
		for hr, v := range h.Heat[d] {
			byHour[hr] += v
			if v > heatMax {
				heatMax = v
			}
		}
	}
	peakHour := 0
	for hr, v := range byHour {
		if v > byHour[peakHour] {
			peakHour = hr
		}
	}
	for d := range h.Heat {
		for hr, v := range h.Heat[d] {
			a.Heat[d][hr] = frac(v, heatMax)
			a.HeatText[d][hr] = fmt.Sprintf("%s · %d–%d h · %s", weekdaysLong[d], hr, hr+1, FmtTokens(v))
		}
	}

	// Calendar over the whole scan window.
	var dayMax int64
	for _, d := range h.Daily {
		if t := d.Total(); t > dayMax {
			dayMax = t
		}
	}
	for _, d := range h.Daily {
		a.Days = append(a.Days, DayCell{
			Date:   d.Date,
			Label:  fmtDay(d.Date),
			Frac:   frac(d.Total(), dayMax),
			Tokens: FmtTokens(d.Total()),
			Detail: fmt.Sprintf("%s · %s", plural(d.Prompts, "prompt", "prompts"), plural(int64(d.Sessions), "sesión", "sesiones")),
		})
	}

	streak := plural(int64(h.Streak), "día", "días")
	if h.StreakCapped {
		streak = fmt.Sprintf("%d+ días", h.Streak)
	}
	a.Stats = []Stat{
		{Label: "Racha", Value: streak, Hint: "días seguidos con uso"},
		{Label: "Días activos", Value: fmt.Sprintf("%d de %d", h.ActiveDays, h.Days), Hint: strings.ToLower(fmt.Sprintf("Últimos %d días", h.Days))},
	}
	if h.PeakDay.Total() > 0 {
		a.Stats = append(a.Stats,
			Stat{Label: "Día pico", Value: FmtTokens(h.PeakDay.Total()), Hint: fmtDay(h.PeakDay.Date)},
			Stat{Label: "Media diaria", Value: FmtTokens(total / int64(max(h.ActiveDays, 1))), Hint: "en días con uso"},
			Stat{Label: "Hora pico", Value: fmt.Sprintf("%d–%d h", peakHour, peakHour+1), Hint: fmtShare(byHour[peakHour], total) + " del uso"},
		)
	} else {
		a.Stats = append(a.Stats,
			Stat{Label: "Día pico", Value: "—"},
			Stat{Label: "Media diaria", Value: "—"},
			Stat{Label: "Hora pico", Value: "—"},
		)
	}

	kinds := []struct {
		name string
		v    int64
	}{
		{"Caché leída", h.Total.CacheRead},
		{"Caché escrita", h.Total.CacheWrite},
		{"Salida", h.Total.Out},
		{"Entrada", h.Total.In},
	}
	for _, k := range kinds {
		a.Kinds = append(a.Kinds, Share{Name: k.name, Value: FmtTokens(k.v), Pct: fmtShare(k.v, total), Frac: frac(k.v, total)})
	}
	return a
}

// ---- summary cards -------------------------------------------------------------

func buildKPIs(m *Model, h *history.Stats, now time.Time) []KPI {
	session := KPI{Label: "Sesión · 5 h", Value: "—", Hint: "sin lectura del plan"}
	week := KPI{Label: "Semana", Value: "—", Hint: "sin lectura del plan"}
	for _, l := range m.Limits {
		k := KPI{Value: fmt.Sprintf("%d %%", l.Pct), Hint: "reinicio " + l.Short}
		if l.Short == "" {
			k.Hint = strings.ToLower(l.Caption)
		}
		switch l.Kind {
		case api.KindSession:
			k.Label = session.Label
			if l.Pct == 0 {
				k.Hint = "sin actividad"
			}
			session = k
		case api.KindWeeklyAll:
			k.Label = week.Label
			week = k
		}
	}
	tokens := KPI{Label: "Tokens hoy", Value: "—", Hint: "leyendo el historial…"}
	prompts := KPI{Label: "Prompts hoy", Value: "—", Hint: "leyendo el historial…"}

	if h != nil && !h.ScannedAt.IsZero() {
		today, yesterday := h.Today(), h.Yesterday()

		// Hours of the last 12 for the session card, days for the others.
		session.Spark = normalize(h.Hourly[len(h.Hourly)-12:])
		week.Spark = dailySpark(h, 7, func(d history.DayStat) int64 { return d.Total() })

		tokens.Value = FmtTokens(today.Total())
		tokens.Spark = dailySpark(h, 14, func(d history.DayStat) int64 { return d.Total() })
		// Compare like with like: yesterday up to this same hour.
		hoursToday := now.Hour() + 1
		var soFar, before int64
		last := len(h.Hourly) - 1
		for i := 0; i < hoursToday && last-i-24 >= 0; i++ {
			soFar += h.Hourly[last-i]
			before += h.Hourly[last-i-24]
		}
		tokens.Delta, tokens.Dir = fmtDelta(soFar, before)
		tokens.Hint = "vs. ayer a esta hora"
		if tokens.Delta == "" {
			tokens.Hint = "ayer " + FmtTokens(yesterday.Total())
		}

		prompts.Value = FmtInt(today.Prompts)
		prompts.Spark = dailySpark(h, 14, func(d history.DayStat) int64 { return d.Prompts })
		prompts.Hint = fmt.Sprintf("%s · ayer %s", plural(int64(today.Sessions), "sesión", "sesiones"), FmtInt(yesterday.Prompts))
	}
	return []KPI{session, week, tokens, prompts}
}

func dailySpark(h *history.Stats, n int, f func(history.DayStat) int64) []float64 {
	days := h.Daily
	if len(days) > n {
		days = days[len(days)-n:]
	}
	vals := make([]int64, len(days))
	for i, d := range days {
		vals[i] = f(d)
	}
	return normalize(vals)
}

func normalize(vals []int64) []float64 {
	var max int64
	for _, v := range vals {
		if v > max {
			max = v
		}
	}
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = frac(v, max)
	}
	return out
}

// ---- formatting ----------------------------------------------------------------

var (
	weekdays     = [7]string{"lun", "mar", "mié", "jue", "vie", "sáb", "dom"}
	weekdaysLong = [7]string{"Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado", "Domingo"}
	months       = [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}
)

// Weekday returns the short Spanish name of a day counted from Monday (0).
func Weekday(i int) string { return weekdays[((i%7)+7)%7] }

// Month returns the short Spanish name of a month.
func Month(m time.Month) string { return months[(int(m)+11)%12] }

func mondayIndex(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

// fmtDay renders "vie 11 dic".
func fmtDay(t time.Time) string {
	return fmt.Sprintf("%s %d %s", weekdays[mondayIndex(t)], t.Day(), Month(t.Month()))
}

// fmtDayShort renders "11 dic".
func fmtDayShort(t time.Time) string { return fmt.Sprintf("%d %s", t.Day(), Month(t.Month())) }

// fmtWhen renders a moment relative to now: "hoy 12:30", "ayer 18:02",
// "9 dic 10:15".
func fmtWhen(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	t = t.In(now.Location())
	clock := t.Format("15:04")
	y, mo, d := now.Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return "hoy " + clock
	case !t.Before(today.AddDate(0, 0, -1)):
		return "ayer " + clock
	}
	return fmtDayShort(t) + " " + clock
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return FmtInt(n) + " " + many
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func clamp01(f float64) float64 { return math.Max(0, math.Min(1, f)) }

func frac(part, whole int64) float64 {
	if whole <= 0 || part <= 0 {
		return 0
	}
	return clamp01(float64(part) / float64(whole))
}

// fmtShare renders part/whole as a percentage: "46 %", "0,4 %", "—".
func fmtShare(part, whole int64) string {
	if whole <= 0 {
		return "—"
	}
	p := float64(part) * 100 / float64(whole)
	if p > 0 && p < 0.05 {
		return "<0,1 %"
	}
	if p > 0 && p < 1 {
		return comma(fmt.Sprintf("%.1f", p)) + " %"
	}
	return FmtPct(p)
}

// fmtDelta renders the change from before to now: "+12 %", "−34 %".
func fmtDelta(now, before int64) (string, int) {
	if before <= 0 {
		return "", 0
	}
	p := math.Round(float64(now-before) * 100 / float64(before))
	switch {
	case p > 999:
		return "+999 %", 1
	case p > 0:
		return fmt.Sprintf("+%.0f %%", p), 1
	case p < 0:
		return fmt.Sprintf("−%.0f %%", -p), -1
	}
	return "0 %", 0
}

// niceCeil rounds up to a round multiple of a power of ten, so the scale of a
// chart reads cleanly without leaving half of it empty.
func niceCeil(v int64) int64 {
	if v <= 0 {
		return 1000
	}
	mag := math.Pow(10, math.Floor(math.Log10(float64(v))))
	for _, k := range []float64{1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if c := k * mag; c >= float64(v) {
			return int64(c)
		}
	}
	return v
}

// fmtScale renders an axis value without padding zeros: "50 M", "2,5 M".
func fmtScale(n int64) string {
	s := FmtTokens(n)
	num, unit, found := strings.Cut(s, " ")
	if strings.Contains(num, ",") {
		num = strings.TrimRight(strings.TrimRight(num, "0"), ",")
	}
	if !found {
		return num
	}
	return num + " " + unit
}

// ModelDisplayName turns "claude-opus-4-6-20260115" into "Opus 4.6".
func ModelDisplayName(id string) string {
	s := strings.ToLower(id)
	s = strings.TrimPrefix(s, "claude-")
	families := []string{"fable", "mythos", "opus", "sonnet", "haiku"}
	for _, fam := range families {
		if idx := strings.Index(s, fam); idx >= 0 {
			rest := strings.TrimPrefix(s[idx+len(fam):], "-")
			parts := strings.Split(rest, "-")
			version := ""
			if len(parts) > 0 && parts[0] != "" && isDigits(parts[0]) {
				version = parts[0]
				if len(parts) > 1 && isDigits(parts[1]) && len(parts[1]) < 3 {
					version += "." + parts[1]
				}
			}
			name := strings.ToUpper(fam[:1]) + fam[1:]
			if version != "" {
				return name + " " + version
			}
			return name
		}
	}
	if id == "" {
		return "Desconocido"
	}
	return id
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// FmtPct renders a percentage: "12 %".
func FmtPct(u float64) string { return fmt.Sprintf("%.0f %%", u) }

// FmtInt renders a count with Spanish thousands separators: "12.345".
func FmtInt(n int64) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	// Spanish typography groups only from five digits on (1234, 12.345).
	if len(s) > 4 {
		var b strings.Builder
		for i, c := range s {
			if i > 0 && (len(s)-i)%3 == 0 {
				b.WriteByte('.')
			}
			b.WriteRune(c)
		}
		s = b.String()
	}
	if neg {
		return "−" + s
	}
	return s
}

// FmtTokens renders token counts compactly: "620 K", "1,84 M".
func FmtTokens(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e9:
		return comma(sig(f/1e9)) + " B"
	case f >= 1e6:
		return comma(sig(f/1e6)) + " M"
	case f >= 1e3:
		return fmt.Sprintf("%.0f K", f/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// sig keeps ~3 significant digits: 1.84, 12.3, 123.
func sig(f float64) string {
	switch {
	case f < 10:
		return fmt.Sprintf("%.2f", f)
	case f < 100:
		return fmt.Sprintf("%.1f", f)
	default:
		return fmt.Sprintf("%.0f", f)
	}
}

func comma(s string) string { return strings.ReplaceAll(s, ".", ",") }

// FmtDur renders "2 d 14 h", "3 h 12 min" or "45 min".
func FmtDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	days := mins / (24 * 60)
	hours := (mins % (24 * 60)) / 60
	m := mins % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%d d %d h", days, hours)
	case hours > 0:
		return fmt.Sprintf("%d h %d min", hours, m)
	default:
		return fmt.Sprintf("%d min", m)
	}
}

// FmtDurShort renders "2 d", "14 h" or "45 min".
func FmtDurShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	switch {
	case mins >= 24*60:
		return fmt.Sprintf("%d d", mins/(24*60))
	case mins >= 60:
		return fmt.Sprintf("%d h", mins/60)
	default:
		return fmt.Sprintf("%d min", mins)
	}
}

// FmtDurPill is the compact countdown shown in the taskbar pill:
// "3 h 12 m", "3 h", "45 min".
func FmtDurPill(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	if mins >= 60 {
		if m := mins % 60; m != 0 {
			return fmt.Sprintf("%d h %d m", mins/60, m)
		}
		return fmt.Sprintf("%d h", mins/60)
	}
	return fmt.Sprintf("%d min", mins)
}
