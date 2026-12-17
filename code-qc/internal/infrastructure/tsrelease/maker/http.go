package maker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// HTTP fetches over HTTP, each request bounded in time and size.
type HTTP struct {
	Client *http.Client
}

// NewHTTP returns a source whose requests time out after timeout.
func NewHTTP(timeout time.Duration) HTTP {
	return HTTP{Client: &http.Client{Timeout: timeout}}
}

// Get fetches url; an answer other than 200, or longer than limit bytes, is
// an error.
func (h HTTP) Get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: the answer is longer than %d bytes", url, limit)
	}
	return body, nil
}
