package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MaxPa1/go-metrics/internal/audit"
	"github.com/MaxPa1/go-metrics/internal/mocks"
	"github.com/MaxPa1/go-metrics/internal/model"
	"github.com/MaxPa1/go-metrics/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeAuditor struct {
	events []audit.Event
}

func (f *fakeAuditor) Notify(e audit.Event) { f.events = append(f.events, e) }

func TestMetricsHandler(t *testing.T) {
	tests := []struct {
		name               string
		method             string
		path               string
		expectedStatus     int
		expectRecordCall   bool
		expectRecordType   string
		expectedMetricName string
		expectedValue      interface{}
	}{
		{
			name:               "valid gauge",
			method:             http.MethodPost,
			path:               "/update/gauge/cpu/75.5",
			expectedStatus:     http.StatusOK,
			expectRecordCall:   true,
			expectRecordType:   "gauge",
			expectedMetricName: "cpu",
			expectedValue:      75.5,
		},
		{
			name:               "valid counter",
			method:             http.MethodPost,
			path:               "/update/counter/requests/42",
			expectedStatus:     http.StatusOK,
			expectRecordCall:   true,
			expectRecordType:   "counter",
			expectedMetricName: "requests",
			expectedValue:      int64(42),
		},
		{
			name:             "method not allowed (GET)",
			method:           http.MethodGet,
			path:             "/update/gauge/cpu/75.5",
			expectedStatus:   http.StatusMethodNotAllowed,
			expectRecordCall: false,
		},
		{
			name:             "missing metric name",
			method:           http.MethodPost,
			path:             "/update/gauge//75.5",
			expectedStatus:   http.StatusNotFound,
			expectRecordCall: false,
		},
		{
			name:             "invalid gauge value",
			method:           http.MethodPost,
			path:             "/update/gauge/cpu/abc",
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "invalid counter value",
			method:           http.MethodPost,
			path:             "/update/counter/requests/12.5",
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "unknown metric type",
			method:           http.MethodPost,
			path:             "/update/histogram/cpu/1.0",
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)

			if tt.expectRecordCall {
				if tt.expectRecordType == "gauge" {
					mockService.EXPECT().
						RecordGauge(mock.Anything, tt.expectedMetricName, tt.expectedValue).
						Return(nil)
				} else if tt.expectRecordType == "counter" {
					mockService.EXPECT().
						RecordCounter(mock.Anything, tt.expectedMetricName, tt.expectedValue).
						Return(nil)
				}
			}

			r := chi.NewRouter()
			r.Post("/update/{metricsType}/{metricsName}/{metricsValue}",
				MetricsHandler(mockService, &fakeAuditor{}))

			req := httptest.NewRequest(tt.method, tt.path, nil)
			w := httptest.NewRecorder()

			r.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
		})
	}
}

func TestGetMetricsHandler(t *testing.T) {
	tests := []struct {
		name           string
		path           string
		mockSetup      func(m *mocks.MetricsService)
		expectedStatus int
		expectedBody   string
	}{
		{
			name: "get existing gauge",
			path: "/value/gauge/cpu",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetGauge(mock.Anything, "cpu").Return(75.5, nil)
			},
			expectedStatus: http.StatusOK,
			expectedBody:   "75.5",
		},
		{
			name: "get existing counter",
			path: "/value/counter/requests",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetCounter(mock.Anything, "requests").Return(int64(42), nil)
			},
			expectedStatus: http.StatusOK,
			expectedBody:   "42",
		},
		{
			name: "gauge not found",
			path: "/value/gauge/missing",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetGauge(mock.Anything, "missing").Return(0.0, service.ErrMetricNotFound)
			},
			expectedStatus: http.StatusNotFound,
			expectedBody:   "",
		},
		{
			name: "counter not found",
			path: "/value/counter/missing",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetCounter(mock.Anything, "missing").Return(int64(0), service.ErrMetricNotFound)
			},
			expectedStatus: http.StatusNotFound,
			expectedBody:   "",
		},
		{
			name:           "unknown metric type",
			path:           "/value/histogram/latency",
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   "",
		},
		{
			name:           "empty metric name",
			path:           "/value/gauge/",
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusNotFound,
			expectedBody:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)
			tt.mockSetup(mockService)

			handler := GetMetricsHandler(mockService, zap.NewNop().Sugar())

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)

			parts := strings.Split(strings.Trim(tt.path, "/"), "/")
			if len(parts) >= 3 && parts[0] == "value" {
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("metricsType", parts[1])
				if len(parts) > 2 {
					rctx.URLParams.Add("metricsName", parts[2])
				}
				req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
			}

			w := httptest.NewRecorder()
			handler(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
			if tt.expectedBody != "" {
				assert.Equal(t, tt.expectedBody, w.Body.String())
			} else {
				assert.Empty(t, w.Body.String())
			}
		})
	}
}

