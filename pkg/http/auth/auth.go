// Пакет auth реализует HTTP-middleware для управления пользовательскими сессиями
// через подписанные HTTP-куки поверх транспортно-независимого менеджера токенов.
package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/pkg/http/request/payload"
)

var (
	// ErrUserNotFound возвращается, если идентификатор пользователя отсутствует
	// в контейнере контекста запроса.
	ErrUserNotFound = auth.ErrUserNotFound

	// ErrEmptyCookieMsg возвращается, когда сессионная кука присутствует в запросе,
	// но её значение пустое.
	ErrEmptyCookieMsg = errors.New("cookie is present but value is empty")
)

const cookieName = "user_id"

// UserIDFromContext извлекает идентификатор авторизованного пользователя
// из контекста HTTP-запроса.
func UserIDFromContext(ctx context.Context) (uuid.UUID, error) {
	return auth.UserIDFromContext(ctx)
}

// AuthMiddleware обеспечивает проверку и автоматическую выдачу сессионных кук
// для идентификации пользователей в HTTP-запросах.
type AuthMiddleware struct {
	tm *auth.TokenManager
}

// NewAuthMiddleware создаёт новый экземпляр HTTP-middleware аутентификации
// с использованием переданного менеджера токенов.
func NewAuthMiddleware(tm *auth.TokenManager) *AuthMiddleware {
	return &AuthMiddleware{tm: tm}
}

// EnsureUserHasID проверяет наличие валидной сессионной куки в входящем запросе.
//
// Если кука присутствует, но пуста, возвращает клиенту статус 401 Unauthorized.
// Если кука отсутствует или не прошла проверку подписи, генерирует новый UUID пользователя,
// устанавливает подписанную куку в ответ и сохраняет идентификатор в контекст запроса.
func (am *AuthMiddleware) EnsureUserHasID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			rawToken string
			present  bool
		)
		if cookie, err := r.Cookie(cookieName); err == nil {
			rawToken = cookie.Value
			present = true
		}

		userID, newToken, issued, err := am.tm.ResolveSession(rawToken, present)
		if err != nil {
			if errors.Is(err, auth.ErrEmptyToken) {
				http.Error(w, "Кука не содержит ID пользователя", http.StatusUnauthorized)
				return
			}
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		if issued {
			http.SetCookie(w, &http.Cookie{
				Name:     cookieName,
				Value:    newToken,
				Path:     "/",
				Expires:  time.Now().Add(365 * 24 * time.Hour),
				HttpOnly: true,
				Secure:   false,
				SameSite: http.SameSiteLaxMode,
			})
		}

		payload.SetAuthorID(r, userID)
		next.ServeHTTP(w, r)
	})
}

func (am *AuthMiddleware) extractUserID(r *http.Request) (uuid.UUID, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return uuid.Nil, err
	}

	if cookie.Value == "" {
		return uuid.Nil, ErrEmptyCookieMsg
	}

	return am.tm.DecodeToken(cookie.Value)
}

func (am *AuthMiddleware) issueNewUserSession(w http.ResponseWriter) (uuid.UUID, error) {
	userID := uuid.New()

	encoded, err := am.tm.EncodeToken(userID)
	if err != nil {
		return uuid.Nil, err
	}

	newCookie := &http.Cookie{
		Name:     cookieName,
		Value:    encoded,
		Path:     "/",
		Expires:  time.Now().Add(365 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
	}

	http.SetCookie(w, newCookie)
	return userID, nil
}
