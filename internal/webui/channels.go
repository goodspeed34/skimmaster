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
	for i, r := range rows {
		data[i] = r
	}
	s.state.mu.Lock()
	s.state.channels = data
	s.state.mu.Unlock()
	s.broker.Publish(message("channels", data))
}
