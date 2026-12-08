package audit

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/MaxPa1/go-metrics/internal/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type recordingObserver struct {
	mu     sync.Mutex
	events []Event
	block  chan struct{}
	closed bool
}

func (o *recordingObserver) Notify(ctx context.Context, e Event) error {
	if o.block != nil {
		select {
		case <-o.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, e)
	return nil
}

func (o *recordingObserver) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	return nil
}

func (o *recordingObserver) snapshot() ([]Event, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]Event(nil), o.events...), o.closed
}

func TestAuditor_NoObservers(t *testing.T) {
	a := NewAuditor(zap.NewNop().Sugar())
	a.Notify(NewEvent([]string{"Alloc"}, "127.0.0.1"))
	require.NoError(t, a.Close(context.Background()))
	require.NoError(t, a.Close(context.Background()))
}

func TestAuditor_FanOutAndDrainOnClose(t *testing.T) {
	o1, o2 := &recordingObserver{block: make(chan struct{})}, &recordingObserver{}
	a := NewAuditor(zap.NewNop().Sugar(), o1, o2)

	var want []Event
	for i := 0; i < 10; i++ {
		e := Event{TS: int64(i)}
		want = append(want, e)
		a.Notify(e)
	}
	assert.Eventually(t, func() bool {
		events, _ := o2.snapshot()
		return len(events) == 1
	}, time.Second, time.Millisecond)
	close(o1.block)
	require.NoError(t, a.Close(context.Background()))

	for _, o := range []*recordingObserver{o1, o2} {
		events, closed := o.snapshot()
		assert.Equal(t, want, events)
		assert.True(t, closed)
	}
}

func TestAuditor_SlowObserverDoesNotBlock(t *testing.T) {
	slow := &recordingObserver{block: make(chan struct{})}
	a := NewAuditor(zap.NewNop().Sugar(), slow)

	const total = queueSize * 2
	done := make(chan struct{})
	go func() {
		for i := 0; i < total; i++ {
			a.Notify(NewEvent([]string{"m"}, "127.0.0.1"))
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Notify blocked on slow observer")
	}

	close(slow.block)
	require.NoError(t, a.Close(context.Background()))

	events, _ := slow.snapshot()
	assert.Less(t, len(events), total, "overflowing events must be dropped")
}

func TestAuditor_CloseTimeoutCancelsDelivery(t *testing.T) {
	stuck := &recordingObserver{block: make(chan struct{})}
	a := NewAuditor(zap.NewNop().Sugar(), stuck)
	a.Notify(NewEvent([]string{"m"}, "127.0.0.1"))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	require.ErrorIs(t, a.Close(ctx), context.DeadlineExceeded)
	_, closed := stuck.snapshot()
	assert.True(t, closed)
}

func TestFileObserver_AppendsLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	require.NoError(t, os.WriteFile(path, []byte(`{"existing":true}`+"\n"), 0o600))

	o, err := NewFileObserver(path)
	require.NoError(t, err)

	e1 := Event{TS: 1, Metrics: []string{"Alloc", "Frees"}, IPAddress: "192.168.0.42"}
	e2 := Event{TS: 2, Metrics: []string{"PollCount"}, IPAddress: "10.0.0.1"}
	require.NoError(t, o.Notify(context.Background(), e1))
	require.NoError(t, o.Notify(context.Background(), e2))
	require.NoError(t, o.Close())

	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { assert.NoError(t, f.Close()) }()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	require.NoError(t, sc.Err())
	require.Len(t, lines, 3)
	assert.Equal(t, `{"existing":true}`, lines[0])
	assert.JSONEq(t, `{"ts":1,"metrics":["Alloc","Frees"],"ip_address":"192.168.0.42"}`, lines[1])
	assert.JSONEq(t, `{"ts":2,"metrics":["PollCount"],"ip_address":"10.0.0.1"}`, lines[2])
}

func TestFileObserver_ConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	o, err := NewFileObserver(path)
	require.NoError(t, err)

	var wg sync.WaitGroup
	var want []Event
	for i := range 32 {
		e := Event{TS: int64(i)}
		want = append(want, e)
		wg.Go(func() {
			assert.NoError(t, o.Notify(context.Background(), e))
		})
	}
	wg.Wait()
	require.NoError(t, o.Close())
	require.ErrorIs(t, o.Notify(context.Background(), Event{}), os.ErrClosed)

	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { assert.NoError(t, f.Close()) }()
	var got []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Event
		require.NoError(t, json.Unmarshal(sc.Bytes(), &e))
		got = append(got, e)
	}
	require.NoError(t, sc.Err())
	assert.ElementsMatch(t, want, got)
}

func TestFileObserver_InvalidPath(t *testing.T) {
	_, err := NewFileObserver(filepath.Join(t.TempDir(), "no-such-dir", "audit.log"))
	assert.Error(t, err)
}

func TestHTTPObserver_Post(t *testing.T) {
	var got Event
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NoError(t, json.Unmarshal(body, &got))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	o, err := NewHTTPObserver(srv.URL+"/audit", nil)
	require.NoError(t, err)

	e := Event{TS: 42, Metrics: []string{"Alloc"}, IPAddress: "192.168.0.42"}
	require.NoError(t, o.Notify(context.Background(), e))
	assert.Equal(t, e, got)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestHTTPObserver_Retries(t *testing.T) {
	delays := retry.Delays
	retry.Delays = []time.Duration{0, 0}
	t.Cleanup(func() { retry.Delays = delays })

	for _, tt := range []struct {
		name     string
		statuses []int // 0 имитирует сброс соединения.
		wantErr  bool
	}{
		{"temporary failures", []int{0, 503, 204}, false},
		{"client error", []int{400}, true},
		{"persistent server error", []int{500, 500, 500}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := Event{TS: 42, Metrics: []string{"Alloc"}}
			attempts := 0
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				defer func() { assert.NoError(t, req.Body.Close()) }()
				var got Event
				require.NoError(t, json.NewDecoder(req.Body).Decode(&got))
				require.Equal(t, e, got)
				require.Less(t, attempts, len(tt.statuses))
				status := tt.statuses[attempts]
				attempts++
				if status == 0 {
					return nil, syscall.ECONNRESET
				}
				return &http.Response{StatusCode: status, Body: http.NoBody}, nil
			})}
			o, err := NewHTTPObserver("http://audit.test", client)
			require.NoError(t, err)
			err = o.Notify(context.Background(), e)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, len(tt.statuses), attempts)
		})
	}
}

func TestNewHTTPObserver_InvalidURL(t *testing.T) {
	for _, u := range []string{"", "localhost:8080", "ftp://example.com", "/relative/path"} {
		_, err := NewHTTPObserver(u, nil)
		assert.Error(t, err, u)
	}
}
