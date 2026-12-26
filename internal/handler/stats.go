package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/httpcodec"
	"go.uber.org/zap"
)

// StatsService определяет интерфейс для получения агрегированной статистики сервиса.
type StatsService interface {
	GetStats(ctx context.Context) (model.StatsResponse, error)
}

// TrustedSubnetMiddleware проверяет, входит ли IP-адрес клиента из заголовка X-Real-IP
// в доверенную подсеть (CIDR).
//
// Парсинг подсети выполняется единожды на этапе инициализации маршрутизатора (zero-alloc на запрос).
// Если строка trustedSubnet пуста, доступ к эндпоинту закрывается для всех запросов (403 Forbidden).
// Если передан непустой, но некорректный CIDR, возвращается ошибка инициализации маршрута.
func TrustedSubnetMiddleware(trustedSubnet string) (func(http.Handler) http.Handler, error) {
	if trustedSubnet == "" {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
				http.Error(res, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			})
		}, nil
	}

	prefix, err := netip.ParsePrefix(trustedSubnet)
	if err != nil {
		return nil, fmt.Errorf("некорректный формат CIDR в trusted_subnet (%q): %w", trustedSubnet, err)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
			realIP := req.Header.Get("X-Real-IP")
			if realIP == "" {
				http.Error(res, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}

			addr, err := netip.ParseAddr(realIP)
			if err != nil || !prefix.Contains(addr.Unmap()) {
				http.Error(res, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}

			next.ServeHTTP(res, req)
		})
	}, nil
}

// GetStats обрабатывает внутренние GET-запросы на получение статистики (/api/internal/stats).
//
// Ответ сериализуется в JSON через пул буферов httpcodec для исключения лишних аллокаций памяти.
func GetStats(s StatsService, codec *httpcodec.Codec) http.HandlerFunc {
	return func(res http.ResponseWriter, req *http.Request) {
		stats, err := s.GetStats(req.Context())
		if err != nil {
			logger.Log.Error("Ошибка получения статистики сервиса", zap.Error(err))
			writeJSONError(res, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError, codec)
			return
		}

		codec.WriteJSON(res, http.StatusOK, &stats)
	}
}
