package pages

import "github.com/egoist/mygo/ui"

// smooth is a soft curve through points in order of x. Between two points it
// stays between their values, so a chart never shows a peak that no day had.
type smooth struct{ x, y, slope []float32 }

func newSmooth(x, y []float32) smooth {
	c := smooth{x: x, y: y, slope: make([]float32, len(x))}
	last := len(x) - 1
	if last < 2 {
		return c // between two points alone it eases from one to the other
	}
	rise := make([]float32, last)
	for i := range rise {
		rise[i] = (y[i+1] - y[i]) / (x[i+1] - x[i])
	}
	c.slope[0], c.slope[last] = rise[0], rise[last-1]
	for i := 1; i < last; i++ {
		// Flat at a turn, else the harmonic mean of the slopes beside it.
		if a, b := rise[i-1], rise[i]; a*b > 0 {
			c.slope[i] = 2 * a * b / (a + b)
		}
	}
	return c
}

// at is the curve's value a fraction f of the way from point i to the next.
func (c smooth) at(i int, f float32) float32 {
	if i >= len(c.x)-1 {
		return c.y[len(c.y)-1]
	}
	h, f2, f3 := c.x[i+1]-c.x[i], f*f, f*f*f
	return (2*f3-3*f2+1)*c.y[i] + (f3-2*f2+f)*h*c.slope[i] + (3*f2-2*f3)*c.y[i+1] + (f3-f2)*h*c.slope[i+1]
}

func (c smooth) addTo(p *ui.Path) {
	if len(c.x) < 2 {
		return
	}
	p.MoveTo(c.x[0], c.y[0])
	for i := range len(c.x) - 1 {
		h := (c.x[i+1] - c.x[i]) / 3
		p.CubeTo(c.x[i]+h, c.y[i]+c.slope[i]*h, c.x[i+1]-h, c.y[i+1]-c.slope[i+1]*h, c.x[i+1], c.y[i+1])
	}
}
