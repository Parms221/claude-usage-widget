package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// line builds one assistant transcript line like Claude Code writes them.
func line(ts time.Time, msgID, model string, tokens int64) string {
	return fmt.Sprintf(
		`{"parentUuid":"x","type":"assistant","timestamp":%q,"requestId":"req-%s","cwd":"C:\\dev\\app","message":{"id":%q,"model":%q,"usage":{"input_tokens":%d,"output_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}}`,
		ts.UTC().Format(time.RFC3339Nano), msgID, msgID, model, tokens)
}

func prompt(ts time.Time, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":%q,"cwd":"C:\\dev\\app","message":{"role":"user","content":%q}}`,
		ts.UTC().Format(time.RFC3339Nano), text)
}

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func scanner(root string) *Scanner {
	s := NewScanner()
	s.Root = root
	return s
}

func modelTotal(st *Stats, id string) int64 {
	for _, m := range st.Models {
		if m.ID == id {
			return m.Total()
		}
	}
	return 0
}

// noon keeps the fixtures away from midnight so "today" and "yesterday" do
// not depend on when the test runs.
func noon() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 12, 30, 0, 0, time.Local)
}

func TestRefreshAggregatesAndDedupes(t *testing.T) {
	root := t.TempDir()
	now := noon()
	tToday := now.Add(-30 * time.Minute)
	tYesterday := now.AddDate(0, 0, -1)
	tOld := now.AddDate(0, 0, -8) // dentro del escaneo, fuera de la semana del plan

	dup := line(tToday, "m1", "claude-opus-4-6", 100)
	write(t, filepath.Join(root, "proj", "a.jsonl"),
		dup,
		line(tYesterday, "m2", "claude-sonnet-4-5", 50),
		line(tOld, "m3", "claude-opus-4-6", 999),
		`{"type":"assistant","timestamp":"2026-01-01T00:00:00Z","message":{"id":"x","model":"<synthetic>","usage":{"input_tokens":5}}}`,
		"esto no es json",
	)
	// b.jsonl repite m1 (sesión continuada) y aporta m4.
	write(t, filepath.Join(root, "proj", "b.jsonl"),
		dup,
		line(tToday, "m4", "claude-opus-4-6", 25),
	)

	s := scanner(root)
	if _, err := s.Refresh(15); err != nil {
		t.Fatal(err)
	}
	st := s.Stats(Query{Now: now, Days: 7, WeekStart: now.AddDate(0, 0, -7)})

	if got := modelTotal(st, "claude-opus-4-6"); got != 125 {
		t.Errorf("opus (7 d) = %d, quiero 125 (m1 deduplicado, m3 fuera del rango)", got)
	}
	if got := modelTotal(st, "claude-sonnet-4-5"); got != 50 {
		t.Errorf("sonnet = %d, quiero 50", got)
	}
	if got := st.WeekModels["claude-opus-4-6"]; got != 125 {
		t.Errorf("opus en la semana del plan = %d, quiero 125", got)
	}
	if got := st.Total.Total(); got != 175 {
		t.Errorf("total del rango = %d, quiero 175", got)
	}
	if got := st.Today().Total(); got != 125 {
		t.Errorf("hoy = %d, quiero 125", got)
	}
	if got := st.Yesterday().Total(); got != 50 {
		t.Errorf("ayer = %d, quiero 50", got)
	}
	if st.Streak != 2 || st.StreakCapped {
		t.Errorf("racha = %d (capped=%v), quiero 2", st.Streak, st.StreakCapped)
	}
	if st.ScannedFiles != 2 || st.SessionCount != 2 || st.ActiveDays != 2 {
		t.Errorf("archivos=%d sesiones=%d días activos=%d, quiero 2/2/2",
			st.ScannedFiles, st.SessionCount, st.ActiveDays)
	}
	if len(st.Daily) != 15 || len(st.Series) != 28 {
		t.Errorf("len(Daily)=%d len(Series)=%d, quiero 15 y 28", len(st.Daily), len(st.Series))
	}
	var series int64
	for _, p := range st.Series {
		series += p.Total()
	}
	if series != 175 {
		t.Errorf("la serie suma %d, quiero 175", series)
	}
	if st.Hourly[47]+st.Hourly[46] != 125 || st.Hourly[47-24]+st.Hourly[46-24] != 50 {
		t.Errorf("por hora = %v, quiero 125 en las dos últimas y 50 un día antes", st.Hourly)
	}

	// Con un rango más largo entra también el mensaje antiguo.
	if got := s.Stats(Query{Now: now, Days: 15}).Total.Total(); got != 1174 {
		t.Errorf("total a 15 días = %d, quiero 1174", got)
	}
}