func TestGetAllMetricsHandler(t *testing.T) {
	tests := []struct {
		name           string
		mockSetup      func(m *mocks.MetricsService)
		expectedStatus int
		contentType    string
		checkBody      func(t *testing.T, body string)
	}{
		{
			name: "get all metrics OK",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetAll(mock.Anything).Return([]string{"counter: 36", "gauge: 0.75"}, nil)
			},
			expectedStatus: http.StatusOK,
			contentType:    "text/html; charset=utf-8",
			checkBody: func(t *testing.T, body string) {
				assert.Contains(t, body, "<li>counter: 36</li>")
				assert.Contains(t, body, "<li>gauge: 0.75</li>")
				assert.Contains(t, body, "<ul>")
				assert.Contains(t, body, "</ul>")
			},
		},
		{
			name: "get empty metrics OK",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetAll(mock.Anything).Return([]string{}, nil)
			},
			expectedStatus: http.StatusOK,
			contentType:    "text/html; charset=utf-8",
			checkBody: func(t *testing.T, body string) {
				assert.NotContains(t, body, "<li>")
				assert.Contains(t, body, "<ul>")
				assert.Contains(t, body, "</ul>")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)
			tt.mockSetup(mockService)

			handler := GetAllMetricsHandler(mockService, zap.NewNop().Sugar())

			req := httptest.NewRequest(http.MethodGet, "/", nil)

			w := httptest.NewRecorder()
			handler(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
			assert.Equal(t, tt.contentType, w.Header().Get("Content-Type"))
			if tt.checkBody != nil {
				tt.checkBody(t, w.Body.String())
			}
		})
	}
}

