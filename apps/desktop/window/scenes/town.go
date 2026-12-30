package scenes

import (
	"math"
	"strings"
)

// The scenes of what people build, and what stands on their table.

var tableThings = [][]string{
	{"..........", ".22222222.", "1111111111", ".2222222..", "1111111111"},
	{"..1.1.1...", ".1111111..", "..11111...", "..22222...", "...222...."},
	{"..........", "..........", "..222222..", ".22222222.", "1111111111"},
}

func coffee(f *Field, t int) {
	f.along(17, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-5, 5, pick(tableThings, k)...)
		}
	})
	for i := range 3 {
		for y := range 4 {
			mark := byte(faint)
			if y > 1 {
				mark = middle
			}
			f.put(-4+i*3+sway(y+i+t/2), y, mark)
		}
	}
	f.floor()
	f.sprite(-6, 5, "3333333333...", "3333333333333", "33333b3333..3", "3333333333333", ".33333333....")
}

// flakes lets it snow over the whole field.
func (f *Field) flakes(t int) {
	for x := -f.half; x <= f.half; x += 2 {
		f.put(x, mod(t/2+int(scatter(x)*23), Rows), middle)
	}
}

func snowman(f *Field, t int) {
	f.along(13, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-2, 4+mod(k, 2), pine...)
		}
	})
	f.flakes(t)
	f.floor()
	f.sprite(-5, 0, "....333....", "....333....", "...33333...", "....222....", "...23232...", "...bbbbb...", "...22b22...", "..2223222..", "..2222222..", "..2223222..")
	f.sprite(-6, 5, "3...", ".33.", "...3")
	f.sprite(3, 4, pick([][]string{{"...3", ".33.", "3..."}, {"....", ".333", "3..."}}, t/3)...)
}

func snow(f *Field, t int) {
	f.flakes(t)
	f.sprite(3+mod(t/3, 2), 0, "1", "1")
	f.sprite(-6, 2, "......3..33..", ".....333.33..", "....3333333..", "...333333333.", "..33333333333", "...222222222.", "...2bb222332.", "...2bb222332.")
	f.floor()
}

func rain(f *Field, t int) {
	f.along(14, 0, func(x, k int) {
		if abs(x) > 10 {
			f.sprite(x-4, 2+mod(k, 2), "....1....", "..11111..", "111111111", ".1111111.", ".1oo1oo1.", ".1oo1oo1.", ".1111111.", ".1111111.")
		}
	})
	for x := -f.half; x <= f.half; x += 3 {
		if abs(x) > 9 {
			f.put(x, mod(t+int(scatter(x)*19), Rows), middle)
		}
	}
	f.line(ground, func(x int) byte {
		if mod(x*3+t, 7) == 0 {
			return middle
		}
		return faint
	})
	drip(f, t)
	f.sprite(-6+pick([]int{0, 0, 0, 1, 1, 1}, t/4), 0, "....333......", "..3333333.3..", ".33333333333.", "3333333333333", ".22222222222.")
}

// drip is the water that falls from the rim of the umbrella.
func drip(f *Field, t int) {
	for i := range 6 {
		if y := 5 + mod(t+i*2, 6); y < ground {
			f.put(-5+i*2, y, pick([]byte{middle, blue, middle}, i))
		}
	}
}

// building is a house front around column x, whose windows go dark and light.
func building(f *Field, x, height int, wall string, t int) {
	top := Rows - height
	for y := top; y < Rows; y++ {
		f.sprite(x-3, y, strings.Repeat(wall, 7))
	}
	for y := top + 1; y < ground; y += 2 {
		for _, dx := range []int{-2, 0, 2} {
			mark := byte(faint)
			if scatter(x+dx*5+y*11+t/12) < 0.6 {
				mark = hole
			}
			f.put(x+dx, y, mark)
		}
	}
}

func city(f *Field, t int) {
	f.hills(func(x int) int { return 3 + int(scatter(div(x, 5))*4) }, faint)
	f.along(9, 0, func(x, k int) {
		if k == 0 {
			building(f, x, 10, "3", t)
			return
		}
		building(f, x, 4+int(scatter(k+3)*4), "2", t)
	})
	light := byte(faint)
	if mod(t, 6) < 3 {
		light = blue
	}
	f.put(0, 0, light)
}

