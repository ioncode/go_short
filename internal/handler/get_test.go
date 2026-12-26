package handler_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/internal/handler"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/go_short/pkg/http/request/payload"
)

type MockGetService struct {
	MockGet func(alias string) (string, error)
}

func (m *MockGetService) Get(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error) {
	URL, error := m.MockGet(string(alias))
	site := model.Site{
		URL:      model.URL(URL),
		ShortURL: alias,
	}
	return site, error
}

func TestGet(t *testing.T) {
	tests := []struct {
		mockBehavior   func(url string) (string, error) // 8 байт (указатель)
		name           string                           // 16 байт (указатель + число)
		expectedBody   string                           // 16 байт (указатель + число)
		expectedStatus int                              // 8 байт (число)
		skipAuth       bool                             // пропустить автоматическое создание пользователя в тесте
	}{
		{
			name:           "Correct request",
			expectedStatus: http.StatusTemporaryRedirect,
			expectedBody:   "<a href=\"/ya.ru\">Temporary Redirect</a>.\n\n",
			mockBehavior: func(url string) (string, error) {
				return "ya.ru", nil
			},
		},
		{
			name:           "Service error",
			expectedStatus: http.StatusBadRequest,
			expectedBody:   ": Some problems in service\n",
			mockBehavior: func(url string) (string, error) {
				return "", errors.New("Some problems in service")
			},
		},
		{
			name:           "Unauthorized request",
			skipAuth:       true,
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   "Ошибка авторизации\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &MockGetService{
				MockGet: tt.mockBehavior,
			}
			handler := handler.Get(service)
			req := httptest.NewRequest(http.MethodGet, "/123", nil)

			if !tt.skipAuth {
				container := payload.Get()
				defer container.Release()

				ctx := context.WithValue(req.Context(), payload.PayloadContextKey, container)
				req = req.WithContext(ctx)
				payload.SetAuthorID(req, uuid.New())

			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			res := w.Result()
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != tt.expectedStatus {
				t.Errorf("expected status %d; got %d", tt.expectedStatus, res.StatusCode)
			}
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatalf("failed to read response body: %v", err)
			}

			if string(body) != tt.expectedBody {
				t.Errorf("expected body %q; got %q", tt.expectedBody, string(body))
			}

		})
	}
}
