// Пакет payload предоставляет HTTP-адаптер для работы с пулированным контейнером
// метаданных запроса поверх транспортно-независимого пакета pkg/payload.
package payload

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	corepayload "github.com/ioncode/go_short/pkg/payload"
)

// PayloadContextKey реэкспортирует ключ контейнера для обратной совместимости с тестами.
const PayloadContextKey = corepayload.PayloadContextKey

// Get извлекает чистый экземпляр контейнера из пула.
func Get() *corepayload.Payload {
	return corepayload.Get()
}

// SetAuthorID атомарно записывает UUID авторизованного пользователя
// в контейнер полезной нагрузки текущего HTTP-запроса.
func SetAuthorID(r *http.Request, id uuid.UUID) {
	corepayload.SetAuthorID(r.Context(), id)
}

// GetAuthorID атомарно извлекает UUID пользователя из контекста.
func GetAuthorID(ctx context.Context) uuid.UUID {
	return corepayload.GetAuthorID(ctx)
}

// SetCustomValue атомарно сохраняет произвольные метаданные в контейнер HTTP-запроса.
func SetCustomValue(r *http.Request, key string, value any) {
	corepayload.SetCustomValue(r.Context(), key, value)
}

// GetCustomValue атомарно считывает произвольные метаданные по ключу из контекста.
func GetCustomValue(ctx context.Context, key string) (any, bool) {
	return corepayload.GetCustomValue(ctx, key)
}