func TestRefreshIsIncremental(t *testing.T) {
	root := t.TempDir()
	now := noon()
	path := filepath.Join(root, "proj", "a.jsonl")
	l1 := line(now, "m1", "claude-opus-4-6", 100)
	write(t, path, l1)

	s := scanner(root)
	if changed, _ := s.Refresh(15); changed != 1 {
		t.Fatalf("primer escaneo: changed = %d, quiero 1", changed)
	}
	if changed, _ := s.Refresh(15); changed != 0 {
		t.Errorf("sin cambios en disco: changed = %d, quiero 0", changed)
	}

	// El archivo crece con una línea completa y otra a medio escribir: la
	// incompleta no cuenta ni se pierde.
	l2 := line(now, "m2", "claude-opus-4-6", 40)
	l3 := line(now, "m3", "claude-opus-4-6", 7)
	if err := os.WriteFile(path, []byte(l1+"\n"+l2+"\n"+l3[:len(l3)/2]), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Refresh(15)
	if got := s.Stats(Query{Now: now, Days: 7}).Total.Total(); got != 140 {
		t.Errorf("tras crecer = %d, quiero 140", got)
	}
	write(t, path, l1, l2, l3)
	s.Refresh(15)
	st := s.Stats(Query{Now: now, Days: 7})
	if got := st.Total.Total(); got != 147 {
		t.Errorf("con la línea completa = %d, quiero 147", got)
	}
	if st.Total.Msgs != 3 {
		t.Errorf("mensajes = %d, quiero 3", st.Total.Msgs)
	}

	// Un archivo reescrito más corto se vuelve a leer desde cero.
	write(t, path, l2)
	s.Refresh(15)
	if got := s.Stats(Query{Now: now, Days: 7}).Total.Total(); got != 40 {
		t.Errorf("tras truncar = %d, quiero 40", got)
	}

	// Y al borrarlo, sus mensajes quedan libres para otro archivo.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "proj", "b.jsonl"), l2)
	s.Refresh(15)
	if got := s.Stats(Query{Now: now, Days: 7}).Total.Total(); got != 40 {
		t.Errorf("tras mover el mensaje a otro archivo = %d, quiero 40", got)
	}
}

// The CLI logs one line per content block of a response; the usage on those
// lines grows and only the final figures count.
func TestRepeatedBlocksCountTheLargestUsage(t *testing.T) {
	root := t.TempDir()
	now := noon()
	block := func(out int64) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"requestId":"r1","message":{"id":"m1","model":"claude-opus-4-6","usage":{"input_tokens":10,"output_tokens":%d}}}`,
			now.UTC().Format(time.RFC3339Nano), out)
	}
	write(t, filepath.Join(root, "p", "a.jsonl"), block(5), block(5), block(120))

	s := scanner(root)
	s.Refresh(15)
	st := s.Stats(Query{Now: now, Days: 7})
	if st.Total.In != 10 || st.Total.Out != 120 || st.Total.Msgs != 1 {
		t.Errorf("in=%d out=%d msgs=%d, quiero 10/120/1", st.Total.In, st.Total.Out, st.Total.Msgs)
	}
}

func TestPromptsTitlesAndSubagents(t *testing.T) {
	root := t.TempDir()
	now := noon()
	ts := now.UTC().Format(time.RFC3339Nano)
	session := filepath.Join(root, "C--dev-app", "sess-1.jsonl")
	write(t, session,
		prompt(now, "arregla el bug del login"),
		prompt(now, "<command-name>/clear</command-name>"), // envoltorio inyectado
		`{"type":"user","timestamp":"`+ts+`","message":{"content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"user","isMeta":true,"timestamp":"`+ts+`","message":{"content":"meta"}}`,
		`{"type":"user","turnOrigin":"task_notification","timestamp":"`+ts+`","message":{"content":"aviso"}}`,
		`{"type":"user","timestamp":"`+ts+`","message":{"content":[{"type":"text","text":"y añade un test"}]}}`,
		line(now, "m1", "claude-opus-4-6", 100),
		`{"type":"ai-title","aiTitle":"Arreglo del login"}`,
	)
	// El subagente cuelga de la sesión y gasta en otro modelo.
	sub := `{"type":"assistant","isSidechain":true,"timestamp":"` + ts + `","requestId":"r9","message":{"id":"s1","model":"claude-haiku-4-5","usage":{"input_tokens":30}}}`
	write(t, filepath.Join(root, "C--dev-app", "sess-1", "subagents", "agent-a.jsonl"),
		`{"type":"user","isSidechain":true,"timestamp":"`+ts+`","message":{"content":"tarea delegada"}}`,
		sub,
	)

	s := scanner(root)
	s.Refresh(15)
	st := s.Stats(Query{Now: now, Days: 7})

	if st.Prompts != 2 {
		t.Errorf("prompts = %d, quiero 2 (sólo lo que escribió la persona)", st.Prompts)
	}
	if len(st.Sessions) != 1 {
		t.Fatalf("sesiones = %d, quiero 1 (el subagente pertenece a la suya)", len(st.Sessions))
	}
	se := st.Sessions[0]
	if se.ID != "sess-1" || se.Title != "Arreglo del login" || se.Project != "app" {
		t.Errorf("sesión = %+v", se)
	}
	if se.Total() != 130 || se.Side != 30 || se.Prompts != 2 || se.TopModel != "claude-opus-4-6" {
		t.Errorf("sesión: total=%d side=%d prompts=%d top=%q", se.Total(), se.Side, se.Prompts, se.TopModel)
	}
	if len(st.Projects) != 1 || st.Projects[0].Name != "app" || st.Projects[0].Sessions != 1 {
		t.Errorf("proyectos = %+v", st.Projects)
	}

	// Un título puesto a mano gana al generado.
	write(t, session,
		line(now, "m1", "claude-opus-4-6", 100),
		`{"type":"custom-title","customTitle":"Login"}`,
		`{"type":"ai-title","aiTitle":"Otro título"}`,
	)
	s2 := scanner(root)
	s2.Refresh(15)
	if got := s2.Stats(Query{Now: now, Days: 7}).Sessions[0].Title; got != "Login" {
		t.Errorf("título = %q, quiero el personalizado", got)
	}
}

func TestResolveProject(t *testing.T) {
	home := `C:\Users\ana`
	cases := []struct {
		folder, cwd string
		key, name   string
	}{
		{"C--dev-app", `C:\dev\app`, `c:/dev/app`, "app"},
		{"C--dev-app", `C:\dev\app\`, `c:/dev/app`, "app"},
		{"x", `C:\dev\app\.claude\worktrees\fix-1`, `c:/dev/app`, "app"},
		{"x", `C:\Users\ana\AppData\Local\Temp\scratch-workspaces\9f2`, "scratch", scratchName},
		{"x", "/home/ana/src/tool", "/home/ana/src/tool", "tool"},
		{"C--Users-ana-Projects-web", "", "folder:C--Users-ana-Projects-web", "Projects-web"},
		{"", "", "folder:", "Desconocido"},
	}
	for _, c := range cases {
		got := resolveProject(c.folder, c.cwd, home)
		if got.key != c.key || got.name != c.name {
			t.Errorf("resolveProject(%q, %q) = %q/%q, quiero %q/%q", c.folder, c.cwd, got.key, got.name, c.key, c.name)
		}
	}
}

func TestDisplayDir(t *testing.T) {
	home := `C:\Users\ana`
	cases := map[string]string{
		"C:/Users/ana/Projects/web": `~\Projects`,
		"c:/users/ANA/web":          "~",
		"C:/Users/anabel/web":       `C:\Users\anabel`,
		"C:/dev/app":                `C:\dev`,
		"C:/app":                    `C:\`,
		"/home/ana/src/tool":        "~/src",
		"/home/ana/tool":            "~",
		"/srv/tool":                 "/srv",
		"/tool":                     "/",
	}
	for in, want := range cases {
		if got := displayDir(in, home); got != want {
			t.Errorf("displayDir(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestActiveTimeIgnoresPauses(t *testing.T) {
	root := t.TempDir()
	t0 := noon().Add(-3 * time.Hour)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	write(t, filepath.Join(root, "C--dev-app", "sess-1.jsonl"),
		prompt(at(0), "empieza"),
		line(at(2*time.Minute), "m1", "claude-opus-4-6", 10),
		line(at(3*time.Minute), "m2", "claude-opus-4-6", 10),
		// Media hora fuera: no cuenta.
		prompt(at(33*time.Minute), "sigue"),
		line(at(34*time.Minute), "m3", "claude-opus-4-6", 10),
	)
	s := scanner(root)
	s.Refresh(15)
	st := s.Stats(Query{Now: noon(), Days: 7})
	if len(st.Sessions) != 1 {
		t.Fatalf("sesiones = %d", len(st.Sessions))
	}
	if got := st.Sessions[0].Active; got != 4*time.Minute {
		t.Errorf("tiempo activo = %v, quiero 4m (2+1 antes de la pausa, 1 después)", got)
	}

	// Lo añadido después se suma a partir del último evento ya contado.
	appendTo(t, filepath.Join(root, "C--dev-app", "sess-1.jsonl"), line(at(36*time.Minute), "m4", "claude-opus-4-6", 10))
	s.Refresh(15)
	if got := s.Stats(Query{Now: noon(), Days: 7}).Sessions[0].Active; got != 6*time.Minute {
		t.Errorf("tiempo activo tras añadir = %v, quiero 6m", got)
	}
}

func TestIdentify(t *testing.T) {
	root := filepath.Join("r", "projects")
	cases := []struct{ rel, session, project string }{
		{filepath.Join("proj", "abc.jsonl"), "abc", "proj"},
		{filepath.Join("proj", "abc", "subagents", "agent-1.jsonl"), "abc", "proj"},
		{"suelto.jsonl", "suelto", ""},
	}
	for _, c := range cases {
		s, p := identify(root, filepath.Join(root, c.rel))
		if s != c.session || p != c.project {
			t.Errorf("identify(%q) = %q/%q, quiero %q/%q", c.rel, s, p, c.session, c.project)
		}
	}
}

func TestDiskCacheAvoidsReparsing(t *testing.T) {
	root := t.TempDir()
	now := noon()
	write(t, filepath.Join(root, "p", "a.jsonl"), line(now, "m1", "claude-opus-4-6", 100), prompt(now, "hola"))
	cache := filepath.Join(t.TempDir(), "history.cache")

	s := scanner(root)
	s.CachePath = cache
	if changed, _ := s.Refresh(15); changed != 1 {
		t.Fatalf("changed = %d, quiero 1", changed)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("no se escribió la caché: %v", err)
	}

	s2 := scanner(root)
	s2.CachePath = cache
	if changed, _ := s2.Refresh(15); changed != 0 {
		t.Errorf("con caché válida changed = %d, quiero 0", changed)
	}
	st := s2.Stats(Query{Now: now, Days: 7})
	if st.Total.Total() != 100 || st.Prompts != 1 {
		t.Errorf("desde caché: total=%d prompts=%d, quiero 100/1", st.Total.Total(), st.Prompts)
	}

	// Una caché corrupta sólo significa volver a escanear.
	if err := os.WriteFile(cache, []byte("basura"), 0o644); err != nil {
		t.Fatal(err)
	}
	s3 := scanner(root)
	s3.CachePath = cache
	if changed, _ := s3.Refresh(15); changed != 1 {
		t.Errorf("con caché corrupta changed = %d, quiero 1", changed)
	}
}

func TestSeriesStep(t *testing.T) {
	for days, want := range map[int]int{7: 28, 30: 30, 90: 45} {
		st := NewScanner().Stats(Query{Now: noon(), Days: days})
		if len(st.Series) != want {
			t.Errorf("rango de %d días: %d columnas, quiero %d", days, len(st.Series), want)
		}
		if got := st.Series[len(st.Series)-1].Start; !got.Before(midnight(noon()).AddDate(0, 0, 1)) {
			t.Errorf("rango de %d días: la última columna empieza después de hoy (%v)", days, got)
		}
	}
}

func TestDemoDataIsPlausible(t *testing.T) {
	now := noon()
	s := NewScanner()
	s.LoadDemo(now)
	if changed, err := s.Refresh(90); changed != 0 || err != nil {
		t.Errorf("en modo demo Refresh no debe tocar el disco: %d, %v", changed, err)
	}
	st := s.Stats(Query{Now: now, Days: 30})
	if st.Total.Total() == 0 || len(st.Models) < 3 || len(st.Projects) < 4 || st.Prompts == 0 {
		t.Errorf("demo vacía: total=%d modelos=%d proyectos=%d prompts=%d",
			st.Total.Total(), len(st.Models), len(st.Projects), st.Prompts)
	}
	if st.Today().Total() == 0 {
		t.Error("la demo debe tener uso hoy")
	}
	if st.Streak < 2 || st.StreakCapped {
		t.Errorf("racha demo = %d (capped=%v)", st.Streak, st.StreakCapped)
	}
	for _, d := range st.Daily {
		if d.Date.After(now) {
			t.Errorf("día en el futuro: %v", d.Date)
		}
	}
}
