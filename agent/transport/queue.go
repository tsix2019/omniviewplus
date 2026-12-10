package transport

import "time"

// item is one collected report waiting to be sent. body is the marshalled
// Report without age_ms; keeping bytes instead of message structs keeps the
// buffer to a few kilobytes per report.
type item struct {
	at   time.Time
	body []byte
}

// queue is a bounded FIFO that drops its oldest item when full.
type queue struct {
	items []item
	limit int
}

// queueCap is the buffer capacity of spec section 6.2: max(120, 600/interval).
func queueCap(interval time.Duration) int {
	secs := int(interval / time.Second)
	if secs < 1 {
		secs = 1
	}
	return max(120, 600/secs)
}

func (q *queue) setLimit(n int) {
	q.limit = n
	q.trim()
}

func (q *queue) trim() {
	over := len(q.items) - q.limit
	if over <= 0 {
		return
	}
	n := copy(q.items, q.items[over:])
	clear(q.items[n:])
	q.items = q.items[:n]
}

func (q *queue) push(it item) {
	q.items = append(q.items, it)
	q.trim()
}

func (q *queue) len() int   { return len(q.items) }
func (q *queue) peek() item { return q.items[0] }

func (q *queue) pop() {
	n := copy(q.items, q.items[1:])
	q.items[n] = item{}
	q.items = q.items[:n]
}
