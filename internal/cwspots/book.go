// Package cwspots tracks the current CW station at each displayed frequency.
package cwspots

import (
	"strings"
	"time"

	"skimmaster/internal/router"
)

const Limit = 200

type Entry[T any] struct {
	KHz, Call string
	First     time.Time
	Hits      int
	Latest    T
}

// Book is owned by one output consumer. Entries remain in discovery order
// until replaced by a different station or evicted by capacity.
type Book[T any] struct{ entries []Entry[T] }

func (b *Book[T]) Observe(hz int64, call string, at time.Time, value T) bool {
	key := router.CWDisplayKHz(hz)
	call = strings.TrimSpace(call)
	for i := range b.entries {
		old := &b.entries[i]
		if old.KHz != key {
			continue
		}
		if strings.EqualFold(call, old.Call) {
			old.Latest = value
			old.Hits++
			return false
		}
		b.remove(i)
		break
	}
	if len(b.entries) == Limit {
		b.remove(len(b.entries) - 1)
	}
	b.entries = append(b.entries, Entry[T]{})
	copy(b.entries[1:], b.entries)
	b.entries[0] = Entry[T]{KHz: key, Call: call, First: at, Hits: 1, Latest: value}
	return true
}

func (b *Book[T]) remove(i int) {
	copy(b.entries[i:], b.entries[i+1:])
	b.entries = b.entries[:len(b.entries)-1]
}

func (b *Book[T]) Snapshot() []Entry[T] {
	return append([]Entry[T](nil), b.entries...)
}
