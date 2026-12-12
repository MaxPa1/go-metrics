// Package handler содержит HTTP-хендлеры сервера метрик.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"strconv"

	"github.com/MaxPa1/go-metrics/internal/audit"
	"github.com/MaxPa1/go-metrics/internal/model"
	"github.com/MaxPa1/go-metrics/internal/service"
	"go.uber.org/zap"

	"github.com/go-chi/chi/v5"
)

const tmpl = `
<!DOCTYPE html>
<html>
<head><title>Metrics</title></head>
<body>
  <h1>Metrics List</h1>
  <ul>
    {{range .}}<li>{{.}}</li>{{end}}
  </ul>
</body>
</html>`

// MetricsService описывает бизнес-логику работы с метриками, нужную хендлерам.
type MetricsService interface {
	RecordGauge(ctx context.Context, name string, value float64) error
	GetGauge(ctx context.Context, name string) (float64, error)
	RecordCounter(ctx context.Context, name string, value int64) error
	GetCounter(ctx context.Context, name string) (int64, error)
	GetAll(ctx context.Context) ([]string, error)
	RecordBatch(ctx context.Context, metrics []models.Metrics) error
}

// Auditor получает события об изменении метрик.
type Auditor interface {
	Notify(e audit.Event)
}

// MetricsHandler обрабатывает POST /update/{metricsType}/{metricsName}/{metricsValue}.
func MetricsHandler(metricService MetricsService, auditor Auditor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		metricsType := chi.URLParam(r, "metricsType")
		metricsName := chi.URLParam(r, "metricsName")
		metricsValue := chi.URLParam(r, "metricsValue")

		if metricsName == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var err error
		switch metricsType {
		case models.Gauge:
			val, parseErr := strconv.ParseFloat(metricsValue, 64)
			if parseErr != nil {
				http.Error(w, "invalid gauge value", http.StatusBadRequest)
				return
			}
			err = metricService.RecordGauge(r.Context(), metricsName, val)
		case models.Counter:
			val, parseErr := strconv.ParseInt(metricsValue, 10, 64)
			if parseErr != nil {
				http.Error(w, "invalid counter value", http.StatusBadRequest)
				return
			}
			err = metricService.RecordCounter(r.Context(), metricsName, val)
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		auditor.Notify(audit.NewEvent([]string{metricsName}, clientIP(r)))
		w.WriteHeader(http.StatusOK)
	}
}

// GetMetricsHandler обрабатывает GET /value/{metricsType}/{metricsName} и возвращает значение текстом.
func GetMetricsHandler(metricService MetricsService, log *zap.SugaredLogger) http.HandlerFunc {
	log = log.With("component", "GetMetricsHandler")

	return func(w http.ResponseWriter, r *http.Request) {
		metricsType := chi.URLParam(r, "metricsType")
		metricsName := chi.URLParam(r, "metricsName")

		if metricsName == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body string
		switch metricsType {
		case models.Gauge:
			value, err := metricService.GetGauge(r.Context(), metricsName)
			if err != nil {
				writeError(w, err)
				return
			}
			body = strconv.FormatFloat(value, 'f', -1, 64)
		case models.Counter:
			value, err := metricService.GetCounter(r.Context(), metricsName)
			if err != nil {
				writeError(w, err)
				return
			}
			body = strconv.FormatInt(value, 10)
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(body))
		if err != nil {
			log.Errorw("failed to write response body", "error", err)
			return
		}
	}
}

// GetAllMetricsHandler обрабатывает GET / и возвращает HTML-список всех метрик.
func GetAllMetricsHandler(metricService MetricsService, log *zap.SugaredLogger) http.HandlerFunc {
	log = log.With("component", "GetAllMetricsHandler")

	t, err := template.New("metrics").Parse(tmpl)
	if err != nil {
		return func(w http.ResponseWriter, r *http.Request) {
			log.Errorw("failed to parse template", "error", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		metrics, err := metricService.GetAll(r.Context())
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		err = t.Execute(w, metrics)
		if err != nil {
			log.Errorw("failed to execute template", "error", err)
			return
		}
	}
}

// MetricsV2Handler обрабатывает POST /update с метрикой в JSON.
func MetricsV2Handler(metricService MetricsService, auditor Auditor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request models.Metrics
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		var err error
		switch request.MType {
		case models.Gauge:
			if request.Value == nil {
				http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
				return
			}
			err = metricService.RecordGauge(r.Context(), request.ID, *request.Value)
		case models.Counter:
			if request.Delta == nil {
				http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
				return
			}
			err = metricService.RecordCounter(r.Context(), request.ID, *request.Delta)
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		auditor.Notify(audit.NewEvent([]string{request.ID}, clientIP(r)))
		w.WriteHeader(http.StatusOK)
	}
}

// GetMetricsV2Handler обрабатывает POST /value: принимает ID и тип метрики в JSON и возвращает метрику со значением.
func GetMetricsV2Handler(metricService MetricsService, log *zap.SugaredLogger) http.HandlerFunc {
	log = log.With("component", "GetMetricsV2Handler")

	return func(w http.ResponseWriter, r *http.Request) {
		var request models.Metrics
		err := json.NewDecoder(r.Body).Decode(&request)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}
		if request.ID == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var response models.Metrics
		switch request.MType {
		case models.Gauge:
			value, err := metricService.GetGauge(r.Context(), request.ID)
			if err != nil {
				writeError(w, err)
				return
			}
			response.Value = &value
		case models.Counter:
			value, err := metricService.GetCounter(r.Context(), request.ID)
			if err != nil {
				writeError(w, err)
				return
			}
			response.Delta = &value
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		response.ID = request.ID
		response.MType = request.MType
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Errorw("failed to write response body", "error", err)
		}
	}
}

// MetricsListHandler обрабатывает POST /updates с массивом метрик в JSON.
func MetricsListHandler(metricService MetricsService, auditor Auditor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request []models.Metrics
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
			return
		}

		for _, metric := range request {
			switch metric.MType {
			case models.Gauge:
				if metric.Value == nil {
					http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
					return
				}
			case models.Counter:
				if metric.Delta == nil {
					http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
					return
				}
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}

		if len(request) == 0 {
			w.WriteHeader(http.StatusOK)
			return
		}

		if err := metricService.RecordBatch(r.Context(), request); err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}

		names := make([]string, 0, len(request))
		for _, m := range request {
			names = append(names, m.ID)
		}
		auditor.Notify(audit.NewEvent(names, clientIP(r)))
		w.WriteHeader(http.StatusOK)
	}
}

func writeError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrMetricNotFound) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusInternalServerError)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
