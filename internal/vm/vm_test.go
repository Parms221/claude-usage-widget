package vm

import (
	"strings"
	"testing"
	"time"

	"github.com/Parms221/claude-usage-widget/internal/api"
	"github.com/Parms221/claude-usage-widget/internal/history"
)

func TestFmtTokens(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1 K"},
		{620_000, "620 K"},
		{1_840_000, "1,84 M"},
		{12_300_000, "12,3 M"},
		{123_000_000, "123 M"},
		{1_840_000_000, "1,84 B"},
	}
	for _, c := range cases {
		if got := FmtTokens(c.in); got != c.want {
			t.Errorf("FmtTokens(%d) = %q, quiero %q", c.in, got, c.want)
		}
	}
}

func TestFmtDur(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{-5 * time.Minute, "0 min"},
		{45 * time.Minute, "45 min"},
		{3*time.Hour + 12*time.Minute, "3 h 12 min"},
		{62 * time.Hour, "2 d 14 h"},
	}
	for _, c := range cases {
		if got := FmtDur(c.in); got != c.want {
			t.Errorf("FmtDur(%v) = %q, quiero %q", c.in, got, c.want)
		}
	}
}

func TestFmtDurShort(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{45 * time.Minute, "45 min"},
		{90 * time.Minute, "1 h"},
		{3 * 24 * time.Hour, "3 d"},
	}
	for _, c := range cases {
		if got := FmtDurShort(c.in); got != c.want {
			t.Errorf("FmtDurShort(%v) = %q, quiero %q", c.in, got, c.want)
		}
	}
}

func TestFmtDurPill(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{45 * time.Minute, "45 min"},
		{3 * time.Hour, "3 h"},
		{3*time.Hour + 12*time.Minute, "3 h 12 m"},
	}
	for _, c := range cases {
		if got := FmtDurPill(c.in); got != c.want {
			t.Errorf("FmtDurPill(%v) = %q, quiero %q", c.in, got, c.want)
		}
	}
}

func TestModelDisplayName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"claude-fable-5", "Fable 5"},
		{"claude-opus-4-6-20260115", "Opus 4.6"},
		{"claude-sonnet-4-5-20250929", "Sonnet 4.5"},
		{"claude-haiku-4-5-20251001", "Haiku 4.5"},
		{"gpt-4", "gpt-4"},
		{"", "Desconocido"},
	}
	for _, c := range cases {
		if got := ModelDisplayName(c.in); got != c.want {
			t.Errorf("ModelDisplayName(%q) = %q, quiero %q", c.in, got, c.want)
		}
	}
}

func TestFmtInt(t *testing.T) {
	cases := map[int64]string{0: "0", 42: "42", 1234: "1234", 12345: "12.345", 1234567: "1.234.567", -12345: "−12.345"}
	for in, want := range cases {
		if got := FmtInt(in); got != want {
			t.Errorf("FmtInt(%d) = %q, quiero %q", in, got, want)
		}
	}
}

func TestFmtShareAndDelta(t *testing.T) {
	if got := fmtShare(46, 100); got != "46 %" {
		t.Errorf("fmtShare = %q", got)
	}
	if got := fmtShare(4, 1000); got != "0,4 %" {
		t.Errorf("fmtShare pequeño = %q", got)
	}
	if got := fmtShare(1, 0); got != "—" {
		t.Errorf("fmtShare sin total = %q", got)
	}
	cases := []struct {
		now, before int64
		want        string
		dir         int
	}{
		{112, 100, "+12 %", 1},
		{66, 100, "−34 %", -1},
		{100, 100, "0 %", 0},
		{5, 0, "", 0}, // sin referencia no hay variación que mostrar
		{100000, 1, "+999 %", 1},
	}
	for _, c := range cases {
		got, dir := fmtDelta(c.now, c.before)
		if got != c.want || dir != c.dir {
			t.Errorf("fmtDelta(%d, %d) = %q/%d, quiero %q/%d", c.now, c.before, got, dir, c.want, c.dir)
		}
	}
}

func TestNiceCeil(t *testing.T) {
	cases := map[int64]int64{0: 1000, 1: 1, 7: 8, 11: 12, 18: 20, 21: 25, 26: 30, 51_000_000: 60_000_000, 480_000: 500_000, 1_000_000: 1_000_000, 1_000_001: 1_200_000}
	for in, want := range cases {
		if got := niceCeil(in); got != want {
			t.Errorf("niceCeil(%d) = %d, quiero %d", in, got, want)
		}
	}
}

func TestFmtScale(t *testing.T) {
	cases := map[int64]string{50_000_000: "50 M", 2_500_000: "2,5 M", 1_250_000: "1,25 M", 600_000: "600 K", 1000: "1 K", 30: "30", 100_000_000: "100 M"}
	for in, want := range cases {
		if got := fmtScale(in); got != want {
			t.Errorf("fmtScale(%d) = %q, quiero %q", in, got, want)
		}
	}
}

