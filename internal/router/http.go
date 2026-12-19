package router

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/ioncode/go_short/internal/config"
	"github.com/ioncode/go_short/internal/handler"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/pkg"
	"github.com/ioncode/go_short/pkg/http/audit"
	"github.com/ioncode/go_short/pkg/http/auth"
	"github.com/ioncode/go_short/pkg/http/request/payload"
	"github.com/ioncode/httpcodec"
)

func buildHTTPRouter(config *config.Config, repo service.SiteRepository, service *service.Shortner, authMiddleware *auth.AuthMiddleware, auditor *audit.Auditor) http.Handler {
	router := chi.NewRouter()
	// 1. Инициализируем кодек v0.0.4 через Functional Options.
	// Выставляем жесткий лимит входящего тела в 8 КБ (8192 байта) для защиты от OOM.
	// Настраиваем лимиты очистки мусора Keep-Alive сокетов и капы буферов ответов.
	codec := httpcodec.New(
		8192,
		httpcodec.WithMaxTrashRead(64*1024), // Очистка до 64 КБ для сохранения Keep-Alive сессий
		httpcodec.WithInitJSONBufferCap(4*1024),  // Старт буфера ответа с 4 КБ
		httpcodec.WithMaxJSONBufferCap(256*1024), // Защита от OOM: жесткий лимит буфера ответа 256 КБ
	)
	router.Use(
		payload.Middleware,
		pkg.GzipMiddleware,
		corsMiddleware,
		codec.Middleware(), // Автоматическая DoS-защита периметра на уровне сокета
	)

	// Внутренняя статистика (только проверка подсети, без генерации кук)
	router.With(handler.TrustedSubnetMiddleware(config.TrustedSubnet)).
		Get("/api/internal/stats", handler.GetStats(service, codec))

	// Группа пользовательских эндпоинтов с авторизацией по куке
	router.Group(func(r chi.Router) {
		r.Use(authMiddleware.EnsureUserHasID)

		// 3. Регистрируем эндпоинты и пробрасываем кодек как зависимость во все POST-фабрики
		r.With(auditor.Middleware).Get("/{alias}", handler.Get(service))
		r.Get("/ping", handler.Ping(repo))

		// Текстовый эндпоинт (Вход: text/plain, Выход: text/plain)
		r.With(chiMiddleware.AllowContentType("text/plain"), auditor.Middleware).Post("/", handler.Post(service, config.ShortBaseURL, codec))

		// Одиночный REST API эндпоинт (Вход: JSON, Выход: JSON)
		r.With(chiMiddleware.AllowContentType("application/json"), auditor.Middleware).Post("/api/shorten", handler.APIPost(service, config.ShortBaseURL, codec))

		// Пакетный REST API эндпоинт батчей (Вход: JSON-массив, Выход: JSON-массив)
		r.With(chiMiddleware.AllowContentType("application/json")).Post("/api/shorten/batch", handler.APIPostBatch(service, config.ShortBaseURL, codec))

		// Список сайтов пользователя (Выход: JSON-массив)
		r.Get("/api/user/urls", handler.GetUserSites(service, config.ShortBaseURL, codec))

		// Запрос на пакетное удаление ссылок пользователя (Вход: JSON-массив, Выход: JSON-ошибка авторизации или заголовок 202)
		r.Delete("/api/user/urls", handler.AsyncDeleteUserSites(service, codec))
	})
	return router
}
