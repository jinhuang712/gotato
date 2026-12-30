package scenes

import (
	"math"
	"strings"
)

// The scenes of the night and of what flies.

func night(f *Field, t int) {
	for x := -f.half; x <= f.half; x += 3 {
		f.put(x, int(scatter(x)*6), pick([]byte{strong, faint, faint, faint}, t/3+x))
	}
	f.hills(func(x int) int { return 3 + wave(x, 1.4, 0.42, 0) }, middle)
	f.hills(func(x int) int { return 1 + round(0.9+math.Sin(float64(x)*0.3+2)) }, strong)
	f.sprite(2, 0, "ooooooo", "o.333oo", "o333ooo", "o33oooo", "o333ooo", "oo333oo")
	if flight := mod(t, 34); flight < 6 {
		f.sprite(-9+flight, flight, "1.", ".b")
	}
}

func balloon(f *Field, t int) {
	f.hills(func(x int) int { return 2 + wave(x, 1.2, 0.35, 1) }, faint)
	for _, start := range []int{0, 23, 46, 69, 92} {
		f.sprite(f.half+5-mod(t/2+start, max(35, 2*f.half+10)), 2+start%3, "..11.", "11111")
	}
	lift := pick([]int{0, 0, 1, 1, 2, 2, 2, 1, 1, 0}, t/3)
	f.sprite(-3, lift, "..333..", ".33233.", "3323233", "3323233", ".33233.", "..333..", "..2.2..", "...b...")
}

func rocket(f *Field, t int) {
	for x := -f.half; x <= f.half; x += 5 {
		f.put(x, int(scatter(x+7)*7), pick([]byte{middle, faint, faint}, x+t/4))
	}
	f.sprite(26, 1, "..222..", ".22222.", "1111111", ".22222.", "..222..")
	f.sprite(-31, 2, ".11.", "1111", "1111", ".11.")
	lift := max(0, min(3, round(4*math.Sin(float64(t)/8))))
	f.sprite(-2, 3-lift, "..3..", ".333.", ".3o3.", ".333.", ".333.", "33333", "3.3.3")
	if lift > 0 {
		f.sprite(-2, 10-lift, pick([][]string{{".bbb.", "..b.."}, {".b.b.", ".bbb."}}, t)...)
	}
	if lift == 1 {
		f.sprite(-7, 9, "1.11.......11.1")
	}
	f.line(ground, func(x int) byte {
		if mod(x, 13) < 4 {
			return middle
		}
		return faint
	})
}

func ufo(f *Field, t int) {
	f.along(9, 4, func(x, k int) {
		if abs(x+2) > 11 {
			f.sprite(x, 4+mod(k, 2), pine...)
		}
	})
	f.floor()
	age, lifted := mod(t, 32), 7
	if age < 22 {
		for y := 5; y < ground; y++ {
			for x := 2 - y; x <= y-2; x++ {
				f.put(x, y, faint)
			}
		}
		lifted = max(5, 7-max(0, age-8)/5)
	}
	f.sprite(-2, lifted, ".333.", "33333", ".333.")
	f.sprite(-5, 0, "....333....", "...33333...", ".333333333.", "33333333333", "..2222222..")
	f.put(-4+2*mod(t, 5), 3, blue)
}

// burst is one firework: it climbs, opens in a ring and goes out.
func burst(f *Field, x, age int, mark byte) {
	const middleRow, climb, widest = 4, 3, 5
	if age <= climb {
		f.put(x, 9-age, middle)
		return
	}
	reach := age - climb
	if reach > widest {
		return
	}
	if reach == widest {
		mark = faint
	}
	for ray := range 8 {
		sin, cos := math.Sincos(float64(ray) * math.Pi / 4)
		at := func(d int) (int, int) { return x + round(cos*float64(d)), middleRow + round(sin*float64(d)) }
		outerX, outerY := at(reach)
		f.put(outerX, outerY, mark)
		innerX, innerY := at(reach - 1)
		f.put(innerX, innerY, middle)
	}
}

func fireworks(f *Field, t int) {
	for _, b := range []struct {
		x, start int
		mark     byte
	}{{-40, 9, middle}, {-21, 4, strong}, {0, 0, blue}, {19, 12, strong}, {38, 6, middle}} {
		burst(f, b.x, mod(t+b.start, 16), b.mark)
	}
	f.hills(func(x int) int { return 1 + int(scatter(div(x, 3))*3) }, middle)
}

var (
	birdRight = []string{"..33.", "..3o2", "3333.", ".33.."}
	birdLeft  = []string{".33..", "2o3..", ".3333", "..33."}
)

// tinted is a sprite with another mark for its strong cells.
func tinted(rows []string, mark string) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = strings.ReplaceAll(row, "3", mark)
	}
	return out
}

func birds(f *Field, t int) {
	f.hills(func(x int) int { return 1 + round(0.8+0.8*math.Sin(float64(x)*0.2)) }, faint)
	f.along(span, span/2, func(x, _ int) { f.sprite(x-1, 4, "222", ".2.", ".2.", ".2.", ".2.", ".2.", ".2.") })
	for x := -f.half; x <= f.half; x++ {
		wire := 6
		if abs(mod(x, span)-span/2) < 9 {
			wire = 5
		}
		f.put(x, wire, faint)
	}
	look, back := birdRight, birdLeft
	if t/9%2 == 1 {
		look, back = birdLeft, birdRight
	}
	hop := 0
	if mod(t, 26) < 3 {
		hop = 1
	}
	f.sprite(-9, 2, birdRight...)
	f.sprite(-2, 2-hop, tinted(look, "b")...)
	f.sprite(5, 2, back...)
	for _, x := range []int{-38, -31, 30, 41} {
		f.sprite(x, 2, tinted(pick([][]string{birdRight, birdLeft}, x), "2")...)
	}
}
