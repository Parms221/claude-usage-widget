package d2d

import (
	"reflect"
	"testing"
)

func TestParseSVGPath(t *testing.T) {
	got, err := ParseSVGPath("M1 2 L3 4 h2 v-1 C1,1 2,2 3,3 s1 1 2 2 z")
	if err != nil {
		t.Fatal(err)
	}
	want := []Seg{
		{Kind: 'M', P: Point{1, 2}},
		{Kind: 'L', P: Point{3, 4}},
		{Kind: 'L', P: Point{5, 4}}, // h2
		{Kind: 'L', P: Point{5, 3}}, // v-1
		{Kind: 'C', P1: Point{1, 1}, P2: Point{2, 2}, P: Point{3, 3}},
		// s: the first control point mirrors the previous one around (3,3).
		{Kind: 'C', P1: Point{4, 4}, P2: Point{4, 4}, P: Point{5, 5}},
		{Kind: 'Z'},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("segmentos:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseSVGPathCompactNumbers(t *testing.T) {
	// Icon paths squeeze the separators out: a sign or a second dot starts
	// the next number.
	got, err := ParseSVGPath("M4.7-2.6l.079.5-1-1")
	if err != nil {
		t.Fatal(err)
	}
	want := []Seg{
		{Kind: 'M', P: Point{4.7, -2.6}},
		{Kind: 'L', P: Point{4.7 + .079, -2.6 + .5}},
		{Kind: 'L', P: Point{4.7 + .079 - 1, -2.6 + .5 - 1}}, // repeated command
	}
	if len(got) != len(want) {
		t.Fatalf("%d segmentos, quiero %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Kind != want[i].Kind || !near(got[i].P, want[i].P) {
			t.Errorf("segmento %d = %+v, quiero %+v", i, got[i], want[i])
		}
	}
}

func near(a, b Point) bool {
	const eps = 1e-4
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx > -eps && dx < eps && dy > -eps && dy < eps
}

func TestParseSVGPathImplicitLineAfterMove(t *testing.T) {
	got, err := ParseSVGPath("m1 1 2 0 0 2Z M0 0 9 9")
	if err != nil {
		t.Fatal(err)
	}
	want := []Seg{
		{Kind: 'M', P: Point{1, 1}},
		{Kind: 'L', P: Point{3, 1}},
		{Kind: 'L', P: Point{3, 3}},
		{Kind: 'Z'},
		{Kind: 'M', P: Point{0, 0}},
		{Kind: 'L', P: Point{9, 9}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("segmentos:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseSVGPathSmoothWithoutPreviousCurve(t *testing.T) {
	got, err := ParseSVGPath("M2 2 S4 4 6 2")
	if err != nil {
		t.Fatal(err)
	}
	// With no cubic before it, the first control point is the current point.
	want := Seg{Kind: 'C', P1: Point{2, 2}, P2: Point{4, 4}, P: Point{6, 2}}
	if len(got) != 2 || got[1] != want {
		t.Errorf("got %+v, quiero %+v", got, want)
	}
}

func TestParseSVGPathRejectsGarbage(t *testing.T) {
	for _, d := range []string{"1 2 3", "M1", "M1 2 L3", "M0 0 Z 5 5", "M0 0 A1 1 0 0 0 2 2", "M0 0 Lx y"} {
		if segs, err := ParseSVGPath(d); err == nil {
			t.Errorf("%q: sin error (%+v)", d, segs)
		}
	}
	if segs, err := ParseSVGPath("  "); err != nil || len(segs) != 0 {
		t.Errorf("ruta vacía: %+v, %v", segs, err)
	}
}
