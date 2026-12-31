package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"resty.dev/v3"
)

const (
	USER_AGENT      = "testers (+https://github.com/soumitsalman/beans-search)"
	SEARCH_TIMEOUT  = time.Minute
	RETRY_COUNT     = 3
	RETRY_DELAY     = 10 * time.Second
	JOURNAL_TIMEOUT = 5 * time.Minute
)

var (
	ErrBusy        = errors.New("search capacity is full")
	ErrUnavailable = errors.New("search unavailable")
	ErrBadGateway  = errors.New("invalid search response")
)

// ConfigureLimits runs before serving. Empty settings retain the existing
// caller and provider limits. Process capacity is separate from caller quota.
func (engine *SearchEngine) ConfigureLimits(max_active, budget string) error {
	var n int
	var d time.Duration
	var err error
	if max_active = strings.TrimSpace(max_active); max_active != "" {
		n, err = strconv.Atoi(max_active)
		if err != nil || n < 1 || n > 1024 {
			return errors.New("SEARCH_MAX_IN_FLIGHT must be between 1 and 1024")
		}
	}
	if budget = strings.TrimSpace(budget); budget != "" {
		d, err = time.ParseDuration(budget)
		if err != nil || d <= 0 || d > 9*time.Second {
			return errors.New("SEARCH_BUDGET must be positive and at most 9s for the HTTP drain window")
		}
	}
	engine.max_active, engine.budget = n, d
	return nil
}

func (engine *SearchEngine) MaxInFlight() int {
	if engine == nil {
		return 0
	}
	return engine.max_active
}

func (engine *SearchEngine) Budget() time.Duration {
	if engine == nil {
		return 0
	}
	return engine.budget
}

// Preserve the existing per-provider timeout and retry policy. When set,
// the shared request deadline also covers retries and subsequent providers.
func newProviderClient() *resty.Client {
	return resty.New().
		SetTimeout(SEARCH_TIMEOUT).
		SetRetryCount(RETRY_COUNT).
		SetRetryWaitTime(RETRY_DELAY).
		AddContentTypeDecoder("json", decodeProviderResponse).
		SetHeader("User-Agent", USER_AGENT)
}

// Resty's stream decoder accepts several concatenated objects and can
// overwrite valid records with a later empty array. Require one document.
func decodeProviderResponse(r io.Reader, result any) error {
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(result); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrBadGateway
	}
	return nil
}

// Keep URLs, provider bodies and request text out of errors and logs.
func providerError(status int) error {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return ErrUnavailable
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return context.DeadlineExceeded
	default:
		return ErrBadGateway
	}
}

func classifyFailure(err error) error {
	var timeout net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return context.DeadlineExceeded
	case errors.Is(err, ErrUnavailable):
		return ErrUnavailable
	default:
		return ErrBadGateway
	}
}
