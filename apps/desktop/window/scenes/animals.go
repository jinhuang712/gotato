package scenes

// The scenes of animals on land.

func dinosaur(f *Field, t int) {
	gone := t / 2
	f.along(19, -gone, func(x, _ int) { f.sprite(x-2, 4, "1.1.1", ".111.", "1.1.1", "..1..", "..1..", "..1..") })
	f.floor()
	f.sprite(-7, 0, ".......33333.", ".......3o3333", ".......333333", ".......333...", "3.....33333..", "33...333333..", "333.33333.3..", "3333333333...", ".33333333....", pick([]string{"...33..3.....", "...3..33....."}, gone))
	f.sprite(8+pick([]int{0, 1, 1, 0}, t/3), 1+pick([]int{0, 1, 2, 1, 0}, t/2), pick([][]string{{"b.b", ".b."}, {".b.", ".b."}}, t)...)
}

func hedgehog(f *Field, t int) {
	gone := t / 3
	f.along(13, -gone, func(x, k int) { f.sprite(x, 8, pick([]string{"1.1", ".1."}, k), "111") })
	f.floor()
	f.sprite(-3, 1, "bb.", "bb.")
	f.sprite(-7, 3, "..3.3.3.3....", ".3.3.3.3.3...", "3.33333333...", ".3333333333..", "333333333o22.", ".333333322223", pick([]string{"..22...22....", "...22.22....."}, gone))
}

func elephant(f *Field, t int) {
	f.along(22, 0, func(x, k int) {
		if k != 0 {
			f.sprite(x-4, 4, "..11111..", ".1111111.", "....1....", "....1....", "....1....", "....1....")
		}
	})
	f.floor()
	f.sprite(-10, 1, "...........3333....", "...3333333333333..3", "..3333333322333o3.3", ".3333333332223333.3", ".333333333222333333", ".33333333332.333...", "3.333333333..3.....", "..333...333........", "..333...333........")
	// The water leaves the trunk and falls in a curve.
	curve := [][2]int{{8, 1}, {9, 0}, {10, 0}, {11, 1}, {11, 3}, {12, 5}, {12, 7}}
	if mod(t, 24) < 17 {
		for _, start := range []int{0, 2, 5} {
			at := pick(curve, t+start)
			f.put(at[0], at[1], blue)
		}
	}
}

func rabbit(f *Field, t int) {
	gone := t / 2
	f.along(8, -gone, func(x, _ int) { f.sprite(x, 8, "1.1", ".1.") })
	f.along(48, 13-gone, func(x, _ int) { f.sprite(x, 7, "b.b", ".b.", ".2.") })
	f.floor()
	hop := pick([]int{0, 1, 1, 0, 0, 0}, t)
	f.sprite(-5, 1-hop, "..33...33..", "..33...33..", "..33...33..", "..3333333..", "..3o333o3..", "..3332333..", "...33333...", ".333333333.", ".33.333.33.")
	f.sprite(6, 7-hop, "2")
}

func panda(f *Field, t int) {
	f.along(7, 3, func(x, k int) {
		if abs(x) < 10 {
			return
		}
		for y := mod(k, 3); y < ground; y++ {
			f.put(x, y, pick([]byte{middle, faint, faint}, y+k))
		}
		f.sprite(x+1, 2+mod(k, 3)+mod(t/5+k, 2), "11", "1.")
	})
	f.floor()
	f.sprite(-6, 0, ".33.....33.", ".331111133.", "..1111111..", "..1331331..", "..1111111..", "..1113111..", ".333333333.", "33311111333", "33111111133", ".333...333.")
	chew := pick([]int{0, 0, 1, 1}, t/2)
	f.sprite(5-chew, 3, "b.", "2b", "2.", "2b", "2.")
}

func owl(f *Field, t int) {
	for x := -f.half; x <= f.half; x += 4 {
		if abs(x) > 6 {
			f.put(x, int(scatter(x+3)*7), pick([]byte{middle, faint, faint}, t/4+x))
		}
	}
	f.line(9, func(int) byte { return middle })
	f.along(9, 5, func(x, k int) { f.sprite(x, 8, pick([][]string{{".11", "...", "11."}, {"11.", "...", ".11"}}, k)...) })
	eyes := "3bb3bb3"
	if mod(t, 15) == 11 {
		eyes = "3333333"
	}
	f.sprite(-3, 0, "3.....3", "3333333", eyes, "3bb3bb3", "3332333", "3322233", "3222223", "3322233", ".33333.")
}
