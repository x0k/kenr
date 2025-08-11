package app_test

import (
	"fmt"
	"testing"

	"github.com/x0k/kenr/internal/app"
)

func TestPercentsToWeights(t *testing.T) {
	cases := []struct {
		p1     uint
		wantW1 uint
		wantW2 uint
	}{
		{0, 0, 1},
		{5, 1, 19},
		{10, 1, 9},
		{15, 3, 17},
		{25, 1, 3},
		{30, 3, 7},
		{35, 7, 13},
		{40, 2, 3},
		{45, 9, 11},
		{50, 1, 1},
		{100, 1, 0},
	}

	for _, tt := range cases {
		t.Run(
			fmt.Sprintf("p1=%d_p2=%d", tt.p1, 100-tt.p1),
			func(t *testing.T) {
				gotW1, gotW2 := app.PercentsToWeights(tt.p1)
				if gotW1 != tt.wantW1 || gotW2 != tt.wantW2 {
					t.Errorf("PercentsToWeights(%d) = (%d, %d), want (%d, %d)",
						tt.p1, gotW1, gotW2, tt.wantW1, tt.wantW2)
				}
			},
		)
	}
}
