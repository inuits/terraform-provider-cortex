// Package cortexapi is a small HTTP client for the parts of the Cortex API
// this provider manages: ruler rule groups and Alertmanager configuration.
package cortexapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	rulesPath        = "/api/v1/rules"
	alertmanagerPath = "/api/v1/alerts"

	// DefaultMaxRetries is how many times a failed request is retried.
	DefaultMaxRetries = 3
	// DefaultRetryWait is the wait before the first retry; it doubles on
	// every further retry.
	DefaultRetryWait = time.Second
	// maxRetryWait caps the wait between retries, also when the server asks
	// for longer with Retry-After.
	maxRetryWait = 30 * time.Second

	// maxErrorBody is how much of an error response is kept in the error.
	maxErrorBody = 512
)

// ErrNotFound is returned when Cortex answers 404 Not Found.
var ErrNotFound = errors.New("requested resource not found")

// APIError is returned for any other non-2xx response.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Status     string
	Body       string
}

func (e *APIError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("cortex: %s %s: %s", e.Method, e.Path, e.Status)
	}
	return fmt.Sprintf("cortex: %s %s: %s: %s", e.Method, e.Path, e.Status, e.Body)
}

// Config configures a Client.
type Config struct {
	// Address is the base URL of Cortex, e.g. https://cortex.example.com or
	// https://example.com/cortex.
	Address string
	// TenantID is sent as X-Scope-OrgID. When APIKey is set it is also the
	// basic auth user name.
	TenantID string
	// APIKey is sent as basic auth password.
	APIKey string
	// UserAgent is sent as User-Agent.
	UserAgent string
	// HTTPClient is used for requests. Defaults to a client with a 60 s
	// timeout.
	HTTPClient *http.Client
	// MaxRetries is how many times a request is retried after a network error
	// or a 429/5xx response. Nil means DefaultMaxRetries; 0 disables retries.
	MaxRetries *int
	// RetryWait is the wait before the first retry. Zero means
	// DefaultRetryWait.
	RetryWait time.Duration
}

// Client talks to the Cortex API.
type Client struct {
	base       *url.URL
	tenantID   string
	apiKey     string
	userAgent  string
	httpClient *http.Client
	maxRetries int
	retryWait  time.Duration
}

// New returns a Client for the given configuration.
func New(cfg Config) (*Client, error) {
	if cfg.Address == "" {
		return nil, errors.New("cortex: address is required")
	}
	base, err := url.Parse(cfg.Address)
	if err != nil {
		return nil, fmt.Errorf("cortex: invalid address %q: %w", cfg.Address, err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, fmt.Errorf("cortex: address %q must start with http:// or https://", cfg.Address)
	}
	base.RawQuery = ""
	base.Fragment = ""

	c := &Client{
		base:       base,
		tenantID:   cfg.TenantID,
		apiKey:     cfg.APIKey,
		userAgent:  cfg.UserAgent,
		httpClient: cfg.HTTPClient,
		maxRetries: DefaultMaxRetries,
		retryWait:  cfg.RetryWait,
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	if cfg.MaxRetries != nil {
		c.maxRetries = *cfg.MaxRetries
	}
	if c.retryWait <= 0 {
		c.retryWait = DefaultRetryWait
	}
	return c, nil
}

// SetRuleGroup creates or replaces a rule group in a namespace. content is
// the rule group as YAML and is sent unchanged.
func (c *Client) SetRuleGroup(ctx context.Context, namespace string, content []byte) error {
	_, err := c.do(ctx, http.MethodPost, rulesPath+"/"+url.PathEscape(namespace), content)
	return err
}

// GetRuleGroup returns a rule group as YAML, as Cortex stores it.
func (c *Client) GetRuleGroup(ctx context.Context, namespace, name string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, rulesPath+"/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil)
}

// DeleteRuleGroup deletes a rule group.
func (c *Client) DeleteRuleGroup(ctx context.Context, namespace, name string) error {
	_, err := c.do(ctx, http.MethodDelete, rulesPath+"/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil)
	return err
}

// AlertmanagerConfig is the Alertmanager configuration of a tenant.
type AlertmanagerConfig struct {
	TemplateFiles      map[string]string `yaml:"template_files"`
	AlertmanagerConfig string            `yaml:"alertmanager_config"`
}

// SetAlertmanagerConfig creates or replaces the Alertmanager configuration.
func (c *Client) SetAlertmanagerConfig(ctx context.Context, cfg AlertmanagerConfig) error {
	payload, err := yaml.Marshal(&cfg)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPost, alertmanagerPath, payload)
	return err
}

// GetAlertmanagerConfig returns the Alertmanager configuration.
func (c *Client) GetAlertmanagerConfig(ctx context.Context) (*AlertmanagerConfig, error) {
	body, err := c.do(ctx, http.MethodGet, alertmanagerPath, nil)
	if err != nil {
		return nil, err
	}
	var cfg AlertmanagerConfig
	if err := yaml.Unmarshal(body, &cfg); err != nil {
		return nil, fmt.Errorf("cortex: unable to parse Alertmanager configuration: %w", err)
	}
	return &cfg, nil
}

// DeleteAlertmanagerConfig deletes the Alertmanager configuration.
func (c *Client) DeleteAlertmanagerConfig(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodDelete, alertmanagerPath, nil)
	return err
}

// do sends a request, retrying network errors and 429/5xx responses, and
// returns the response body of a 2xx response.
func (c *Client) do(ctx context.Context, method, path string, payload []byte) ([]byte, error) {
	target := strings.TrimSuffix(c.base.String(), "/") + path

	wait := c.retryWait
	for attempt := 0; ; attempt++ {
		body, retryAfter, err := c.once(ctx, method, target, path, payload)
		if err == nil || attempt >= c.maxRetries || !retryable(ctx, err) {
			return body, err
		}

		delay := wait
		if retryAfter > 0 {
			delay = retryAfter
		}
		if delay > maxRetryWait {
			delay = maxRetryWait
		}
		log.Printf("[WARN] cortex: %s %s failed (%s), retry %d of %d in %s", method, path, err, attempt+1, c.maxRetries, delay)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		wait *= 2
	}
}

func (c *Client) once(ctx context.Context, method, target, path string, payload []byte) ([]byte, time.Duration, error) {
	var reqBody io.Reader
	if payload != nil {
		reqBody = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reqBody)
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/yaml")
	}
	if c.tenantID != "" {
		req.Header.Set("X-Scope-OrgID", c.tenantID)
	}
	if c.apiKey != "" {
		req.SetBasicAuth(c.tenantID, c.apiKey)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		body, err := io.ReadAll(resp.Body)
		return body, 0, err
	}

	if resp.StatusCode == http.StatusNotFound {
		return nil, 0, ErrNotFound
	}

	msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	return nil, retryAfter(resp), &APIError{
		Method:     method,
		Path:       path,
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Body:       strings.TrimSpace(string(msg)),
	}
}

// retryable reports whether a failed request is worth retrying.
func retryable(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, ErrNotFound) {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusTooManyRequests,
			http.StatusInternalServerError,
			http.StatusBadGateway,
			http.StatusServiceUnavailable,
			http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	// Network errors: connection refused, reset, timeouts, ...
	return true
}

// retryAfter reads a Retry-After header given in seconds.
func retryAfter(resp *http.Response) time.Duration {
	s, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || s <= 0 {
		return 0
	}
	return time.Duration(s) * time.Second
}
