package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/httpcodec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockStatsService реализует StatsService для модульного тестирования хэндлера.
type mockStatsService struct {
	stats model.StatsResponse
	err   error
}

func (m *mockStatsService) GetStats(ctx context.Context) (model.StatsResponse, error) {
	return m.stats, m.err
}

func TestTrustedSubnetMiddleware_And_GetStats(t *testing.T) {
	codec := httpcodec.New(8192)
	defaultStats := model.StatsResponse{
		URLs:  42,
		Users: 7,
	}

	tests := []struct {
		name           string
		trustedSubnet  string
		xRealIP        string
		serviceStats   model.StatsResponse
		serviceErr     error
		expectedStatus int
		expectedBody   *model.StatsResponse
	}{
		{
			name:           "Успешный запрос из доверенной подсети IPv4",
			trustedSubnet:  "192.168.1.0/24",
			xRealIP:        "192.168.1.15",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusOK,
			expectedBody:   &defaultStats,
		},
		{
			name:           "Успешный запрос из доверенной подсети IPv6",
			trustedSubnet:  "2001:db8::/32",
			xRealIP:        "2001:db8::1",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusOK,
			expectedBody:   &defaultStats,
		},
		{
			name:           "Успешный запрос с IPv4-mapped IPv6 адресом",
			trustedSubnet:  "10.0.0.0/8",
			xRealIP:        "::ffff:10.1.2.3",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusOK,
			expectedBody:   &defaultStats,
		},
		{
			name:           "Отказ: trusted_subnet не задан (пустая строка)",
			trustedSubnet:  "",
			xRealIP:        "192.168.1.15",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Отказ: невалидный CIDR в конфигурации",
			trustedSubnet:  "invalid-cidr",
			xRealIP:        "192.168.1.15",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Отказ: отсутствует заголовок X-Real-IP",
			trustedSubnet:  "192.168.1.0/24",
			xRealIP:        "",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Отказ: некорректный IP в заголовке X-Real-IP",
			trustedSubnet:  "192.168.1.0/24",
			xRealIP:        "not-an-ip",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Отказ: IP-адрес не входит в доверенную подсеть",
			trustedSubnet:  "192.168.1.0/24",
			xRealIP:        "10.0.0.5",
			serviceStats:   defaultStats,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "Ошибка 500 при сбое в сервисном слое",
			trustedSubnet:  "192.168.1.0/24",
			xRealIP:        "192.168.1.10",
			serviceErr:     errors.New("database connection lost"),
			expectedStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &mockStatsService{
				stats: tt.serviceStats,
				err:   tt.serviceErr,
			}

			mw := TrustedSubnetMiddleware(tt.trustedSubnet)
			handlerChain := mw(GetStats(svc, codec))

			req := httptest.NewRequest(http.MethodGet, "/api/internal/stats", nil)
			if tt.xRealIP != "" {
				req.Header.Set("X-Real-IP", tt.xRealIP)
			}

			rec := httptest.NewRecorder()
			handlerChain.ServeHTTP(rec, req)

			assert.Equal(t, tt.expectedStatus, rec.Code)

			if tt.expectedBody != nil {
				assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")

				var actual model.StatsResponse
				err := json.Unmarshal(rec.Body.Bytes(), &actual)
				require.NoError(t, err)
				assert.Equal(t, *tt.expectedBody, actual)
			}
		})
	}
}
