package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type stubDBChecker struct{ err error }

func (s stubDBChecker) CheckDB(context.Context) error { return s.err }

func TestPingHandler(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want int
	}{
		{"available", nil, http.StatusOK},
		{"unavailable", errors.New("database unavailable"), http.StatusInternalServerError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/ping", nil)
			PingHandler(stubDBChecker{tt.err}).ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Errorf("GET /ping returned %d, want %d", response.Code, tt.want)
			}
		})
	}
}
