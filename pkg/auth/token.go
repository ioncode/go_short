package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/gorilla/securecookie"
	"github.com/ioncode/go_short/pkg/http/request/payload"
)

var (
	ErrUserNotFound = errors.New("user ID not found in payload container")
	ErrEmptyToken   = errors.New("authorization token is empty")
)

const tokenSubject = "user_id"

// TokenManager отвечает за криптографическое подписание и верификацию токена сессии,
// не привязываясь к конкретному транспортному протоколу (HTTP или gRPC).
type TokenManager struct {
	sc *securecookie.SecureCookie
}

// NewTokenManager создаёт менеджер токенов поверх настроенного securecookie.
func NewTokenManager(sc *securecookie.SecureCookie) *TokenManager {
	return &TokenManager{sc: sc}
}

// EncodeToken кодирует UUID пользователя в подписанную строку.
func (tm *TokenManager) EncodeToken(userID uuid.UUID) (string, error) {
	return tm.sc.Encode(tokenSubject, userID)
}

// DecodeToken проверяет подпись и декодирует UUID пользователя из строкового токена.
func (tm *TokenManager) DecodeToken(token string) (uuid.UUID, error) {
	if token == "" {
		return uuid.Nil, ErrEmptyToken
	}

	var userID uuid.UUID
	if err := tm.sc.Decode(tokenSubject, token, &userID); err != nil {
		return uuid.Nil, err
	}

	return userID, nil
}

// UserIDFromContext извлекает идентификатор авторизованного пользователя из контекста.
func UserIDFromContext(ctx context.Context) (uuid.UUID, error) {
	id := payload.GetAuthorID(ctx)
	if id == uuid.Nil {
		return uuid.Nil, ErrUserNotFound
	}
	return id, nil
}
