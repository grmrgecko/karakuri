package notification

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// chatHTTPError preserves retry information without retaining provider bodies.
type chatHTTPError struct {
	code       int
	retryAfter time.Duration
}

func (e *chatHTTPError) Error() string { return fmt.Sprintf("provider HTTP status %d", e.code) }

// chatRetryDelay returns a bounded Retry-After from the provider.
func chatRetryDelay(err error) time.Duration {
	var response *chatHTTPError
	if errors.As(err, &response) {
		return response.retryAfter
	}
	return 0
}

// chatJSON reads a bounded JSON response from a configured chat server.
func chatJSON(hc *http.Client, req *http.Request, out any) error {
	response, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		return &chatHTTPError{code: response.StatusCode, retryAfter: time.Duration(max(0, min(seconds, 86400))) * time.Second}
	}
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(out)
}
