// Package middleware содержит HTTP-middleware сервера.
package middleware

import (
	"net/http"

	"github.com/MaxPa1/go-metrics/internal/compress"
	"go.uber.org/zap"
)

// GzipMiddleware распаковывает gzip-запросы и сжимает ответы, если клиент поддерживает gzip.
func GzipMiddleware(log *zap.SugaredLogger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ow := w

			if compress.AcceptsGzip(r.Header.Get("Accept-Encoding")) {
				cw := compress.NewCompressWriter(w)
				ow = cw
				defer func() {
					if err := cw.Close(); err != nil {
						log.Errorw("не удалось завершить запись gzip-ответа", "error", err)
					}
				}()
			}

			if compress.IsGzipEncoding(r.Header.Get("Content-Encoding")) {
				cr, err := compress.NewCompressReader(r.Body)
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				r.Body = cr

				defer func() { _ = cr.Close() }()
			}

			next.ServeHTTP(ow, r)
		})
	}
}
