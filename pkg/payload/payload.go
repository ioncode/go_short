// Пакет payload предоставляет потокобезопасный пулированный контейнер для хранения
// метаданных в рамках жизненного цикла одного входящего запроса или RPC-вызова.
//
// Модификация полей по указателю избавляет от создания цепочек valueCtx
// при передаче данных (ID пользователя, параметров аудита) между слоями приложения.
//
// Ограничение безопасности: объект очищается и возвращается в пул сразу после
// завершения обработки запроса. Перед запуском фоновых горутин скопируйте значения
// в локальные переменные (например, uid := payload.GetAuthorID(ctx)).
package payload

import (
	"context"
	"sync"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/pkg/pool"
)

// contextKey определяет приватный тип для ключа контекста,
// полностью исключающий конфликты с другими пакетами в стандартном context.Context.
type contextKey string

// PayloadContextKey — уникальный ключ, по которому мидлвари и хендлеры
// находят контейнер полезной нагрузки в системном контексте запроса.
const PayloadContextKey contextKey = "request_payload"

const (
	defaultMapCapacity = 4  // авторизация, аудит
	maxMapCapacity     = 64 // Защита от утечки памяти (Memory Bloat)
)

// Payload представляет собой изолированный контейнер полезной нагрузки запроса.
// Все внутренние поля строго приватны. Изменение и чтение состояния данных
// возможны только через экспортируемый потокобезопасный интерфейс пакета.
type Payload struct {
	data     map[string]any
	mu       sync.RWMutex
	authorID uuid.UUID
}

// pool реализует generic pool для переиспользования памяти структур Payload.
var payloadPool = pool.New(func() *Payload {
	return &Payload{
		data: make(map[string]any, defaultMapCapacity),
	}
})

// Get извлекает чистый, готовый к работе экземпляр Payload из пула.
func Get() *Payload {
	return payloadPool.Get()
}

// Release обнуляет все внутренние поля контейнера и возвращает его в глобальный пул.
func (p *Payload) Release() {
	payloadPool.Put(p)
}

// Reset сбрасывает состояние контейнера к исходному с защитой от раздувания памяти.
func (p *Payload) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.authorID = uuid.Nil
	if len(p.data) > maxMapCapacity {
		p.data = make(map[string]any, defaultMapCapacity)
	} else {
		clear(p.data)
	}
}

// SetAuthorID атомарно записывает UUID авторизованного пользователя
// в контейнер полезной нагрузки текущего контекста.
func SetAuthorID(ctx context.Context, id uuid.UUID) {
	if p, ok := ctx.Value(PayloadContextKey).(*Payload); ok {
		p.mu.Lock()
		p.authorID = id
		p.mu.Unlock()
	}
}

// GetAuthorID атомарно извлекает UUID пользователя из контекста.
// Если контейнер отсутствует в контексте, возвращает uuid.Nil.
func GetAuthorID(ctx context.Context) uuid.UUID {
	if p, ok := ctx.Value(PayloadContextKey).(*Payload); ok {
		p.mu.RLock()
		id := p.authorID
		p.mu.RUnlock()
		return id
	}
	return uuid.Nil
}

// SetCustomValue атомарно сохраняет произвольные метаданные по строковому ключу
// в контейнер полезной нагрузки текущего контекста.
func SetCustomValue(ctx context.Context, key string, value any) {
	if p, ok := ctx.Value(PayloadContextKey).(*Payload); ok {
		p.mu.Lock()
		p.data[key] = value
		p.mu.Unlock()
	}
}

// GetCustomValue атомарно считывает произвольные метаданные по ключу из контекста.
// Возвращает значение и флаг наличия ключа.
func GetCustomValue(ctx context.Context, key string) (any, bool) {
	if p, ok := ctx.Value(PayloadContextKey).(*Payload); ok {
		p.mu.RLock()
		val, exists := p.data[key]
		p.mu.RUnlock()
		return val, exists
	}
	return nil, false
}