func TestFmtWhen(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
	cases := []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 12, 11, 9, 5, 0, 0, time.Local), "hoy 09:05"},
		{time.Date(2026, 12, 10, 23, 59, 0, 0, time.Local), "ayer 23:59"},
		{time.Date(2026, 12, 9, 10, 15, 0, 0, time.Local), "9 dic 10:15"},
		{time.Time{}, "—"},
	}
	for _, c := range cases {
		if got := fmtWhen(c.t, now); got != c.want {
			t.Errorf("fmtWhen(%v) = %q, quiero %q", c.t, got, c.want)
		}
	}
	if got := fmtDay(now); got != "vie 11 dic" {
		t.Errorf("fmtDay = %q, quiero \"vie 11 dic\"", got)
	}
}

func TestBuildThemeResolution(t *testing.T) {
	cases := []struct {
		mode    string
		lightOS bool
		dark    bool
	}{
		{"dark", true, true},
		{"light", false, false},
		{"auto", true, false},
		{"auto", false, true},
		{"", false, true},
	}
	for _, c := range cases {
		m := Build(Inputs{ThemeMode: c.mode, LightOS: c.lightOS, Status: "ok"})
		if m.Dark != c.dark {
			t.Errorf("Build(mode=%q lightOS=%v).Dark = %v, quiero %v", c.mode, c.lightOS, m.Dark, c.dark)
		}
	}
}

func TestBuildLimits(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)
	r5 := now.Add(3*time.Hour + 12*time.Minute)
	r7 := now.Add(62 * time.Hour)
	usage := &api.Usage{
		FiveHour: &api.Bucket{Utilization: 56, ResetsAt: &r5},
		SevenDay: &api.Bucket{Utilization: 80, ResetsAt: &r7},
		Limits: []api.Limit{
			{Kind: api.KindSession, Percent: 56, ResetsAt: &r5, Active: true},
			{Kind: api.KindWeeklyAll, Percent: 80, ResetsAt: &r7},
			{Kind: api.KindWeeklyScoped, Scope: "Fable", Percent: 93, ResetsAt: &r7, AllowancePct: 50, WeeklyPct: 46},
			{Kind: "algo_nuevo", Percent: 5},
		},
		Surfaces:   []api.Surface{{Key: "claude_code", Name: "Claude Code", Percent: 88, OfLimit: 70}, {Key: "other", Name: "Other", Percent: 12}},
		WarnAt:     75,
		CriticalAt: 90,
	}
	m := Build(Inputs{Now: now, Usage: usage, ThemeMode: "dark", Status: "ok"})

	if len(m.Limits) != 3 {
		t.Fatalf("len(Limits) = %d, quiero 3 (los tipos desconocidos se omiten)", len(m.Limits))
	}
	s := limitOf(m, api.KindSession)
	if s.Pct != 56 || s.Level != LevelOK || s.Short != "en 3 h 12 min" || !strings.HasSuffix(s.Reset, "· 15:12") {
		t.Errorf("sesión = %+v", *s)
	}
	// Quedan 3 h 12 min de 5 h: ha pasado el 36 % de la ventana.
	if s.Pace < 0.35 || s.Pace > 0.37 {
		t.Errorf("ritmo de la sesión = %v, quiero ~0,36", s.Pace)
	}
	if s.Note != "A este ritmo se agota antes del reinicio" {
		t.Errorf("nota de la sesión = %q", s.Note)
	}
	w := limitOf(m, api.KindWeeklyAll)
	if w.Pct != 80 || w.Level != LevelWarn || w.Short != "en 2 d 14 h" || !strings.Contains(w.Reset, "lun 14 dic 02:00") {
		t.Errorf("semana = %+v", *w)
	}
	f := limitOf(m, api.KindWeeklyScoped)
	if f.Title != "Semana · Fable" || f.Level != LevelCritical || f.Caption != "Hasta el 50 % de la semana" {
		t.Errorf("límite por modelo = %+v", *f)
	}
	if m.Pill.Pct != 56 || m.Pill.Left != "3 h 12 m" || !m.Pill.Live || !m.Pill.Has {
		t.Errorf("pastilla = %+v", m.Pill)
	}
	if len(m.Surfaces) != 2 || m.Surfaces[0].Pct != "88 %" || m.Surfaces[1].Name != "Otros" {
		t.Errorf("superficies = %+v", m.Surfaces)
	}
	if m.KPIs[0].Value != "56 %" || m.KPIs[1].Value != "80 %" || m.KPIs[1].Hint != "reinicio en 2 d 14 h" {
		t.Errorf("tarjetas del plan = %+v", m.KPIs[:2])
	}
}

// Readings cached by a version that did not store the limit list only carry
// the two windows: the limits are derived from them.
func TestBuildLimitsFromBareWindows(t *testing.T) {
	now := time.Now()
	r5 := now.Add(time.Hour)
	m := Build(Inputs{Now: now, Usage: &api.Usage{
		FiveHour: &api.Bucket{Utilization: 12, ResetsAt: &r5},
		SevenDay: &api.Bucket{Utilization: 30},
	}})
	if len(m.Limits) != 2 || m.Limits[0].Kind != api.KindSession || m.Limits[1].Pct != 30 {
		t.Errorf("límites = %+v", m.Limits)
	}
	if m.Limits[1].Pace != -1 || m.Limits[1].Reset != "" {
		t.Errorf("sin resets_at no hay ritmo ni cuenta atrás: %+v", m.Limits[1])
	}
}

