package sample

import "math"

// dice fall the same way every time, so that a picture that is drawn again
// changes only where the app did. The numbers are those of splitmix64.
type dice struct{ state uint64 }

func (d *dice) next() uint64 {
	d.state += 0x9e3779b97f4a7c15
	z := d.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// part is at least zero and less than one.
func (d *dice) part() float64 { return float64(d.next()>>11) / (1 << 53) }

// below is a whole number from zero up to n, without n.
func (d *dice) below(n int) int { return int(d.part() * float64(n)) }

// wait is around one, often less and now and then far more.
func (d *dice) wait() float64 { return -math.Log(1 - d.part()) }

// sway is around zero, on both sides alike.
func (d *dice) sway() float64 {
	return math.Sqrt(2*d.wait()) * math.Cos(2*math.Pi*d.part())
}
