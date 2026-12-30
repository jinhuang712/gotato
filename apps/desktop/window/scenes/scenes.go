// Package scenes holds the small pictures on the grid of the logo that the
// window shows on the composer of a new conversation: a whale, a train, a
// castle.
//
// A scene is a few sprites and lines, placed anew at each beat. Its figure
// stands in the middle and its scenery runs out to both sides. The package
// knows no window: it says which cells are lit, and the window paints them.
package scenes

// Scene is one picture that moves.
type Scene struct {
	Name string
	// Still is the beat a scene rests at where the desktop asks for less motion.
	Still int
	draw  func(f *Field, t int)
}

// At is the scene at a beat, with half columns to each side of the middle one.
func (s *Scene) At(beat, half int) *Field {
	f := Empty(half)
	s.draw(f, beat)
	return f
}

// All are the scenes.
var All = []Scene{
	{"Fish", 2, fish},
	{"Mountain", 20, mountain},
	{"Beach", 3, beach},
	{"Potato", 18, potato},
	{"Whale", 6, whale},
	{"Campfire", 0, campfire},
	{"Night", 3, night},
	{"Coffee", 0, coffee},
	{"Lighthouse", 0, lighthouse},
	{"Balloon", 0, balloon},
	{"Snow", 0, snow},
	{"Rain", 0, rain},
	{"Sailboat", 0, sailboat},
	{"City", 0, city},
	{"Train", 1, train},
	{"Windmill", 2, windmill},
	{"Cat", 0, cat},
	{"Ducks", 0, ducks},
	{"Rocket", 12, rocket},
	{"Desert", 20, desert},
	{"Penguin", 0, penguin},
	{"Turtle", 9, turtle},
	{"Mushroom", 4, mushroom},
	{"UFO", 14, ufo},
	{"Bridge", 8, bridge},
	{"Jellyfish", 4, jellyfish},
	{"Tree", 16, tree},
	{"Castle", 0, castle},
	{"Fireworks", 6, fireworks},
	{"Birds", 4, birds},
	{"Dinosaur", 0, dinosaur},
	{"Octopus", 3, octopus},
	{"Ferris wheel", 5, ferrisWheel},
	{"Volcano", 9, volcano},
	{"Bicycle", 0, bicycle},
	{"Snowman", 0, snowman},
	{"Hedgehog", 0, hedgehog},
	{"Elephant", 1, elephant},
	{"Pagoda", 0, pagoda},
	{"Rabbit", 5, rabbit},
	{"Owl", 0, owl},
	{"Tent", 5, tent},
	{"Crab", 0, crab},
	{"Submarine", 0, submarine},
	{"Observatory", 0, observatory},
	{"Robot", 0, robot},
	{"Frog", 0, frog},
	{"Cable car", 0, cableCar},
	{"Kite", 6, kite},
	{"Panda", 0, panda},
}
