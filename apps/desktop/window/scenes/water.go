package scenes

// The scenes at sea, on a lake and on the shore.

var fishTail = [][]string{
	{"3...33333..", "33.33333o3.", ".3333333333", "33.3333333.", "3...3333..."},
	{"....33333..", "33.33333o3.", "33333333333", "33.3333333.", "....3333..."},
}

func fish(f *Field, t int) {
	f.floor()
	for _, root := range []int{-9, 8, -23, 21, -37, 34, 46, -49} {
		for y := 6; y < ground; y++ {
			f.put(root+sway(y+t/2), y, middle)
		}
	}
	f.sprite(-6+pick([]int{0, 0, 1, 1, 1, 0, 0, -1, -1, -1}, t/3), 3, pick(fishTail, t/2)...)
	for _, start := range []int{0, 9} {
		if age := mod(t+start, 18); age < 6 {
			f.put(7+age%2, 5-age, blue)
		}
	}
}

func beach(f *Field, t int) {
	edge := 1 + pick([]int{0, 1, 2, 3, 3, 2, 1, 0}, t)
	shore := func(to int) func(int) byte {
		return func(x int) byte {
			if x < to {
				return faint
			}
			return middle
		}
	}
	f.sprite(5, 0, ".2.", "222", ".2.")
	f.line(7, func(x int) byte {
		if x > 3 && mod(x-t/2, 9) < 3 {
			return faint
		}
		return noMark
	})
	f.line(9, shore(edge))
	f.sprite(edge, 9, "bb")
	f.line(ground, shore(edge+1))
	f.sprite(-9, 2, "...333...", ".3333333.", "323323323", "....2....", "....2....", "....2....", "....2....")
	f.sprite(-3, 8, "333")
}

var spout = [][]string{
	{}, {"..b.."}, {".bbb.", "..b.."}, {"b.b.b", ".bbb.", "..b.."}, {"b...b", ".b.b.", "..b.."}, {"b...b"}, {},
}

func whale(f *Field, t int) {
	bob := pick([]int{0, 0, 0, 1, 1, 1}, t/2)
	jet := spout[min(len(spout)-1, mod(t, 22)/2)]
	f.sprite(-6, 3+bob-len(jet), jet...)
	f.sprite(-9, 3+bob, "..33333.......3.3", ".3333333333...333", "33o33333333333.3.", "3333333333333333.", ".33333333333333..", "..222222222222...")
	f.water(9, t)
	f.floor()
}

func lighthouse(f *Field, t int) {
	side := 0
	switch turn := mod(t, 20); {
	case turn < 8:
		side = 1
	case turn >= 10 && turn < 18:
		side = -1
	}
	if side != 0 {
		beam(f, side)
	}
	f.sprite(-2, 0, "..3..", ".333.", ".2b2.", "33333", ".333.", ".111.", ".333.", ".111.", ".333.", "33333")
	f.line(ground, func(x int) byte {
		if abs(x) < 5 {
			return strong
		}
		return swell(x, t/2)
	})
}

// beam is the light of the lighthouse, which widens to one side.
func beam(f *Field, side int) {
	for d := 3; d <= min(f.half, 15); d++ {
		mark := byte(faint)
		if d < 7 {
			mark = middle
		}
		for y := 2 - d/5; y <= 2+d/5; y++ {
			f.put(side*d, y, mark)
		}
	}
}

func sailboat(f *Field, t int) {
	bob := pick([]int{0, 0, 0, 1, 1, 1}, t/2)
	f.along(26, 17, func(x, _ int) { f.sprite(x, 6, ".1.", "11.", "111") })
	f.sprite(-5, bob, "....3......", "...23......", "..223.2....", ".2223.22...", "22223.222..", "....3......", "33333333333", ".333333333.", "..3333333..")
	f.sprite(0, bob, pick([]string{"bb", "b."}, t/2))
	f.water(9, t)
	f.floor()
}

func ducks(f *Field, t int) {
	f.along(6, 3, func(x, k int) {
		if abs(x) < 28 {
			return
		}
		for y := 3 + mod(k, 3); y < 9; y++ {
			bend := 0
			if y < 6 {
				bend = mod(t/4+k, 2)
			}
			f.put(x+bend, y, faint)
		}
	})
	for i, x := range []int{-10, -17, -24} {
		f.sprite(x, 5+mod(t/2+i, 2), "...22", "2..2o", "22222", ".222.")
	}
	f.sprite(-2, 2+pick([]int{0, 0, 1, 1}, t/2), "......333.", "......3o3b", "......333.", "3....333..", "333333333.", ".33333333.", "..333333..")
	f.water(9, t/2)
	f.floor()
}

