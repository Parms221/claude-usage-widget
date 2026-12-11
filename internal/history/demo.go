package history

import (
	"fmt"
	"math/rand"
	"time"
)

// LoadDemo replaces the aggregates with synthetic, deterministic data, so the
// dashboard can be shown (screenshots, UI work) without reading anybody's
// transcripts. A scanner in demo mode never touches the disk again.
func (s *Scanner) LoadDemo(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	const days = 90
	s.demo, s.loaded = true, true
	s.files = map[string]*fileAgg{}
	s.seen = map[uint64]struct{}{}
	s.scannedAt, s.scanDays = now, days

	rng := rand.New(rand.NewSource(11))
	projects := []struct {
		cwd    string
		weight int
		titles []string
	}{
		{`C:\dev\atlas-api`, 34, []string{
			"Migrar el servicio de pagos a colas", "Corregir la paginación del listado de pedidos",
			"Añadir límites de tasa por cliente", "Refactor del cliente HTTP con reintentos",
			"Investigar la fuga de memoria del worker", "Endpoint de exportación a CSV"}},
		{`C:\dev\atlas-web`, 24, []string{
			"Rediseño del panel de facturación", "Modo oscuro en la tabla de clientes",
			"Corregir el salto del gráfico al cargar", "Formulario de alta con validación",
			"Mejorar el tiempo de carga inicial"}},
		{`C:\dev\ledger-etl`, 18, []string{
			"Carga incremental de la tabla de ventas", "Validar duplicados en la ingesta diaria",
			"Particionar por fecha el histórico", "Informe de calidad de datos"}},
		{`C:\dev\infra`, 11, []string{
			"Pipeline de despliegue por entornos", "Alertas de latencia del balanceador",
			"Rotación automática de certificados"}},
		{`C:\dev\notas`, 6, []string{"Resumen de la reunión de arquitectura", "Borrador de la guía de onboarding"}},
		{`C:\Users\demo\AppData\Local\Temp\scratch-workspaces\a1`, 7, []string{
			"Comparar dos librerías de colas", "Explicar un plan de consulta SQL", "Ideas para nombrar el proyecto"}},
	}
	models := []struct {
		id     string
		weight int
	}{
		{"claude-fable-5-2", 46}, {"claude-opus-5-5", 27}, {"claude-sonnet-5-5", 19}, {"claude-haiku-5-5", 8},
	}
	pick := func(weights []int) int {
		total := 0
		for _, w := range weights {
			total += w
		}
		n := rng.Intn(total)
		for i, w := range weights {
			if n < w {
				return i
			}
			n -= w
		}
		return 0
	}
	var projWeights, modelWeights []int
	for _, p := range projects {
		projWeights = append(projWeights, p.weight)
	}
	for _, m := range models {
		modelWeights = append(modelWeights, m.weight)
	}

	today := midnight(now)
	nowHour := now.Unix() / 3600
	seq := 0
	for ago := days - 1; ago >= 0; ago-- {
		date := today.AddDate(0, 0, -ago)
		sessions := 3 + rng.Intn(5)
		switch date.Weekday() {
		case time.Saturday, time.Sunday:
			sessions = rng.Intn(3)
		}
		if ago == 23 || ago == 24 || ago == 52 {
			sessions = 0 // a few days off, so the streak is not the whole window
		}
		if ago == 0 && sessions < 3 {
			sessions = 3
		}
		// Usage grows slowly over the quarter.
		ramp := 0.55 + 0.45*float64(days-ago)/days

		for n := 0; n < sessions; n++ {
			p := projects[pick(projWeights)]
			model := models[pick(modelWeights)].id
			start := 8 + rng.Intn(11) // 08:00–18:59
			if rng.Intn(6) == 0 {
				start = 19 + rng.Intn(4) // the occasional late session
			}
			hours := 1 + rng.Intn(4)
			seq++
			agg := &fileAgg{
				Session:   fmt.Sprintf("demo-%04d", seq),
				Project:   encodeDir(p.cwd),
				Cwd:       p.cwd,
				Title:     p.titles[rng.Intn(len(p.titles))],
				TitleRank: 2,
			}
			for h := 0; h < hours && start+h < 24; h++ {
				at := date.Add(time.Duration(start+h) * time.Hour)
				hour := at.Unix() / 3600
				if hour > nowHour {
					break
				}
				msgs := int64(float64(6+rng.Intn(34)) * ramp)
				if msgs < 1 {
					msgs = 1
				}
				cell := Cell{Msgs: msgs, Tokens: Tokens{
					In:         msgs * int64(40+rng.Intn(260)),
					Out:        msgs * int64(500+rng.Intn(1400)),
					CacheWrite: msgs * int64(2500+rng.Intn(6500)),
					CacheRead:  msgs * int64(60_000+rng.Intn(120_000)),
				}}
				agg.addCell(bucketKey{hour, model, false}, cell)
				if rng.Intn(3) == 0 { // subagents run on a cheaper model
					side := models[2+rng.Intn(2)].id
					sm := 1 + msgs/3
					agg.addCell(bucketKey{hour, side, true}, Cell{Msgs: sm, Tokens: Tokens{
						In:         sm * int64(30+rng.Intn(120)),
						Out:        sm * int64(300+rng.Intn(700)),
						CacheWrite: sm * int64(1500+rng.Intn(3000)),
						CacheRead:  sm * int64(20_000+rng.Intn(50_000)),
					}})
				}
				for i := 1 + rng.Intn(5); i > 0; i-- {
					agg.addPrompt(hour)
				}
				sec := at.Unix() + int64(rng.Intn(3000))
				if sec > now.Unix() {
					sec = now.Unix() - int64(rng.Intn(2400))
				}
				if sec < at.Unix() {
					sec = at.Unix()
				}
				if agg.First == 0 {
					agg.First = at.Unix()
				}
				agg.Last = sec
				agg.Active += min(3300, 240+msgs*50)
			}
			if len(agg.Buckets) > 0 {
				s.files[agg.Session] = agg
			}
		}
	}
}
