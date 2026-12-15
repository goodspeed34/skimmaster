package webui

import "testing"

func TestWorkerFilters(t *testing.T) {
	for _, tc := range []struct {
		hide, run bool
		want      int
	}{{false, false, 4}, {true, false, 3}, {false, true, 1}, {true, true, 1}} {
		var v page
		for _, x := range [][2]string{{"running", "in range"}, {"stopped", "out of range"}, {"backoff", "in range"}, {"stopped", "disabled"}} {
			r := make(Row, 23)
			r[3], r[19] = x[0], x[1]
			v.Workers = append(v.Workers, r)
		}
		v.filterWorkers(tc.hide, tc.run)
		if v.WorkerTotal != 4 || len(v.Workers) != tc.want || v.Workers[0][3] != "running" {
			t.Fatal(tc, v.Workers)
		}
	}
}