func penguin(f *Field, t int) {
	f.along(25, 12, func(x, _ int) {
		f.sprite(x, 4, "...1.....", "..111....", ".1111.1..", "11111111.", "111111111", "111111111")
	})
	f.floor()
	for _, x := range []int{-15, 14} {
		f.sprite(x+pick([]int{0, 0, 1, 1}, t/2+x), 5, ".33.", "3333", "3113", "3113", ".33.")
	}
	step := t / 2 % 2
	f.sprite(-4+step, 0, "..333..", ".33333.", ".3o3o3.", ".33b33.", "3331333", "3311133", "3311133", "3311133", ".33333.")
	f.sprite(-4+step, 9, pick([]string{"....22.", ".22...."}, step))
}

func octopus(f *Field, t int) {
	f.along(12, 6, func(x, k int) {
		if abs(x) < 9 {
			return
		}
		for y := 5 + mod(k, 3); y < ground; y++ {
			f.put(x+sway(y+t/3), y, faint)
		}
	})
	f.floor()
	drift := pick([]int{0, 0, 1, 1}, t/3)
	for i := range 6 {
		for y := range 3 {
			f.put(-5+2*i+sway(y+2*i+t/2), 6+drift+y, strong)
		}
	}
	f.sprite(-5, drift, "...33333...", "..3333333..", ".333333333.", ".33o333o33.", ".333333333.", "..3333333..")
	if age := mod(t, 18); age < 9 {
		f.put(8+age%2, 8-age, blue)
	}
}

func crab(f *Field, t int) {
	walk := pick([]int{0, 0, 1, 2, 3, 3, 3, 2, 1, 0}, t/2)
	f.along(23, 13, func(x, k int) { f.sprite(x, 8, pick([]string{".1.", "..."}, k), "111") })
	f.line(ground, func(x int) byte { return pick([]byte{faint, faint, middle, faint, faint}, x*x) })
	claws := pick([][]string{{"33.......33", "3...3.3...3", "33..3.3..33"}, {"3.3.....3.3", "3.3.3.3.3.3", "33..3.3..33"}}, t/3)
	f.sprite(-7+walk, 2, claws...)
	f.sprite(-7+walk, 5, ".3.33333.3.", "..3333333..", ".333333333.", "..3333333..", pick([]string{".3.3...3.3.", "3.3.....3.3"}, t/2))
	f.sprite(9, 9, "bb")
}

func submarine(f *Field, t int) {
	bob := pick([]int{0, 0, 0, 1, 1, 1}, t/3)
	f.along(21, -(t / 3), func(x, k int) { f.sprite(x, 2+mod(k, 3)*2, "1.11", ".111", "1.11") })
	f.along(8, -(t / 2), func(x, _ int) { f.sprite(x, 8, "1.1", ".1.") })
	f.floor()
	f.sprite(-7, 1+bob, ".......33......", ".......3.......", ".....33333.....", "..333333333333.", ".33oo3oo3bb3333", ".33oo3oo3bb3333", "..333333333333.")
	f.sprite(-8, 4+bob, pick([][]string{{"2.", "22", "22", "2."}, {"..", "22", "22", ".."}}, t)...)
	for i := range 3 {
		f.put(-10-i*3-mod(t, 3), 5+bob-mod(i, 2), faint)
	}
}

func frog(f *Field, t int) {
	f.along(19, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-3, 7, "..1.1..", "..111..", "2222222")
		}
	})
	f.water(9, t/2)
	f.floor()
	f.sprite(-8, 9, "22222222222222222")
	f.sprite(-5, 2, ".333...333.", ".3o3...3o3.", ".333333333.", "33333333333", "33ooooooo33", ".333333333.", "33.33333.33")
	if mod(t, 21) == 13 {
		f.sprite(-3, 3, "3.....3")
	}
	fly := [][2]int{{8, 3}, {7, 2}, {6, 1}, {7, 0}, {8, 1}, {9, 2}, {9, 3}, {8, 4}}
	at := pick(fly, t)
	f.put(at[0], at[1], blue)
}

var jellyfishBell = [][]string{
	{"...33333...", ".333333333.", "33333333333", "33333333333"},
	{"...........", "..3333333..", ".333333333.", "33333333333"},
}

func jellyfish(f *Field, t int) {
	drift := pick([]int{0, 0, 1, 1, 2, 2, 1, 1}, t/2)
	f.along(9, 5, func(x, k int) { f.sprite(x, 7+mod(k, 2), "1.1", "111", ".1.") })
	f.along(19, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x, 1+mod(k+t/4, 3), ".22.", "2222", "1.1.", ".1.1")
		}
	})
	f.floor()
	for i := range 5 {
		for y := 4; y < 8; y++ {
			f.put(-4+i*2+sway(y+i+t/2), y+drift, middle)
		}
	}
	f.sprite(-5, drift, pick(jellyfishBell, t/4)...)
	if age := mod(t, 16); age < 9 {
		f.put(8+age%2, 8-age, blue)
	}
}
