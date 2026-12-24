package picture

import (
	"cmp"
	"slices"
)

// Share divides room, in bytes, among the images of one result, whose files
// have sizes. It calls use for each, the smallest first, with its place in
// sizes and the share it may take, and use returns what it took. A share is an
// equal part of what is left, so what a small image leaves goes to the larger
// ones; an image whose followers need less has the rest of the room.
func Share(room int, sizes []int, use func(i, share int) (used int)) {
	order := make([]int, len(sizes))
	following := 0
	for i, size := range sizes {
		order[i] = i
		following += size
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(sizes[a], sizes[b]) })
	for n, i := range order {
		following -= sizes[i]
		room -= use(i, max(room/(len(order)-n), room-following))
	}
}
