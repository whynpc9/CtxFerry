package infisical

import (
	"bufio"
	"net"
	"net/http"
	"testing"
	"time"
)

// The sockets are real because the error codes differ between systems.
func TestTransportCause(t *testing.T) {
	for _, tt := range []struct {
		want  string
		serve func(net.Listener)
	}{
		{"connect-refused", func(l net.Listener) { l.Close() }},
		{"connection-reset", func(l net.Listener) {
			go func() {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				_, _ = http.ReadRequest(bufio.NewReader(conn))
				_ = conn.(*net.TCPConn).SetLinger(0)
				conn.Close()
			}()
		}},
	} {
		t.Run(tt.want, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			tt.serve(l)
			client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 30 * time.Second}
			resp, err := client.Get("http://" + l.Addr().String())
			if err == nil {
				resp.Body.Close()
				t.Fatal("expected a transport error")
			}
			if got := transportCause(err); got != tt.want {
				t.Errorf("cause %q, want %q: %v", got, tt.want, err)
			}
		})
	}
}
