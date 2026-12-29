package infisical

import (
	"crypto/tls"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/whynpc9/CtxFerry/internal/provider"
)

// Never wrap the transport error. Even url.Error without its body can
// disclose the full locator. Client.Timeout covers the response body too.
func (a *adapter) getWithRetry(req *http.Request) (*http.Response, error) {
	client := *a.client
	deadline := time.Now().Add(20 * time.Second)
	ctx := req.Context()
	delays := [...]time.Duration{250 * time.Millisecond, 750 * time.Millisecond}
	for attempt := 1; ; attempt++ {
		client.Timeout = min(8*time.Second, time.Until(deadline))
		if client.Timeout <= 0 {
			return nil, &provider.ErrProviderUnreachable{Cause: "timeout", Attempts: attempt - 1}
		}
		resp, err := client.Do(req)
		var cause string
		var retryAfter time.Duration
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var cert *tls.CertificateVerificationError
			if errors.As(err, &cert) {
				return nil, errResponse
			}
			cause = transportCause(err)
		} else {
			switch resp.StatusCode {
			case 429, 500, 502, 503, 504:
				cause = "http-" + strconv.Itoa(resp.StatusCode)
			default:
				return resp, nil
			}
			if n, e := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 32); e == nil {
				retryAfter = time.Duration(min(n, 2)) * time.Second
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
		}
		if attempt > len(delays) {
			return nil, &provider.ErrProviderUnreachable{Cause: cause, Attempts: attempt}
		}
		delay := max(retryAfter, delays[attempt-1]+rand.N(50*time.Millisecond))
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(delay, time.Until(deadline))):
		}
	}
}

func transportCause(err error) string {
	var dns *net.DNSError
	var op *net.OpError
	var netErr net.Error
	var tlsHeader tls.RecordHeaderError
	switch {
	case errors.As(err, &dns):
		return "dns"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connect-refused"
	case errors.As(err, &op) && op.Op == "dial" && op.Timeout():
		return "connect-timeout"
	case errors.As(err, &tlsHeader) || strings.Contains(err.Error(), "TLS handshake") || strings.Contains(err.Error(), "tls:"):
		return "tls-handshake"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "connection-reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	default:
		return "network"
	}
}
