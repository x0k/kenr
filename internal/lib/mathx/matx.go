package mathx

import "golang.org/x/exp/constraints"

// gcd returns greatest common divisor of a and b (Euclid's algorithm).
func GCD[T constraints.Integer](a, b T) T {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
