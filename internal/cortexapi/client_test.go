package cortexapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func intPtr(i int) *int { return &i }

func newTestClient(t *testing.T, h http.HandlerFunc, cfg Config) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	if cfg.Address == "" {
		cfg.Address = srv.URL
	}
	cfg.RetryWait = time.Millisecond
	c, err := New(cfg)
	require.NoError(t, err)
	return c
}

func TestNewRejectsBadAddress(t *testing.T) {
	for _, addr := range []string{"", "cortex:8080", "ftp://cortex", "http://[::1"} {
		_, err := New(Config{Address: addr})
		require.Error(t, err, addr)
	}
}

func TestRequestHeadersAndPath(t *testing.T) {
	var got *http.Request
	var body []byte
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
	}, Config{TenantID: "team-a", APIKey: "secret", UserAgent: "terraform-provider-cortex/test"})

	err := c.SetRuleGroup(context.Background(), "ns/with slash", []byte("name: x\n"))
	require.NoError(t, err)

	require.Equal(t, http.MethodPost, got.Method)
	require.Equal(t, "/api/v1/rules/ns%2Fwith%20slash", got.URL.EscapedPath())
	require.Equal(t, "team-a", got.Header.Get("X-Scope-OrgID"))
	require.Equal(t, "application/yaml", got.Header.Get("Content-Type"))
	require.Equal(t, "terraform-provider-cortex/test", got.Header.Get("User-Agent"))
	user, pass, ok := got.BasicAuth()
	require.True(t, ok)
	require.Equal(t, "team-a", user)
	require.Equal(t, "secret", pass)
	require.Equal(t, "name: x\n", string(body))
}

func TestAddressWithPathPrefix(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		_, _ = w.Write([]byte("name: x\n"))
	}))
	t.Cleanup(srv.Close)

	c, err := New(Config{Address: srv.URL + "/cortex/"})
	require.NoError(t, err)
	_, err = c.GetRuleGroup(context.Background(), "default", "x")
	require.NoError(t, err)
	require.Equal(t, "/cortex/api/v1/rules/default/x", path)
}

func TestNoTenantNoAuthHeaders(t *testing.T) {
	var got *http.Request
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
	}, Config{})
	require.NoError(t, c.DeleteRuleGroup(context.Background(), "default", "x"))
	require.Empty(t, got.Header.Get("X-Scope-OrgID"))
	require.Empty(t, got.Header.Get("Authorization"))
}

func TestNotFound(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "group does not exist", http.StatusNotFound)
	}, Config{})

	_, err := c.GetRuleGroup(context.Background(), "default", "x")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = c.GetAlertmanagerConfig(context.Background())
	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, int32(2), calls.Load(), "404 must not be retried")
}

func TestRetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		require.Equal(t, "name: x\n", string(body), "body must be resent on retry")
		if calls.Add(1) < 3 {
			http.Error(w, "ruler not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}, Config{})

	require.NoError(t, c.SetRuleGroup(context.Background(), "default", []byte("name: x\n")))
	require.Equal(t, int32(3), calls.Load())
}

func TestRetriesAtMostThreeTimes(t *testing.T) {
	for _, status := range []int{429, 500, 502, 503, 504} {
		var calls atomic.Int32
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Error(w, "busy", status)
		}, Config{})

		_, err := c.GetRuleGroup(context.Background(), "default", "x")
		var apiErr *APIError
		require.True(t, errors.As(err, &apiErr), "status %d: %v", status, err)
		require.Equal(t, status, apiErr.StatusCode)
		require.Equal(t, "busy", apiErr.Body)
		require.Equal(t, int32(1+DefaultMaxRetries), calls.Load(), "status %d", status)
	}
}

func TestNoRetryOnClientError(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unable to decoded rule group", http.StatusBadRequest)
	}, Config{})

	err := c.SetRuleGroup(context.Background(), "default", []byte("nonsense: ["))
	require.EqualError(t, err, "cortex: POST /api/v1/rules/default: 400 Bad Request: unable to decoded rule group")
	require.Equal(t, int32(1), calls.Load())
}

func TestRetriesDisabled(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}, Config{MaxRetries: intPtr(0)})

	_, err := c.GetRuleGroup(context.Background(), "default", "x")
	require.Error(t, err)
	require.Equal(t, int32(1), calls.Load())
}

func TestRetriesNetworkErrors(t *testing.T) {
	// Nothing listens on this port.
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()

	c, err := New(Config{Address: addr, RetryWait: time.Millisecond, MaxRetries: intPtr(2)})
	require.NoError(t, err)
	start := time.Now()
	_, err = c.GetRuleGroup(context.Background(), "default", "x")
	require.Error(t, err)
	require.Less(t, time.Since(start), 5*time.Second)
}

func TestRetryStopsWhenContextIsCancelled(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	c, err := New(Config{Address: srv.URL, RetryWait: time.Hour})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = c.GetRuleGroup(ctx, "default", "x")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, int32(1), calls.Load())
}

func TestRetryAfterHeader(t *testing.T) {
	resp := &http.Response{Header: http.Header{"Retry-After": []string{"2"}}}
	require.Equal(t, 2*time.Second, retryAfter(resp))
	resp.Header.Set("Retry-After", "Wed, 21 Oct 2015 07:28:00 GMT")
	require.Equal(t, time.Duration(0), retryAfter(resp))
}

func TestAlertmanagerConfigRoundTrip(t *testing.T) {
	var stored []byte
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/alerts", r.URL.Path)
		switch r.Method {
		case http.MethodPost:
			stored, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			_, _ = w.Write(stored)
		}
	}, Config{})

	in := AlertmanagerConfig{
		AlertmanagerConfig: "route:\n  receiver: x\n",
		TemplateFiles:      map[string]string{"t": "{{ define \"x\" }}{{ end }}"},
	}
	require.NoError(t, c.SetAlertmanagerConfig(context.Background(), in))
	out, err := c.GetAlertmanagerConfig(context.Background())
	require.NoError(t, err)
	require.Equal(t, in, *out)
}
