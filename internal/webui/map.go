package webui

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

type square struct {
	X, Y, W, H  float64
	Grid, Calls string
}
type arc struct{ D, Label string }
type geography struct {
	Squares []square
	Paths   []arc
}

var locator = regexp.MustCompile("^[A-R]{2}[0-9]{2}([A-X]{2})?$")
var stationID = regexp.MustCompile("^[A-Z0-9/]{3,16}$")

func stationCall(s string) bool {
	return stationID.MatchString(s) && strings.ContainsAny(s, "0123456789") && strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") && s != "RR73"
}

// Maidenhead indices advance east and north. Use tenths of a degree on
// the equirectangular chart, with the origin in the north-west corner.
func locate(grid string) (square, bool) {
	g := strings.ToUpper(grid)
	if !locator.MatchString(g) || g == "RR73" {
		return square{}, false
	}
	x := float64(g[0]-'A')*200 + float64(g[2]-'0')*20
	y := float64(g[1]-'A')*100 + float64(g[3]-'0')*10
	w, h := 20., 10.
	if len(g) == 6 {
		w /= 24
		h /= 24
		x += float64(g[4]-'A') * w
		y += float64(g[5]-'A') * h
	}
	return square{x, 1800 - y - h, w, h, g, ""}, true
}
func (s square) unit() [3]float64 {
	lon := (s.X + s.W/2 - 1800) * math.Pi / 1800
	lat := (900 - s.Y - s.H/2) * math.Pi / 1800
	return [3]float64{math.Cos(lat) * math.Cos(lon), math.Cos(lat) * math.Sin(lon), math.Sin(lat)}
}

// Spherical interpolation between square centers. Break at the date line.
func shortPath(a, b square) (string, int) {
	u, v := a.unit(), b.unit()
	theta := math.Acos(max(-1., min(1., u[0]*v[0]+u[1]*v[1]+u[2]*v[2])))
	if math.Sin(theta) < 1e-8 {
		return "", 0
	}
	n := max(2, int(math.Ceil(theta*180/math.Pi)))
	var d strings.Builder
	var prev, py float64
	for i := 0; i <= n; i++ {
		t := theta * float64(i) / float64(n)
		p, q := math.Sin(theta-t), math.Sin(t)
		x, y, z := p*u[0]+q*v[0], p*u[1]+q*v[1], p*u[2]+q*v[2]
		px := 1800 + 1800/math.Pi*math.Atan2(y, x)
		ny := 900 - 1800/math.Pi*math.Atan2(z, math.Hypot(x, y))
		if i == 0 {
			d.WriteByte('M')
		} else {
			if math.Abs(px-prev) > 1800 {
				edge := 3600.
				if prev < 1800 {
					edge = 0
				}
				mid := py + (ny-py)*(edge-prev)/(px+2*edge-3600-prev)
				fmt.Fprintf(&d, "L%.0f %.2fM%.0f %.2f", edge, mid, 3600-edge, mid)
			}
			d.WriteByte('L')
		}
		fmt.Fprintf(&d, "%.2f %.2f", px, ny)
		prev, py = px, ny
	}
	return d.String(), int(math.Round(theta * 6371.0088))
}
func plot(rows []Row) geography {
	byCall := map[string]square{}
	grids := map[string]square{}
	pairs := map[[2]string]bool{}
	for _, r := range rows {
		f := strings.Fields(strings.ToUpper(r[5]))
		if len(f) < 2 {
			continue
		}
		var call, grid string
		if r[1] == "WSPR" {
			if len(f) != 3 {
				continue
			}
			call, grid = f[0], f[1]
		} else if f[0] == "CQ" || f[0] == "DE" || f[0] == "QRZ" {
			if len(f) < 3 {
				continue
			}
			call, grid = f[len(f)-2], f[len(f)-1]
		} else {
			if len(f) < 2 || !stationCall(f[1]) {
				continue
			}
			call = f[1]
			if len(f) > 2 {
				grid = f[2]
			}
			if grid == "R" && len(f) == 4 {
				grid = f[3]
			}
			if stationCall(f[0]) {
				pairs[[2]string{min(f[0], f[1]), max(f[0], f[1])}] = true
			}
		}
		s, ok := locate(grid)
		if !ok || !stationCall(call) {
			continue
		}
		if _, ok := byCall[call]; !ok {
			byCall[call] = s
		}
		old := grids[s.Grid]
		s.Calls = old.Calls
		if !strings.Contains(" "+s.Calls+" ", " "+call+" ") {
			s.Calls = strings.TrimSpace(s.Calls + " " + call)
		}
		grids[s.Grid] = s
	}
	out := geography{[]square{}, []arc{}}
	for _, s := range grids {
		out.Squares = append(out.Squares, s)
	}
	for pair := range pairs {
		a, b := byCall[pair[0]], byCall[pair[1]]
		if a.Grid == "" || b.Grid == "" || a.Grid == b.Grid {
			continue
		}
		d, km := shortPath(a, b)
		if d != "" {
			out.Paths = append(out.Paths, arc{d, fmt.Sprintf("%s (%s) ↔ %s (%s) · %d km", pair[0], a.Grid, pair[1], b.Grid, km)})
		}
	}
	sort.Slice(out.Squares, func(i, j int) bool { return out.Squares[i].Grid < out.Squares[j].Grid })
	sort.Slice(out.Paths, func(i, j int) bool { return out.Paths[i].Label < out.Paths[j].Label })
	return out
}
