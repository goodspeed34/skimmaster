package router

// Source is immutable for one connection. Done closes on disconnect.
type Source struct {
	Generation uint64
	Done       <-chan struct{}
}

type Sink interface {
	Offer(Source, []byte)
}

// Router is configured before dispatch begins. Sinks must copy before returning.
type Router map[string][]Sink

func (r Router) Dispatch(stream string, src Source, b []byte) {
	if src.Generation == 0 || len(b) == 0 {
		return
	}
	select {
	case <-src.Done:
		return
	default:
	}
	for _, sink := range r[stream] {
		sink.Offer(src, b)
	}
}
