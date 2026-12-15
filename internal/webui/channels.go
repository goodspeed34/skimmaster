package webui

func (s *Server) Receiver(label string) {
	s.state.mu.Lock()
	s.state.receiver = label
	s.state.channels = nil
	s.state.mu.Unlock()
	s.broker.Publish(message("snapshot", s.state.Snapshot()))
}
func (s *Server) UpdateChannels(rows [][]string) {
	data := make([]Row, len(rows))
	s.state.mu.Lock()
	latest := make(map[string]*decoder, len(rows))
	for _, d := range s.state.dec {
		if d.channel == "" || d.lastSpot == "" || d.stats.SessionID != d.session {
			continue
		}
		if old := latest[d.channel]; old == nil || d.spotAt.After(old.spotAt) {
			latest[d.channel] = d
		}
	}
	for i, r := range rows {
		last := "—"
		if d := latest[r[0]]; d != nil && str(d.stats.Generation) == r[8] {
			last = d.lastSpot
		}
		data[i] = append(r, last)
	}
	s.state.channels = data
	s.state.mu.Unlock()
	s.broker.Publish(message("channels", data))
}
