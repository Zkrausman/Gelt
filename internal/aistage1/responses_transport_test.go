//go:build legacy_parked

package aistage1

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// net.Pipe substitutes only for the already-established TLS stream. The
// production http.Transport still serializes the request, handles response
// framing, and decides whether to reconnect. No listener, DNS or TLS peer.
func TestStage1HTTPTransmission(t *testing.T) {
	for _, scenario := range []string{"200", "101", "301", "302", "303", "307", "308", "429", "500", "502", "503", "504", "lost", "cancel", "truncated", "encoding", "encoding-overage"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var dials, requests atomic.Int32
			served := make(chan error, 1)
			rt := directTransport().(*http.Transport)
			defer rt.CloseIdleConnections()
			rt.DialContext = func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("unexpected cleartext connection")
			}
			rt.DialTLSContext = func(_ context.Context, network, addr string) (net.Conn, error) {
				if dials.Add(1) != 1 || network != "tcp" || addr != "api.openai.com:443" {
					return nil, errors.New("unexpected destination or retry")
				}
				client, peer := net.Pipe()
				go func() {
					defer func() { _ = peer.Close() }()
					served <- serveOne(peer, scenario, a.project, cancel, &requests)
				}()
				return client, nil
			}
			result, err := run(ctx, a, func() time.Time { return at }, func() string { return sentinel }, func() http.RoundTripper { return rt })
			select {
			case err := <-served:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no bounded HTTP exchange")
			}
			if dials.Load() != 1 || requests.Load() != 1 || result.Attempts != 1 {
				t.Fatalf("dials=%d requests=%d result=%+v", dials.Load(), requests.Load(), result)
			}
			switch scenario {
			case "200":
				if err != nil || result.Status != "reconciled" {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				checkState(t, openTestLedger(t, a), "settled", 0, 21780, 1, 0, 0)
			case "encoding-overage":
				if err != errOverrun || result.Status != "overrun_paused" {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				l := openTestLedger(t, a)
				checkState(t, l, "unknown", campaignLimit, 0, 0, 0, 1)
				var observed int64
				if err := l.db.QueryRow("SELECT observed_exposure FROM stage1_reservations").Scan(&observed); err != nil || observed != 2_315_280 {
					t.Fatalf("observed=%d err=%v", observed, err)
				}
			default:
				if err != errPending || result.Status != "pending" {
					t.Fatalf("result=%+v err=%v", result, err)
				}
				checkState(t, openTestLedger(t, a), "unknown", campaignLimit, 0, 0, 0, 0)
			}
			replay, replayErr := run(t.Context(), a, nil, nil, nil)
			if replay.Attempts != 0 || replay.BackstopVerified || replay.Status != result.Status || replayErr != err {
				t.Fatalf("replay=%+v err=%v", replay, replayErr)
			}
		})
	}
}

func serveOne(peer net.Conn, scenario, project string, cancel context.CancelFunc, requests *atomic.Int32) error {
	if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	req, err := http.ReadRequest(bufio.NewReader(peer))
	if err != nil {
		return err
	}
	defer func() { _ = req.Body.Close() }()
	body, err := io.ReadAll(req.Body)
	if err != nil || !bytes.Equal(body, smokeRequest()) || req.Host != "api.openai.com" ||
		req.Method != "POST" || req.RequestURI != "/v1/responses" || req.Proto != "HTTP/1.1" || !req.Close ||
		req.Header.Get("OpenAI-Project") != project || req.Header.Get("Authorization") != "Bearer "+sentinel ||
		req.Header.Get("Accept-Encoding") != "" || req.Header.Get("Idempotency-Key") != "" {
		return errors.New("unexpected transmitted request")
	}
	requests.Add(1)
	bodyText := validBody
	headers := ""
	contentLength := len(bodyText)
	switch scenario {
	case "encoding", "encoding-overage":
		headers = "Content-Encoding:\r\nContent-Encoding: gzip\r\n"
		if scenario == "encoding-overage" {
			bodyText = strings.NewReplacer(`"input_tokens":500`, `"input_tokens":70000`, `"total_tokens":580`, `"total_tokens":70080`).Replace(bodyText)
			contentLength = len(bodyText)
		}
		scenario = "200"
	case "101":
		// Hold the stream open. The client must close it without trying
		// to read the first byte of an upgraded protocol.
		if _, err := io.WriteString(peer, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: test\r\n\r\n"); err != nil {
			return err
		}
		var b [1]byte
		if _, err := peer.Read(b[:]); err != io.EOF {
			return fmt.Errorf("upgrade remained open: %w", err)
		}
		return nil
	case "lost":
		return nil
	case "cancel":
		cancel()
		return nil
	case "truncated":
		scenario = "200"
		bodyText = bodyText[:len(bodyText)/2]
	}
	_, err = fmt.Fprintf(peer, "HTTP/1.1 %s test\r\nLocation: https://redirect.invalid\r\nRetry-After: 0\r\n%sContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", scenario, headers, contentLength, bodyText)
	return err
}
