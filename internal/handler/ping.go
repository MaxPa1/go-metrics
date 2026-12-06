package handler

import (
	"context"
	"net/http"
)

// DBChecker проверяет доступность базы данных.
type DBChecker interface {
	CheckDB(ctx context.Context) error
}

// PingHandler обрабатывает GET /ping и проверяет соединение с базой данных.
func PingHandler(checker DBChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := checker.CheckDB(r.Context())
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
