package vm

import (
	"strings"
	"testing"
	"time"

	"github.com/Parms221/claude-usage-widget/internal/api"
)

func limitOf(m *Model, kind string) *Limit {
	for i := range m.Limits {
		if m.Limits[i].Kind == kind {
			return &m.Limits[i]
		}
	}
	return nil
}

func TestBuildFlagsMissingData(t *testing.T) {
	m := Build(Inputs{Status: "error", StatusMsg: "Límite de consultas · reintento en 5 min"})
	if m.HasData || m.Pill.Has {
		t.Error("sin lectura no hay datos: la pastilla debe mostrar —")
	}
	if m.UpdatedAt != "" {
		t.Errorf("UpdatedAt = %q, sin datos no hay hora que mostrar", m.UpdatedAt)
	}
	if m.StatusMsg == "" || m.StatusTitle != "Sin conexión" {
		t.Errorf("estado = %q / %q", m.StatusTitle, m.StatusMsg)
	}
	if len(m.KPIs) != 4 || m.KPIs[0].Value != "—" || m.KPIs[2].Value != "—" {
		t.Errorf("las tarjetas deben existir aunque no haya datos: %+v", m.KPIs)
	}
}

// The timestamp describes the reading, not the render: the view is rebuilt
// every 30 s while a stale reading can be hours old.
func TestBuildUpdatedAtComesFromTheReading(t *testing.T) {
	now := time.Now()
	fetched := now.Add(-3 * time.Hour)
	reset := now.Add(2 * time.Hour)
	m := Build(Inputs{
		Now:    now,
		Status: "stale",
		Usage: &api.Usage{
			FiveHour:  &api.Bucket{Utilization: 40, ResetsAt: &reset},
			FetchedAt: fetched,
		},
	})
	if !m.HasData {
		t.Fatal("con lectura cacheada HasData debe ser true")
	}
	if want := fetched.Local().Format("15:04"); m.UpdatedAt != want {
		t.Errorf("UpdatedAt = %q, quiero %q (hora de la lectura)", m.UpdatedAt, want)
	}
	if m.Pill.Pct != 40 || !m.Pill.Live || m.Pill.Left != "2 h" {
		t.Errorf("pastilla = %+v, la ventana sigue vigente y debe conservarse", m.Pill)
	}
	if m.StatusTitle != "Datos en caché" {
		t.Errorf("StatusTitle = %q", m.StatusTitle)
	}
}

// A cached reading whose window already reset must not keep showing the old
// percentage — the window rolled over while we could not poll.
func TestBuildZeroesExpiredWindows(t *testing.T) {
	now := time.Now()
	past := now.Add(-10 * time.Minute)
	m := Build(Inputs{
		Now:    now,
		Status: "stale",
		Usage: &api.Usage{
			FiveHour:  &api.Bucket{Utilization: 80, ResetsAt: &past},
			SevenDay:  &api.Bucket{Utilization: 65, ResetsAt: &past},
			FetchedAt: now.Add(-6 * time.Hour),
		},
	})
	if m.Pill.Pct != 0 || m.Pill.Live || m.Pill.Left != "" {
		t.Errorf("pastilla = %+v, la ventana de 5 h ya venció", m.Pill)
	}
	for _, kind := range []string{api.KindSession, api.KindWeeklyAll} {
		l := limitOf(m, kind)
		if l == nil {
			t.Fatalf("falta el límite %s", kind)
		}
		if l.Pct != 0 || l.Level != LevelOK || !strings.Contains(l.Reset, "reiniciada") {
			t.Errorf("%s = %+v, la ventana ya venció", kind, *l)
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Minute), now.Add(time.Minute)
	if expired(&api.Bucket{}, now) {
		t.Error("sin resets_at no se puede afirmar que venció")
	}
	if !expired(&api.Bucket{ResetsAt: &past}, now) {
		t.Error("resets_at pasado = ventana vencida")
	}
	if expired(&api.Bucket{ResetsAt: &future}, now) {
		t.Error("resets_at futuro = ventana vigente")
	}
}

func TestFmtPct(t *testing.T) {
	if got := FmtPct(42.4); got != "42 %" {
		t.Errorf("FmtPct(42.4) = %q, quiero \"42 %%\"", got)
	}
}
