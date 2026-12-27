package network

import (
	"bufio"
	"context"
	"fmt"
	"github.com/shady-labs/cockblock-api/internal/radar"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestRadarRequest(t *testing.T) {
	for _, valid := range []bool{true, false} {
		var lookups int
		tr := fake(0, 0, &lookups)
		tr.radar = &radar.Home
		accept := make(chan string, 1)
		tr.dial = func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				server.SetDeadline(time.Now().Add(2 * time.Second))
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil {
					close(accept)
					return
				}
				accept <- req.Header.Get("Accept")
				body := "<html>fallback</html>"
				if valid {
					body = `<head><link rel="canonical" href="https://pninefive.xyz/"/></head>`
				}
				fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
			}()
			return client, nil
		}
		r := tr.probe(t.Context(), "http", "http://fixture.invalid/", time.Second, 0)
		if lookups != 1 || r.Code != 200 || <-accept != "text/html" {
			t.Fatal(r)
		}
		if valid && (r.Detail != "HTTP 200 (radar verified)" || r.State != "operational") || !valid && (r.State != "down" || r.Latency != nil) {
			t.Fatal(r)
		}
	}
}