func TestMetricsV2Handler(t *testing.T) {
	tests := []struct {
		name               string
		method             string
		body               string
		expectedStatus     int
		expectRecordCall   bool
		expectRecordType   string
		expectedMetricName string
		expectedValue      interface{}
	}{
		{
			name:               "valid gauge",
			method:             http.MethodPost,
			body:               `{"id":"cpu","type":"gauge","value":75.5}`,
			expectedStatus:     http.StatusOK,
			expectRecordCall:   true,
			expectRecordType:   "gauge",
			expectedMetricName: "cpu",
			expectedValue:      75.5,
		},
		{
			name:               "valid counter",
			method:             http.MethodPost,
			body:               `{"id":"requests","type":"counter","delta":42}`,
			expectedStatus:     http.StatusOK,
			expectRecordCall:   true,
			expectRecordType:   "counter",
			expectedMetricName: "requests",
			expectedValue:      int64(42),
		},
		{
			name:             "method not allowed (GET)",
			method:           http.MethodGet,
			body:             `{"id":"cpu","type":"gauge","value":75.5}`,
			expectedStatus:   http.StatusMethodNotAllowed,
			expectRecordCall: false,
		},
		{
			name:             "invalid json",
			method:           http.MethodPost,
			body:             `{"id":"cpu","type":"gauge","value":}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "empty body",
			method:           http.MethodPost,
			body:             ``,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "gauge without value",
			method:           http.MethodPost,
			body:             `{"id":"cpu","type":"gauge"}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "counter without delta",
			method:           http.MethodPost,
			body:             `{"id":"requests","type":"counter"}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "gauge with wrong value type",
			method:           http.MethodPost,
			body:             `{"id":"cpu","type":"gauge","value":"abc"}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "counter with float delta",
			method:           http.MethodPost,
			body:             `{"id":"requests","type":"counter","delta":12.5}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
		{
			name:             "unknown metric type",
			method:           http.MethodPost,
			body:             `{"id":"cpu","type":"histogram","value":1.0}`,
			expectedStatus:   http.StatusBadRequest,
			expectRecordCall: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)

			if tt.expectRecordCall {
				switch tt.expectRecordType {
				case "gauge":
					mockService.EXPECT().
						RecordGauge(mock.Anything, tt.expectedMetricName, tt.expectedValue).
						Return(nil)
				case "counter":
					mockService.EXPECT().
						RecordCounter(mock.Anything, tt.expectedMetricName, tt.expectedValue).
						Return(nil)
				}
			}

			r := chi.NewRouter()
			r.Post("/update/", MetricsV2Handler(mockService, &fakeAuditor{}))

			req := httptest.NewRequest(tt.method, "/update/", bytes.NewBufferString(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			r.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
		})
	}
}

func TestMetricsListHandler(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		body           string
		mockSetup      func(m *mocks.MetricsService)
		expectedStatus int
	}{
		{
			name:   "valid batch",
			method: http.MethodPost,
			body:   `[{"id":"cpu","type":"gauge","value":75.5},{"id":"requests","type":"counter","delta":42}]`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().
					RecordBatch(mock.Anything, mock.MatchedBy(func(metrics []models.Metrics) bool {
						return len(metrics) == 2
					})).
					Return(nil)
			},
			expectedStatus: http.StatusOK,
		},
		{
			name:           "empty batch",
			method:         http.MethodPost,
			body:           `[]`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusOK,
		},
		{
			name:           "invalid json",
			method:         http.MethodPost,
			body:           `[{"id":"cpu","type":}]`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "gauge without value",
			method:         http.MethodPost,
			body:           `[{"id":"cpu","type":"gauge"}]`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "counter without delta",
			method:         http.MethodPost,
			body:           `[{"id":"requests","type":"counter"}]`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "unknown metric type",
			method:         http.MethodPost,
			body:           `[{"id":"cpu","type":"histogram","value":1.0}]`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:   "service error",
			method: http.MethodPost,
			body:   `[{"id":"cpu","type":"gauge","value":75.5}]`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().
					RecordBatch(mock.Anything, mock.Anything).
					Return(assert.AnError)
			},
			expectedStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)
			tt.mockSetup(mockService)

			r := chi.NewRouter()
			r.Post("/updates/", MetricsListHandler(mockService, &fakeAuditor{}))

			req := httptest.NewRequest(tt.method, "/updates/", bytes.NewBufferString(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			r.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
		})
	}
}

func TestGetMetricsV2Handler(t *testing.T) {
	tests := []struct {
		name           string
		body           string
		mockSetup      func(m *mocks.MetricsService)
		expectedStatus int
		checkBody      bool
		expectedID     string
		expectedType   string
		expectedValue  float64
		expectedDelta  int64
	}{
		{
			name: "get existing gauge",
			body: `{"id":"cpu","type":"gauge"}`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetGauge(mock.Anything, "cpu").Return(75.5, nil)
			},
			expectedStatus: http.StatusOK,
			checkBody:      true,
			expectedID:     "cpu",
			expectedType:   models.Gauge,
			expectedValue:  75.5,
		},
		{
			name: "get existing counter",
			body: `{"id":"requests","type":"counter"}`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetCounter(mock.Anything, "requests").Return(int64(42), nil)
			},
			expectedStatus: http.StatusOK,
			checkBody:      true,
			expectedID:     "requests",
			expectedType:   models.Counter,
			expectedDelta:  42,
		},
		{
			name: "gauge not found",
			body: `{"id":"missing","type":"gauge"}`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetGauge(mock.Anything, "missing").Return(0.0, service.ErrMetricNotFound)
			},
			expectedStatus: http.StatusNotFound,
		},
		{
			name: "counter not found",
			body: `{"id":"missing","type":"counter"}`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().GetCounter(mock.Anything, "missing").Return(int64(0), service.ErrMetricNotFound)
			},
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "unknown metric type",
			body:           `{"id":"latency","type":"histogram"}`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "empty metric name",
			body:           `{"id":"","type":"gauge"}`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "missing id field",
			body:           `{"type":"gauge"}`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "invalid json",
			body:           `{"id":"cpu","type":}`,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "empty body",
			body:           ``,
			mockSetup:      func(m *mocks.MetricsService) {},
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)
			log := zap.NewNop().Sugar()
			tt.mockSetup(mockService)

			handler := GetMetricsV2Handler(mockService, log)

			req := httptest.NewRequest(http.MethodPost, "/value/", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)

			if !tt.checkBody {
				return
			}

			assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

			var got models.Metrics
			require.NoError(t, json.NewDecoder(w.Body).Decode(&got))

			assert.Equal(t, tt.expectedID, got.ID)
			assert.Equal(t, tt.expectedType, got.MType)

			switch tt.expectedType {
			case models.Gauge:
				require.NotNil(t, got.Value)
				assert.Equal(t, tt.expectedValue, *got.Value)
				assert.Nil(t, got.Delta)
			case models.Counter:
				require.NotNil(t, got.Delta)
				assert.Equal(t, tt.expectedDelta, *got.Delta)
				assert.Nil(t, got.Value)
			}
		})
	}
}

func TestUpdateHandlers_Audit(t *testing.T) {
	const remoteAddr = "192.168.0.42:54321"

	tests := []struct {
		name          string
		route         string
		handler       func(MetricsService, Auditor) http.HandlerFunc
		path          string
		body          string
		mockSetup     func(m *mocks.MetricsService)
		expectedNames []string
	}{
		{
			name:    "v1 success",
			route:   "/update/{metricsType}/{metricsName}/{metricsValue}",
			handler: MetricsHandler,
			path:    "/update/gauge/Alloc/1.5",
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().RecordGauge(mock.Anything, "Alloc", 1.5).Return(nil)
			},
			expectedNames: []string{"Alloc"},
		},
		{
			name:    "v2 success",
			route:   "/update/",
			handler: MetricsV2Handler,
			path:    "/update/",
			body:    `{"id":"PollCount","type":"counter","delta":1}`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().RecordCounter(mock.Anything, "PollCount", int64(1)).Return(nil)
			},
			expectedNames: []string{"PollCount"},
		},
		{
			name:    "batch success",
			route:   "/updates/",
			handler: MetricsListHandler,
			path:    "/updates/",
			body:    `[{"id":"Alloc","type":"gauge","value":1},{"id":"Frees","type":"gauge","value":2}]`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().RecordBatch(mock.Anything, mock.Anything).Return(nil)
			},
			expectedNames: []string{"Alloc", "Frees"},
		},
		{
			name:    "service error is not audited",
			route:   "/updates/",
			handler: MetricsListHandler,
			path:    "/updates/",
			body:    `[{"id":"Alloc","type":"gauge","value":1}]`,
			mockSetup: func(m *mocks.MetricsService) {
				m.EXPECT().RecordBatch(mock.Anything, mock.Anything).Return(assert.AnError)
			},
		},
		{
			name:      "invalid request is not audited",
			route:     "/update/",
			handler:   MetricsV2Handler,
			path:      "/update/",
			body:      `{"id":"Alloc","type":"gauge"}`,
			mockSetup: func(m *mocks.MetricsService) {},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockService := mocks.NewMetricsService(t)
			tt.mockSetup(mockService)
			auditor := &fakeAuditor{}

			r := chi.NewRouter()
			r.Post(tt.route, tt.handler(mockService, auditor))

			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.RemoteAddr = remoteAddr
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if tt.expectedNames == nil {
				assert.Empty(t, auditor.events)
				return
			}
			require.Len(t, auditor.events, 1)
			e := auditor.events[0]
			assert.Equal(t, tt.expectedNames, e.Metrics)
			assert.Equal(t, "192.168.0.42", e.IPAddress)
			assert.NotZero(t, e.TS)
		})
	}
}