func train(f *Field, t int) {
	f.along(18, -(t / 2), func(x, _ int) { f.sprite(x, 3, "111", ".1.", ".1.", ".1.", ".1.", ".1.", ".1.") })
	for i, smoke := range []string{"22", "22", "11", "11"} {
		f.sprite(6-i*4-mod(t, 4), 2-i, smoke, smoke)
	}
	for _, x := range []int{-12, -23, -34} {
		f.sprite(x, 5, "222222222", "2oo2o2oo2", "222222222", "222222222", ".22...22.")
		f.sprite(x+9, 8, "22")
	}
	f.sprite(-1, 4, "3333...33.", "3oo3...33.", "3oo3333333", "3333333333", "333333333b", pick([]string{".22.22.22.", "22.22.22.."}, t))
	f.line(ground, func(x int) byte {
		if mod(x+t, 4) == 0 {
			return middle
		}
		return faint
	})
}

func windmill(f *Field, t int) {
	f.along(32, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-2, 5, "1...1", ".1.1.", "..1..", ".111.", ".111.")
		}
	})
	f.along(4, 2, func(x, k int) {
		if abs(x) < 5 {
			return
		}
		f.put(x+pick([]int{1, 0, 0}, k+t/4), 8, middle)
		f.put(x, 9, faint)
	})
	f.floor()
	f.sprite(-3, 4, "..222..", "..222..", ".22222.", ".22222.", "222o222", "222o222")
	// Four arms look the same again after a quarter turn, which takes six beats.
	const hub, reach, quarter = 4, 4, 6
	sin, cos := math.Sincos(math.Pi / 2 * float64(mod(t, quarter)) / quarter)
	for d := 1; d <= reach; d++ {
		x, y := round(cos*float64(d)), round(sin*float64(d))
		for range 4 {
			f.put(x, hub+y, strong)
			x, y = -y, x
		}
	}
	f.put(0, hub, blue)
}

var catTail = [][]string{
	{"..3", "..3", ".33", "33."}, {".3.", "..3", ".33", "33."}, {"3..", ".3.", ".33", "33."}, {".3.", "..3", ".33", "33."},
}

func cat(f *Field, t int) {
	f.along(24, 20, func(x, _ int) { f.sprite(x, 4, ".1.1.", "11111", ".222.", ".222.") })
	bricks := func(shift int) func(int) byte {
		return func(x int) byte {
			if mod(x+shift, 6) == 0 {
				return noMark
			}
			return faint
		}
	}
	f.line(8, func(int) byte { return middle })
	f.line(9, bricks(0))
	f.line(ground, bricks(3))
	f.sprite(-3, 0, "3...3...", "33333...", "33333...", "33333...", ".33333..", ".333333.", ".333333.", ".333333.")
	if mod(t, 17) != 9 {
		f.sprite(-2, 2, "o.o")
	}
	f.sprite(4, 4, pick(catTail, t/2)...)
	butterfly := [][]string{{"b.b", ".b."}, {".b.", ".b."}}
	f.sprite(-9+pick([]int{0, 1, 2, 2, 1, 0}, t/2), 2+pick([]int{0, 1, 0, -1}, t/3), pick(butterfly, t)...)
}

// span is how far the towers of the bridge and the poles of the wire are apart.
const span = 36

func bridge(f *Field, t int) {
	cable := func(x int) int {
		between := 1 - float64(abs(mod(x+span/2, span)-span/2))/(span/2)
		return 1 + round(6*(1-between*between))
	}
	for x := -f.half; x <= f.half; x++ {
		for y := cable(x); y < 8 && mod(x, 3) == 0; y++ {
			f.put(x, y, faint)
		}
		f.put(x, cable(x), middle)
	}
	f.along(23, t/2, func(x, k int) { f.sprite(x, 6, pick([][]string{{".bb.", "bbbb"}, {".22.", "2222"}}, k)...) })
	f.line(8, func(int) byte { return strong })
	f.along(span, 0, func(x, _ int) {
		f.sprite(x-1, 0, "3.3", "333", "3.3", "3.3", "333", "3.3", "3.3", "3.3", "333", "333")
	})
	f.water(ground, t/2)
}

func castle(f *Field, t int) {
	f.hills(func(x int) int { return 5 + wave(x, 1.5, 0.16, 0) }, faint)
	f.line(7, func(x int) byte { return pick([]byte{middle, noMark}, x) })
	for _, y := range []int{8, 9} {
		f.line(y, func(int) byte { return middle })
	}
	f.along(20, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-2, 4, "2.2.2", "22222", "22o22", "22222", "22222", "22222")
		}
	})
	f.floor()
	const gate = "333333ooo333333"
	f.sprite(-7, 1, ".......2.......", ".....3.3.3.....", "3.3..33333..3.3", "333..33o33..333", "3o3..33333..3o3", "333333333333333", gate, gate, gate)
	f.sprite(1, 0, pick([][]string{{"bb.", ".bb"}, {".bb", "bb."}}, t/2)...)
	f.put(0, 0, middle)
}
