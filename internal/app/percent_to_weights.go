package app

import (
	"github.com/x0k/kenr/internal/lib/mathx"
	"golang.org/x/exp/constraints"
)

// percentsToWeights converts p1 (0..100) and p2 = 100-p1 to reduced uint weights.
func percentsToWeights[T constraints.Integer](p1 T) (w1, w2 T) {
	if p1 < 0 {
		p1 = 0
	} else if p1 > 100 {
		p1 = 100
	}
	p2 := T(100) - p1
	g := mathx.GCD(p1, p2)
	if g == 0 {
		return 0, 0
	}
	return p1 / g, p2 / g
}