func demoStats(now time.Time, days int) *history.Stats {
	s := history.NewScanner()
	s.LoadDemo(now)
	return s.Stats(history.Query{Now: now, Days: days, WeekStart: now.AddDate(0, 0, -3)})
}

func TestBuildHistory(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 30, 0, 0, time.Local)
	for _, days := range []int{7, 30, 90} {
		h := demoStats(now, days)
		m := Build(Inputs{Now: now, Hist: h, RangeDays: days, Status: "ok"})
		if !m.HasHist {
			t.Fatal("HasHist debe ser true con el historial leído")
		}

		// Las columnas del gráfico suman el total del rango, parte a parte.
		var sum int64
		for _, c := range m.Trend.Cols {
			var parts int64
			for _, p := range c.Parts {
				parts += p
			}
			if parts != c.Total {
				t.Fatalf("%d días: la columna %q suma %d y dice %d", days, c.Title, parts, c.Total)
			}
			if len(c.Parts) != len(m.Trend.Legend) || len(c.Texts) != len(c.Parts) {
				t.Fatalf("%d días: columna con %d partes para %d series", days, len(c.Parts), len(m.Trend.Legend))
			}
			if c.Total > m.Trend.Max {
				t.Errorf("%d días: columna (%d) por encima de la escala (%d)", days, c.Total, m.Trend.Max)
			}
			sum += c.Total
		}
		if sum != h.Total.Total() {
			t.Errorf("%d días: el gráfico suma %d, el rango %d", days, sum, h.Total.Total())
		}
		ticks := 0
		for _, c := range m.Trend.Cols {
			if c.Tick != "" {
				ticks++
			}
		}
		if ticks < 5 || ticks > 10 {
			t.Errorf("%d días: %d etiquetas en el eje, quiero entre 5 y 10", days, ticks)
		}

		var share float64
		for _, r := range m.Models {
			share += r.Share
		}
		if share < 0.999 || share > 1.001 {
			t.Errorf("%d días: las cuotas por modelo suman %v", days, share)
		}
		share = 0
		for _, r := range m.Projects {
			share += r.Share
		}
		if share < 0.999 || share > 1.001 {
			t.Errorf("%d días: las cuotas por proyecto suman %v", days, share)
		}
		if len(m.Sessions) != h.SessionCount || len(m.Sessions) == 0 {
			t.Errorf("%d días: %d filas de sesión para %d sesiones", days, len(m.Sessions), h.SessionCount)
		}
		if len(m.Activity.Days) != 90 || len(m.Activity.Kinds) != 4 || len(m.Activity.Stats) != 5 {
			t.Errorf("%d días: actividad incompleta: %d días, %d tipos, %d cifras",
				days, len(m.Activity.Days), len(m.Activity.Kinds), len(m.Activity.Stats))
		}
		if m.RangeLabel != "Últimos "+FmtInt(int64(days))+" días" {
			t.Errorf("RangeLabel = %q", m.RangeLabel)
		}
	}
}

func TestBuildTodayCards(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 30, 0, 0, time.Local)
	h := demoStats(now, 30)
	m := Build(Inputs{Now: now, Hist: h, RangeDays: 30})
	tokens, prompts := m.KPIs[2], m.KPIs[3]
	if tokens.Value != FmtTokens(h.Today().Total()) || len(tokens.Spark) != 14 {
		t.Errorf("tokens hoy = %+v", tokens)
	}
	if tokens.Delta == "" || tokens.Hint != "vs. ayer a esta hora" {
		t.Errorf("la tarjeta de tokens debe comparar con ayer: %+v", tokens)
	}
	if prompts.Value != FmtInt(h.Today().Prompts) || !strings.Contains(prompts.Hint, "ayer") {
		t.Errorf("prompts hoy = %+v", prompts)
	}
	if len(m.KPIs[0].Spark) != 12 || len(m.KPIs[1].Spark) != 7 {
		t.Errorf("minigráficos del plan: %d y %d barras", len(m.KPIs[0].Spark), len(m.KPIs[1].Spark))
	}
}

func TestBuildStreakLabels(t *testing.T) {
	cases := []struct {
		days   int
		capped bool
		want   string
	}{
		{0, false, "0 días"},
		{1, false, "1 día"},
		{5, false, "5 días"},
		{89, true, "89+ días"},
	}
	for _, c := range cases {
		h := &history.Stats{ScannedAt: time.Now(), Streak: c.days, StreakCapped: c.capped, Days: 30}
		m := Build(Inputs{Hist: h, ThemeMode: "dark", Status: "ok"})
		if got := m.Activity.Stats[0].Value; got != c.want {
			t.Errorf("racha(%d, %v) = %q, quiero %q", c.days, c.capped, got, c.want)
		}
	}
}
