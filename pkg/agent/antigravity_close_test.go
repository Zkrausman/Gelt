//go:build legacy_parked

package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type responseTransportFunc func(*http.Request) (*http.Response, error)

func (f responseTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type responseBodyWithErrors struct {
	reader   io.Reader
	readErr  error
	closeErr error
}

func (b *responseBodyWithErrors) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	return b.reader.Read(p)
}

func (b *responseBodyWithErrors) Close() error {
	return b.closeErr
}

func TestDispatchReturnsStatusAndBodyCloseErrors(t *testing.T) {
	closeErr := errors.New("synthetic body close failure")
	c := clientWithResponse(&http.Response{
		StatusCode: http.StatusBadGateway,
		Body:       &responseBodyWithErrors{reader: strings.NewReader(""), closeErr: closeErr},
	})

	_, err := c.Dispatch(context.Background(), InteractionPayload{})
	if !errors.Is(err, closeErr) {
		t.Fatalf("Dispatch() error = %v, want wrapped body close error", err)
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("Dispatch() error = %v, want HTTP status 502", err)
	}
}

func TestDispatchReturnsSuccessBodyCloseError(t *testing.T) {
	closeErr := errors.New("synthetic body close failure")
	c := clientWithResponse(&http.Response{
		StatusCode: http.StatusOK,
		Body:       &responseBodyWithErrors{reader: strings.NewReader(`{"session_id":"test"}`), closeErr: closeErr},
	})

	_, err := c.Dispatch(context.Background(), InteractionPayload{})
	if !errors.Is(err, closeErr) {
		t.Fatalf("Dispatch() error = %v, want wrapped body close error", err)
	}
}

func TestDispatchPreservesReadAndBodyCloseErrors(t *testing.T) {
	readErr := errors.New("synthetic body read failure")
	closeErr := errors.New("synthetic body close failure")
	c := clientWithResponse(&http.Response{
		StatusCode: http.StatusOK,
		Body:       &responseBodyWithErrors{readErr: readErr, closeErr: closeErr},
	})

	_, err := c.Dispatch(context.Background(), InteractionPayload{})
	if !errors.Is(err, readErr) {
		t.Errorf("Dispatch() error = %v, want wrapped body read error", err)
	}
	if !errors.Is(err, closeErr) {
		t.Errorf("Dispatch() error = %v, want wrapped body close error", err)
	}
}

func clientWithResponse(resp *http.Response) *client {
	return &client{
		config: Config{Endpoint: "http://synthetic.test/dispatch"},
		httpClient: &http.Client{Transport: responseTransportFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host != "synthetic.test" {
				return nil, errors.New("unexpected transport host")
			}
			return resp, nil
		})},
	}
}
