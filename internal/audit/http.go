package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/MaxPa1/go-metrics/internal/retry"
)

const defaultHTTPTimeout = 5 * time.Second

type httpStatusError int

func (s httpStatusError) Error() string {
	return fmt.Sprintf("audit server responded with status %d", int(s))
}

func isRetriableAuditError(err error) bool {
	var status httpStatusError
	if errors.As(err, &status) {
		return status >= 500 && status < 600
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return retry.IsRetriableNetError(err) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// HTTPObserver отправляет события аудита POST-запросом на заданный URL.
type HTTPObserver struct {
	url    string
	client *http.Client
}

// NewHTTPObserver создаёт наблюдателя; при client == nil используется клиент с таймаутом по умолчанию.
func NewHTTPObserver(rawURL string, client *http.Client) (*HTTPObserver, error) {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse audit url: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("audit url must be absolute http(s) URL, got %q", rawURL)
	}
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &HTTPObserver{url: u.String(), client: client}, nil
}

// Notify отправляет событие на сервер аудита.
func (o *HTTPObserver) Notify(ctx context.Context, e Event) error {
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal audit event: %w", err)
	}

	return retry.Do(ctx, isRetriableAuditError, func() error {
		return o.post(ctx, body)
	})
}

func (o *HTTPObserver) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create audit request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return fmt.Errorf("send audit event: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return httpStatusError(resp.StatusCode)
	}
	return nil
}
