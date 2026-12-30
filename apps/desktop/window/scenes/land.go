package scenes

// The scenes in the fields, the woods and the mountains.

func mountain(f *Field, t int) {
	f.sprite(6, 4-min(3, mod(t, 60)/5), ".b.", "bbb", ".b.")
	f.hills(func(x int) int { return 7 - min(5, abs(mod(x+13, 20)-10)) }, middle)
	f.hills(func(x int) int { return 9 - abs(x+3) }, strong)
	f.sprite(-5, 2, "..1..", ".111.", "1.1.1")
	f.sprite(-f.half-6+mod(t/2, 2*f.half+12), 3, "..22.", "22222")
}

var sprout = [][]string{
	{"b"},
	{"b", "2"},
	{"b.b", ".2.", ".2."},
	{"bb.bb", ".b2b.", "..2..", "..2.."},
	{".bb.bb", "..b2b.", "..2...", "..2..."},
}

func potato(f *Field, t int) {
	f.along(8, 4, func(x, k int) {
		if abs(x) < 10 {
			return
		}
		f.sprite(x-2, 9, "11111")
		f.sprite(x-1, 6, pick([]string{".2.", "2.2", "2.2"}, k+t/6), "222", ".2.")
	})
	age := mod(t, 44)
	stage := age / 4
	if age >= 16 {
		stage = 3 + age/3%2
	}
	leaves := sprout[stage]
	f.sprite([]int{0, 0, -1, -2, -2}[stage], 4-len(leaves), leaves...)
	f.floor()
	f.sprite(-6, 4, "...3333333...", ".33333333333.", "3333333333333", "3333333333333", "3333333333333", ".33333333333.")
	eye := byte(hole)
	if age%14 == 9 {
		eye = middle
	}
	f.put(-2, 6, eye)
	f.put(2, 6, eye)
	f.sprite(-1, 8, "ooo")
}

var flames = [][]string{
	{"...3...", "..33...", "..333..", ".33b33.", ".3bbb3.", "..bbb.."},
	{"....3..", "...33..", ".3333..", ".33b33.", "33bbb3.", "..bbb.."},
	{"..3....", "..33.3.", "..3333.", ".33b33.", ".3bbb33", "..bbb.."},
}

var pine = []string{"..1..", ".111.", "..1..", ".111.", "11111", "..1.."}

func campfire(f *Field, t int) {
	for x := -10; x >= -f.half-4; x -= 7 {
		f.sprite(x, 4+mod(x, 2), pine...)
	}
	for x := 6; x <= f.half+4; x += 7 {
		f.sprite(x, 4+mod(x, 2), pine...)
	}
	f.floor()
	f.sprite(-3, 3, pick(flames, t)...)
	f.sprite(-4, 9, "333333333")
	if spark := mod(t, 9); spark < 4 {
		f.put(1-spark%2*2, 3-spark, middle)
	}
}

func desert(f *Field, t int) {
	f.hills(func(x int) int { return 2 + wave(x, 1.3, 0.17, 1) }, faint)
	f.along(21, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x, 5+mod(k, 2), "..2..", "2.2..", "222.2", "..222", "..2..")
		}
	})
	f.sprite(-4, 1, "...333...", "...333..3", "3..333..3", "3..333..3", "3..333333", "3333333..", "...333...", "...333...", "...333...")
	switch age := mod(t, 40); {
	case age > 12:
		f.sprite(-1, 0, "bbb")
	case age > 8:
		f.put(0, 0, blue)
	}
	roll := mod(t/2, 2*f.half+8) - f.half - 4
	f.sprite(roll, 7-pick([]int{0, 1, 1, 0}, roll), pick([][]string{{"2.2", ".2.", "2.2"}, {".2.", "222", ".2."}}, t/2)...)
}

func volcano(f *Field, t int) {
	f.along(17, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-2, 5, "11.11", ".111.", "1.1.1", "..1..", "..1..")
		}
	})
	f.floor()
	f.hills(func(x int) int {
		return max(0, min(7, 9-abs(x)*7/8))
	}, strong)
	f.sprite(-2, 3, "3bbb3", "33b33")
	for y := range 1 + mod(t/3, 5) {
		f.put(sway(y), 4+y, blue)
	}
	for i := range 3 {
		if age := mod(t+i*5, 15); age < 7 {
			side := i - 1
			f.put(side*(1+age/2), 2-min(age, 6-age), middle)
		}
	}
	f.sprite(3+mod(t/4, 9), 0, ".11.", "1111")
}

func turtle(f *Field, t int) {
	gone := t / 3
	f.along(9, -gone, func(x, _ int) { f.sprite(x, 8, "1.1", ".1.") })
	f.floor()
	f.sprite(-8, 4, "....3333.......", "..33233233..222", ".3323333233.2o2", ".33333333332222", "3333333333332..", pick([]string{"..22....22.....", "...22..22......"}, gone))
	f.along(47, 13-gone, func(x, _ int) { f.sprite(x, 7, "b.b", ".b.", ".2.") })
}

func mushroom(f *Field, t int) {
	f.along(11, 6, func(x, k int) {
		if abs(x) > 11 {
			f.sprite(x, 6+mod(k, 2), ".222.", "22222", "..1..", "..1..")
		}
	})
	f.floor()
	const stem = "....11111...."
	f.sprite(-6, 1, "....33333....", "..333o33333..", ".3o33333o333.", "3333o33333o33", "2222222222222", stem, stem, stem, stem)
	f.sprite(pick([]int{5, 5, 6, 6, 7, 7, 7, 6, 6}, t/5), 7, "..33.", "2.333", "22222")
	f.put(pick([]int{-9, -8, -8, -7, -8, -9, -10, -10}, t/2), pick([]int{6, 5, 4, 4, 3, 4, 5, 6}, t/2), blue)
}

func tree(f *Field, t int) {
	beside := func(x int) bool { return abs(x) > 11 }
	f.line(8, func(x int) byte {
		if beside(x) {
			return faint
		}
		return noMark
	})
	f.along(5, 0, func(x, _ int) {
		if beside(x) {
			f.sprite(x, 7, "2", "2", "2")
		}
	})
	f.floor()
	f.sprite(-2, 7, ".222.", ".222.", "22222")
	f.sprite(-4+pick([]int{0, 0, 0, 1, 1, 1}, t/3), 0, "..33333..", ".3333333.")
	f.sprite(-6, 2, ".33333333333.", "3333333333333", "3333333333333", ".33333333333.", "...3333333...")
	for _, leaf := range []struct {
		x, start int
		mark     byte
	}{{-6, 0, middle}, {5, 7, blue}, {8, 13, middle}} {
		if age := mod(t+leaf.start, 20); age < 10 {
			f.put(leaf.x+pick([]int{0, 1, 1, 0}, age), 5+age/2, leaf.mark)
		}
	}
}
