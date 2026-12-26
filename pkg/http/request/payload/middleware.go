package payload

import (
	"context"
	"net/http"

	corepayload "github.com/ioncode/go_short/pkg/payload"
)

// Middleware выполняет роль «входных ворот» HTTP-конвейера.
// Она извлекает контейнер Payload из глобального пула, оборачивает контекст
// HTTP-запроса и гарантирует возврат памяти в пул после завершения обработки.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		container := corepayload.Get()
		defer container.Release()

		ctx := context.WithValue(r.Context(), corepayload.PayloadContextKey, container)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
