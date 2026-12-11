// Package d2d is a minimal pure-Go binding of the Direct2D and DirectWrite
// calls the widget draws with, plus a small SVG path parser for the icons.
package d2d

import (
	"fmt"
	"strconv"
)

// Seg is one drawing command of a flattened SVG path, in absolute
// coordinates. Kind is 'M' (move, starts a figure), 'L' (line), 'C' (cubic
// Bézier: P1, P2 are the control points, P the end point) or 'Z' (close).
type Seg struct {
	Kind   byte
	P1, P2 Point
	P      Point
}

// Point is a D2D1_POINT_2F.
type Point struct{ X, Y float32 }

// ParseSVGPath turns the "d" attribute of an SVG <path> into absolute
// segments. It understands the commands icon paths are made of — M, L, H, V,
// C, S, Z in both cases — including the compact number syntax
// ("4.7-2.6.079" is three numbers).
func ParseSVGPath(d string) ([]Seg, error) {
	var (
		segs       []Seg
		cur, start Point
		lastCtl    Point // second control point of the previous C/S
		lastCubic  bool
		cmd        byte
		i          int
	)
	skip := func() {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
	}
	num := func() (float32, error) {
		skip()
		j := i
		if j < len(d) && (d[j] == '-' || d[j] == '+') {
			j++
		}
		dot := false
		for j < len(d) {
			c := d[j]
			if c >= '0' && c <= '9' {
				j++
				continue
			}
			if c == '.' && !dot {
				dot = true
				j++
				continue
			}
			if (c == 'e' || c == 'E') && j+1 < len(d) {
				j++
				if d[j] == '-' || d[j] == '+' {
					j++
				}
				continue
			}
			break
		}
		if j == i {
			return 0, fmt.Errorf("svg path: número esperado en %d", i)
		}
		f, err := strconv.ParseFloat(d[i:j], 32)
		if err != nil {
			return 0, fmt.Errorf("svg path: %q: %w", d[i:j], err)
		}
		i = j
		return float32(f), nil
	}
	pair := func(rel bool) (Point, error) {
		x, err := num()
		if err != nil {
			return Point{}, err
		}
		y, err := num()
		if err != nil {
			return Point{}, err
		}
		if rel {
			return Point{cur.X + x, cur.Y + y}, nil
		}
		return Point{x, y}, nil
	}
	isCmd := func(c byte) bool {
		switch c {
		case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v', 'C', 'c', 'S', 's', 'Z', 'z':
			return true
		}
		return false
	}

	for {
		skip()
		if i >= len(d) {
			break
		}
		if isCmd(d[i]) {
			cmd = d[i]
			i++
		} else if cmd == 0 {
			return nil, fmt.Errorf("svg path: comando esperado en %d", i)
		}
		rel := cmd >= 'a'
		switch cmd {
		case 'M', 'm':
			p, err := pair(rel)
			if err != nil {
				return nil, err
			}
			cur, start = p, p
			segs = append(segs, Seg{Kind: 'M', P: p})
			// Extra coordinate pairs after a moveto are implicit linetos.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			lastCubic = false
		case 'L', 'l':
			p, err := pair(rel)
			if err != nil {
				return nil, err
			}
			cur = p
			segs = append(segs, Seg{Kind: 'L', P: p})
			lastCubic = false
		case 'H', 'h':
			x, err := num()
			if err != nil {
				return nil, err
			}
			if rel {
				x += cur.X
			}
			cur.X = x
			segs = append(segs, Seg{Kind: 'L', P: cur})
			lastCubic = false
		case 'V', 'v':
			y, err := num()
			if err != nil {
				return nil, err
			}
			if rel {
				y += cur.Y
			}
			cur.Y = y
			segs = append(segs, Seg{Kind: 'L', P: cur})
			lastCubic = false
		case 'C', 'c':
			p1, err := pair(rel)
			if err != nil {
				return nil, err
			}
			p2, err := pair(rel)
			if err != nil {
				return nil, err
			}
			p, err := pair(rel)
			if err != nil {
				return nil, err
			}
			segs = append(segs, Seg{Kind: 'C', P1: p1, P2: p2, P: p})
			cur, lastCtl, lastCubic = p, p2, true
		case 'S', 's':
			p2, err := pair(rel)
			if err != nil {
				return nil, err
			}
			p, err := pair(rel)
			if err != nil {
				return nil, err
			}
			p1 := cur // without a previous cubic the first control is the current point
			if lastCubic {
				p1 = Point{2*cur.X - lastCtl.X, 2*cur.Y - lastCtl.Y}
			}
			segs = append(segs, Seg{Kind: 'C', P1: p1, P2: p2, P: p})
			cur, lastCtl, lastCubic = p, p2, true
		case 'Z', 'z':
			segs = append(segs, Seg{Kind: 'Z'})
			cur = start
			lastCubic = false
			cmd = 0 // a number right after Z is malformed
		}
	}
	return segs, nil
}
