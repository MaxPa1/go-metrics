package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MaxPa1/go-metrics/internal/app"
	"github.com/MaxPa1/go-metrics/internal/config"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestRouter(t *testing.T) {
	log := zap.NewNop().Sugar()
	application, err := app.New(t.Context(), config.ServConfig{}, log)
	require.NoError(t, err)
	defer closeApp(application, log)
	router := newRouter(application, "", log)
	require.NoError(t, application.Storage().UpdateCounter(t.Context(), "calls", 3))
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/value/counter/calls", http.StatusOK, "3"},
		{"/value/gauge/missing", http.StatusNotFound, ""},
		{"/", http.StatusOK, "calls"},
		{"/ping", http.StatusInternalServerError, ""},
		{"/unknown", http.StatusNotFound, ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))
			require.Equal(t, tc.status, response.Code)
			if tc.body != "" {
				require.Contains(t, response.Body.String(), tc.body)
			}
		})
	}
}
