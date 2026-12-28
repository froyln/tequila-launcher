package scene

// A mood is another time or season of a scene. The seed picks one, so that
// many instances with the same scene still look different.
type mood func(s *Scene)

var moods = map[string][]mood{
	"agave":   {usual, noon, night, morning},
	"meadow":  {usual, autumn, dusk, winter, night},
	"cherry":  {usual, dusk, night, maple, morning},
	"frost":   {usual, noon, dusk, morning},
	"ember":   {usual, soul, toxic},
	"islands": {usual, dusk, night, morning},
	"isles":   {usual, noon, dusk, teal},
}

// variant returns the scene as the seed wants it, and whether to mirror it.
func (s *Scene) variant(seed uint64) (Scene, bool) {
	v, list := *s, moods[s.ID]
	list[int(hash(1, 2, 3, seed)*float64(len(list)))](&v)
	return v, mirrored(seed)
}

func mirrored(seed uint64) bool { return hash(3, 2, 1, seed) < 0.5 }

// Landmark tells how far across a picture the main building stands.
func Landmark(seed uint64) float32 {
	if mirrored(seed) {
		return 0.24
	}
	return 0.76
}

func usual(*Scene) {}

func noon(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x2f78d6), hex(0xc6e4f5), hex(0x9cc4dc)
	s.sun = vec{-0.5, 0.65, -0.3}.unit()
	s.sunColour, s.sunSize = hex(0xfff0cc).scale(2.5), 0.05
	s.skyLight, s.bounce = hex(0x9cc6f5).scale(0.8), s.bounce.scale(0.6)
	s.clouds, s.stars, s.aurora, s.exposure = 0.55, 0, 0, 0.9
}

func dusk(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x34357c), hex(0xff8f70), hex(0xb0607a)
	s.sun = vec{-0.35, 0.22, 0.85}.unit()
	s.sunColour, s.sunSize = hex(0xff9a5c).scale(3), 0.055
	s.skyLight, s.bounce = hex(0xa090d8).scale(0.85), hex(0xb06058).scale(0.45)
	s.clouds, s.stars, s.aurora, s.exposure = 0.55, 0.3, 0, 1.05
}

func night(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x060a22), hex(0x27457a), hex(0x182c50)
	s.sun = vec{-0.3, 0.4, 0.8}.unit()
	s.sunColour, s.sunSize = hex(0xa9c6ff).scale(0.85), 0.03
	s.skyLight, s.bounce = hex(0x5b8cc8).scale(0.5), hex(0x4a6fa8).scale(0.2)
	s.deep = hex(0x0c2947)
	s.clouds, s.stars, s.exposure = 0, 1, 1.35
}

func morning(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x86b4d8), hex(0xffe9cc), hex(0xd8c8bc)
	s.sun = vec{0.55, 0.3, 0.6}.unit()
	s.sunColour, s.sunSize = hex(0xffe0a8).scale(2.3), 0.05
	s.skyLight, s.bounce = hex(0xc4d2e6).scale(0.85), s.bounce.scale(0.7)
	s.fog *= 0.7
	s.clouds, s.stars, s.aurora, s.exposure = 0, 0, 0, 0.95
}

func autumn(s *Scene) {
	s.horizon = hex(0xe8dcc8)
	s.sunColour = hex(0xffdca0).scale(2.6)
	s.dye = map[block]vec{leaves: {11, 0.75, 0.9}, grass: {2.2, 0.75, 0.8}, tuft: {2.6, 0.8, 0.8}}
}

func winter(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x7ea6cc), hex(0xe4edf4), hex(0xb8c8d6)
	s.sunColour = hex(0xfff0dc).scale(1.9)
	s.dye = map[block]vec{leaves: {9, 2.4, 14}, grass: {5.6, 2.2, 17}, tuft: {4.6, 1.9, 11}, sand: {1, 1.15, 1.7}}
}

func maple(s *Scene) {
	s.horizon = hex(0xffe2c0)
	s.dye = map[block]vec{petals: {0.8, 0.17, 0.05}, grass: {1.5, 0.8, 0.8}, tuft: {1.6, 0.8, 0.8}}
}

func soul(s *Scene)  { s.swap = [3]int{2, 1, 0} }
func toxic(s *Scene) { s.swap = [3]int{1, 0, 2} }

func teal(s *Scene) {
	s.zenith, s.horizon, s.below = hex(0x06182c), hex(0x3a9a9a), hex(0x103a48)
	s.sunColour = hex(0xd0fff0).scale(1.9)
	s.skyLight, s.bounce = hex(0x5ab0c8).scale(0.75), hex(0x40a0a0).scale(0.45)
	s.dye = map[block]vec{violet: {0.35, 2.4, 0.9}, petals: {0.5, 1.6, 1.3}}
}
