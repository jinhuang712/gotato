package scenes

import "math"

// The scenes of a day out: what people ride, climb and look at.

func bicycle(f *Field, t int) {
	f.along(15, -(t / 2), func(x, _ int) { f.sprite(x, 4, "..1..", ".111.", "11111", ".111.", "..1..", "..1..") })
	f.line(ground, func(x int) byte {
		if mod(x+t, 7) < 3 {
			return middle
		}
		return faint
	})
	for _, hub := range []int{-5, 6} {
		f.sprite(hub-2, 5, ".333.", "3ooo3", "3ooo3", "3ooo3", ".333.")
		f.sprite(hub-1, 6, pick([][]string{{".1.", "131", ".1."}, {"1.1", ".3.", "1.1"}}, t)...)
	}
	f.sprite(-5, 2, "..333.......", "...3....33..", "...3333333..", "..3.3...3.3.", ".3..3.33..3.", "33333.....33")
	f.sprite(7, 1, ".b.", "2.2", "222")
}

func ferrisWheel(f *Field, t int) {
	f.along(17, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-3, 5, "...1...", "..111..", ".11111.", "1111111", ".1.1.1.")
		}
	})
	f.floor()
	const hub, rim, cars, lap = 4, 4.4, 8, 96
	for i := range 6 {
		f.put(-1-i/2, hub+i, middle)
		f.put(1+i/2, hub+i, middle)
	}
	for i := range 4 * cars {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / (4 * cars))
		f.put(round(rim*cos), hub+round(rim*sin), faint)
	}
	for i := range cars {
		sin, cos := math.Sincos(2 * math.Pi * (float64(i)/cars + float64(mod(t, lap))/lap))
		f.put(round(2*cos), hub+round(2*sin), middle)
		car := byte(strong)
		if i == 0 {
			car = blue
		}
		f.put(round(rim*cos), hub+round(rim*sin), car)
	}
	f.put(0, hub, strong)
}

func pagoda(f *Field, t int) {
	f.along(18, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-3, 4, "..111..", ".11111.", "1111111", ".11111.", "...1...", "...1...")
		}
	})
	for x := -f.half; x <= f.half; x += 5 {
		y := mod(t/3+int(scatter(x)*29), Rows+4)
		f.put(x+mod(y, 2), y, middle)
	}
	f.floor()
	f.sprite(-7, 0, ".......3.......", "...3..333..3...", "...333333333...", ".....2o2o2.....", ".3...22222...3.", ".3333333333333.", "...22o222o22...", "3..222222222..3", "333333333333333", "...22o222o22...")
	swing := mod(t/3, 2)
	f.put(-7+swing, 9, blue)
	f.put(6+swing, 9, blue)
}

func cableCar(f *Field, t int) {
	gone := t / 4
	f.hills(func(x int) int { return 7 - abs(mod(x+gone, 24)-12)/2 }, faint)
	f.along(46, 23-gone, func(x, _ int) {
		for y := range Rows {
			f.put(x, y, middle)
		}
	})
	f.line(0, func(int) byte { return middle })
	for _, x := range []int{-29, 25} {
		f.sprite(x, 1, "..2..", "22222", "2o2o2", "22222")
	}
	f.sprite(-4+pick([]int{0, 0, 1, 1}, t/3), 1, "....3....", ".3333333.", "33oo3oo33", "33oo3oo33", "333333333", "3bbbbbbb3", ".3333333.")
}

func kite(f *Field, t int) {
	f.hills(func(x int) int { return 2 + wave(x, 1.1, 0.24, 2) }, faint)
	for _, start := range []int{4, 31, 58, 85} {
		f.sprite(f.half+5-mod(t/3+start, 2*f.half+12), 1+start%3, ".11..", "11111")
	}
	x, y := 3+pick([]int{0, 1, 2, 2, 1, 0}, t/3), pick([]int{0, 0, 1, 1}, t/3)
	// The line runs from the hand of the child to the kite.
	const handX, handY = -4, 5
	for i := range x + 1 - handX {
		f.put(handX+i, handY-i*(handY-y-3)/(x+1-handX), middle)
	}
	f.sprite(x, y, "..b..", ".bbb.", "bbbbb", ".bbb.", "..b..")
	for i := range 3 {
		f.put(x+2+sway(i+t/2), y+5+i, middle)
	}
	f.sprite(-8, 4, ".33.", ".333", "333.", ".33.", ".33.", pick([]string{"3..3", ".33."}, t/4))
	f.floor()
}

func tent(f *Field, t int) {
	for x := -f.half; x <= f.half; x += 4 {
		f.put(x, int(scatter(x+11)*5), pick([]byte{strong, faint, middle}, t/4+x))
	}
	f.hills(func(x int) int { return 3 + wave(x, 1.6, 0.21, 0) }, faint)
	f.floor()
	f.sprite(-6, 2, "......3......", ".....333.....", "....33333....", "...333b333...", "..333bbb333..", ".3333bbb3333.", "33333bbb33333", "33333bbb33333")
	// A shadow passes over the light in the tent.
	if shade := mod(t, 26); shade < 3 {
		f.put(shade-1, 7, strong)
		f.put(shade-1, 8, strong)
	}
	f.sprite(-13, 7, "..2..", ".222.", "22222")
}

func observatory(f *Field, t int) {
	for x := -f.half; x <= f.half; x += 3 {
		if abs(x) > 7 {
			f.put(x, int(scatter(x+5)*6), pick([]byte{middle, faint, faint, faint}, t/3+x))
		}
	}
	f.hills(func(x int) int { return max(1, 4-abs(x)/9) + wave(x, 0.8, 0.3, 0) }, faint)
	f.sprite(-6, 2, "....33333....", "..333333333..", ".33333333333.", ".33333333333.", "2222222222222", ".22222222222.", ".22o22o22o22.", ".22222222222.")
	f.sprite(1, 0, "...22", "..222", ".o22.", "oo...")
	f.floor()
	if mod(t, 6) < 4 {
		f.put(9, 0, blue)
	}
	if flight := mod(t+20, 46); flight < 7 {
		f.sprite(-19+flight, flight/2, "12")
	}
}

func robot(f *Field, t int) {
	f.along(15, t/2, func(x, k int) {
		f.sprite(x, 6, pick([][]string{{"11111", "1o1o1", "11111"}, {".....", ".222.", ".2o2."}}, k)...)
	})
	f.line(9, func(x int) byte {
		if mod(x-t/2, 4) == 0 {
			return middle
		}
		return faint
	})
	f.floor()
	f.sprite(-5, 0, "...........", "..3333333..", "..3oo3oo3..", "..3333333..", ".....2.....", "..3333333..", "..3322233..", "..3333333..", "...33.33...", "..333.333..")
	if mod(t, 19) == 7 {
		f.sprite(-2, 2, "33.33")
	}
	if mod(t, 6) < 3 {
		f.put(0, 0, blue)
	}
	f.sprite(-5, 5, ".3", "3.", "3.")
	f.sprite(4, 3, pick([][]string{{"..", "..", "3.", ".3", ".3"}, {".3", ".3", "3.", "..", ".."}}, t/5)...)
}
