package model

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// ShortURL представляет собой уникальный текстовый идентификатор (алиас) короткой ссылки.
type ShortURL string

// URL представляет собой полный оригинальный веб-адрес, прошедший валидацию и нормализацию.
type URL string

// Normalize приводит URL к каноническому виду: удаляет пробелы по краям
// и переводит в нижний регистр только схему и хост (согласно RFC 3986),
// сохраняя исходный регистр пути, параметров запроса и фрагмента.
func (u URL) Normalize() URL {
	trimmed := strings.TrimSpace(string(u))
	if trimmed == "" {
		return ""
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return URL(trimmed)
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)

	return URL(parsed.String())
}

// UnmarshalJSON реализует интерфейс json.Unmarshaler для типа URL.
func (u *URL) UnmarshalJSON(data []byte) error {
	var rawString string
	if err := json.Unmarshal(data, &rawString); err != nil {
		return err
	}
	*u = URL(rawString).Normalize()
	return nil
}

// Site описывает внутреннюю сущность сокращенной ссылки, хранящуюся в базе данных сервиса.
type Site struct {
	// URL содержит оригинальный длинный адрес веб-сайта.
	URL URL
	// ShortURL содержит сгенерированный короткий алиас для этого адреса.
	ShortURL ShortURL
	// CorrelationID используется для связи элемента с клиентским запросом при пакетной обработке.
	CorrelationID string
	// UserID хранит уникальный идентификатор пользователя, создавшего эту ссылку.
	UserID uuid.UUID
	// DeletedFlag указывает, была ли ссылка помечена пользователем как удаленная (soft delete).
	DeletedFlag bool
}
