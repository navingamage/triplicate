package scan

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/navingamage/triplicate/internal/simulate"
)

// The mistake that matters is a wrong value given as certain, because nobody
// will look at it again. This fills in forms at random, photographs them badly,
// and allows none. TRIPLICATE_TRIALS sets how many, for a longer run.
func TestNoSilentMistakes(t *testing.T) {
	trials := 60
	if testing.Short() {
		trials = 4
	}
	if n, err := strconv.Atoi(os.Getenv("TRIPLICATE_TRIALS")); err == nil {
		trials = n
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	read, unsure, wrong, unreadable := 0, 0, 0, 0
	s, second := intake(t, "letter"), clinic(t)
	for i := range trials {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			r := rand.New(rand.NewPCG(uint64(i), 99))
			s := s
			if i%2 == 1 {
				s = second
			}
			p, err := simulate.Print(s, 1, i+1, uint64(i))
			if err != nil {
				t.Error(err)
				return
			}
			want := map[string]string{
				"seen_at": fmt.Sprintf("%d-%02d-%02d %02d:%02d", 1990+r.IntN(50), 1+r.IntN(12), 1+r.IntN(28), r.IntN(24), r.IntN(60)),
				"wakes":   fmt.Sprintf("%02d:%02d", r.IntN(24), r.IntN(60)), "change": strconv.Itoa(r.IntN(41) - 20),
				"ward": strconv.Itoa(1 + r.IntN(3)),
			}
			if s != second {
				want = map[string]string{
					"dob": fmt.Sprintf("%d-%02d-%02d", 1920+r.IntN(106), 1+r.IntN(12), 1+r.IntN(28)),
					"age": strconv.Itoa(r.IntN(121)), "children_count": strconv.Itoa(r.IntN(12)),
					"temperature": fmt.Sprintf("%.1f", 34+r.Float64()*7), "has_children": strconv.FormatBool(r.IntN(2) == 0),
					"bed": s.Fields[4].Options[r.IntN(4)],
				}
			}
			pen := simulate.Pen{Width: 0.4 + r.Float64()*0.6, Shade: uint8(35 + r.IntN(100))}
			for k, v := range want {
				if r.IntN(8) == 0 {
					want[k] = ""
				} else {
					p.Answer(k, v, pen)
				}
			}
			c := simulate.Camera{W: 1500 + r.IntN(1200), Zoom: 0.6 + r.Float64()*0.35, Turn: float64(r.IntN(4)*90) + r.Float64()*16 - 8,
				Tilt: r.Float64() * 0.25, Curl: r.Float64() * 11, Shadow: r.Float64() * 0.6, Noise: r.Float64() * 16, Blur: r.IntN(4)}
			c.H = c.W * 4 / 3
			res, err := Page(jpg(t, p.Shoot(c, uint64(i)), 50+r.IntN(45)), s)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				unreadable++
				return
			}
			for k, a := range answers(res) {
				if k == "full_name" || k == "phone" {
					continue
				}
				switch {
				case a.State == Unsure:
					unsure++
				case a.Value == want[k]:
					read++
				default:
					wrong++
					t.Errorf("trial %d: %s = %q (%s), and %q was marked; pen %+v camera %+v", i, k, a.Value, a.State, want[k], pen, c)
				}
			}
		})
	}
	wg.Wait()
	t.Logf("%d photographs, %d could not be read at all; of the answers in the rest, %d right, %d passed to a person, %d wrong",
		trials, unreadable, read, unsure, wrong)
	if unreadable > trials/4 {
		t.Error("too many photographs were unreadable")
	}
}
