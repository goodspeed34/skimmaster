package receiver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	base, token string
	http        http.Client
}
type Status struct {
	Center     uint32 `json:"frequency_hz"`
	Rate       uint32 `json:"sample_rate"`
	Generation uint64 `json:"generation"`
	Blocks     uint64 `json:"blocks"`
	State      string `json:"state"`
	Retunable  bool   `json:"retunable"`
	Max        int    `json:"max_clients"`
}

func New(address, token string) (*Client, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, e := url.Parse(address)
	if e != nil || token == "" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.Scheme != "https" && (u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, fmt.Errorf("control requires EASYSPYSERV_CONTROL_TOKEN and HTTPS outside loopback")
	}
	return &Client{address, token, http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Request(ctx context.Context, center uint32, generation uint64) (s Status, err error) {
	method, path := "GET", "/v1/health"
	var b bytes.Buffer
	if center != 0 {
		method, path = "POST", "/v1/retune"
		json.NewEncoder(&b).Encode(map[string]any{"frequency_hz": center, "expected_generation": generation})
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, &b)
	if e != nil {
		return s, e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, e := c.http.Do(req)
	if e != nil {
		return s, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return s, fmt.Errorf("receiver control %s", resp.Status)
	}
	e = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&s)
	if e == nil && (s.State != "ready" || s.Rate == 0 || s.Center == 0 || s.Generation == 0 || center != 0 && s.Center != center) {
		e = fmt.Errorf("unconfirmed receiver")
	}
	return s, e
}
