package transport

import "time"

const (
	backoffBase   = time.Second
	backoffMax    = 60 * time.Second
	backoffJitter = 0.2 // ±20%
	backoffSteps  = 6   // 1, 2, 4, 8, 16, 32 seconds, then backoffMax
)

// backoff produces the reconnect delays of spec section 6.2.
type backoff struct {
	attempt int
	rnd     func() float64 // returns a value in [0, 1)
}

func (b *backoff) next() time.Duration {
	d := backoffMax
	if b.attempt < backoffSteps {
		d = backoffBase << b.attempt
		b.attempt++
	}
	return d + time.Duration(float64(d)*backoffJitter*(2*b.rnd()-1))
}

func (b *backoff) reset() { b.attempt = 0 }
