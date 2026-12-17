package router

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/gorilla/securecookie"
	"github.com/ioncode/go_short/internal/config"
	"github.com/ioncode/go_short/internal/config/db"
	"github.com/ioncode/go_short/internal/handler"
	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/internal/repository"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/internal/tlsutil"
	"github.com/ioncode/go_short/pkg"
	"github.com/ioncode/go_short/pkg/http/audit"
	"github.com/ioncode/go_short/pkg/http/audit/remote"
	"github.com/ioncode/go_short/pkg/http/auth"
	"github.com/ioncode/go_short/pkg/http/request/payload"
	"github.com/ioncode/httpcodec"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"golang.org/x/sync/errgroup"
)

// Оставляем общую мидлварь только для CORS (ставим на весь роутер)
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

// Serve запускает основной HTTP-сервер утилиты сокращения ссылок и блокирует поток
// выполнения до получения системного сигнала отмены или возникновения критической ошибки.
//
// Функция оркеструет параллельный запуск веб-компонентов приложения с помощью
// errgroup.WithContext, обеспечивая деградацию и плавную остановку (Graceful Shutdown)
// HTTP-сервера и подсистемы аудита в течение 5 секунд после отмены контекста.
// Применяет оптимизацию middleware логирования на этапе инициализации в зависимости
// от установленного в конфигурации уровня логирования.
func Serve(ctx context.Context, config *config.Config) error {
	router, repo, auditor := SetupRouter(ctx, config)
	defer func() {
		_ = repo.Close()
	}()
	// По умолчанию отдаем чистый роутер без накладных расходов логгера
	var finalHandler = router

	// Проверяем уровень логирования один раз при старте сервера.
	// Подключаем middleware, только если в конфиге включен уровень Info (или ниже)
	if logger.Log.Core().Enabled(zapcore.InfoLevel) {
		finalHandler = logger.ResponseLogger(logger.RequestLogger(router))
	}
	srv := &http.Server{
		Addr:    config.ServerAddress,
		Handler: finalHandler,
	}

	// Создаем локальную группу ошибок для отслеживания параллельных процессов веб-слоя
	eg, localCtx := errgroup.WithContext(ctx)

	// Настраиваем TLS до запуска горутин, чтобы сразу вернуть ошибку при сбое генерации
	if config.EnableHTTPS {
		tlsCfg, err := tlsutil.NewSelfSignedConfig(config.ServerAddress, config.ShortBaseURL.Hostname())
		if err != nil {
			return fmt.Errorf("ошибка генерации TLS конфигурации: %w", err)
		}
		srv.TLSConfig = tlsCfg
	}

	// 1. Запуск HTTP/HTTPS-сервера
	eg.Go(func() error {
		if config.EnableHTTPS {
			logger.Log.Info("Запуск HTTPS сервера", zap.String("address", config.ServerAddress))
			if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("ошибка запуска HTTPS сервера: %w", err)
			}
			return nil
		}

		logger.Log.Info("Запуск HTTP сервера", zap.String("address", config.ServerAddress))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("ошибка запуска HTTP сервера: %w", err)
		}
		return nil
	})

	// 2. Ожидание сигнала отмены контекста и последующий Graceful Shutdown
	eg.Go(func() error {
		<-localCtx.Done()

		var shutdownErr error

		// Останавливаем HTTP-сервер
		httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelHTTP()
		if err := srv.Shutdown(httpCtx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("ошибка остановки HTTP сервера: %w", err))
		}

		// Останавливаем аудитор
		if err := auditor.Shutdown(5 * time.Second); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("ошибка остановки аудитора: %w", err))
		}

		return shutdownErr
	})

	// Ждем завершения процессов веб-компонента.
	// Если ListenAndServe упадет, eg.Wait() сразу вернет ошибку в main.
	return eg.Wait()
}

// SetupRouter выполняет сквозную конфигурацию и сборку инфраструктурных компонентов
// веб-слоя микросервиса.
//
// Функция решает следующие архитектурные задачи:
//  1. Инициализирует пул соединений к СУБД Postgres с тюнингом SetMaxOpenConns,
//     SetMaxIdleConns и ConnMaxLifetime или откатывается на in-memory репозиторий.
//  2. Конфигурирует защищенную сессионную куку аутентификации securecookie с бинарной
//     сериализацией UUID без накладных расходов пакета encoding/gob.
//  3. Регистрирует наблюдателей файлового и сетевого асинхронного аудита в подсистеме.
//  4. Настраивает кодек httpcodec v0.0.4 с лимитом тела запроса в 8 КБ для превентивной
//     DoS-защиты периметра и ограничивает капы буферов выделения памяти во избежание OOM.
//  5. Формирует цепочку глобальных Middleware и монтирует эндпоинты API.
//
// Возвращает готовый к работе http.Handler, интерфейс хранилища и инстанс аудитора
// для последующего контроля их жизненного цикла.
func SetupRouter(ctx context.Context, config *config.Config) (http.Handler, service.SiteRepository, *audit.Auditor) {
	var repo service.SiteRepository
	if config.DataBaseDSN == "" {
		repo = repository.NewMapRepository(config.StoragePath)
	} else {
		err := db.RunPostgressMigrations(config.DataBaseDSN)
		if err != nil {
			log.Fatalf("Failed to run migrations: %v", err)
		}
		sqlDB, err := sql.Open("pgx", config.DataBaseDSN)
		if err != nil {
			log.Fatalf("Failed to open connection: %v", err)
		}
		// === НАЧАЛО ОПТИМИЗАЦИИ ПУЛА СОЕДИНЕНИЙ ===
		// 1. Ограничиваем максимальное количество ОДНОВРЕМЕННО ОТКРЫТЫХ соединений к СУБД.
		// Значение должно быть строго меньше, чем max_connections в настройках самого Postgres (например, 20-30).
		sqlDB.SetMaxOpenConns(30)

		// 2. Ограничиваем максимальное количество простаивающих (idle) соединений в пуле.
		// Это удерживает сессии открытыми, предотвращая постоянные вызовы connect/dial на каждый запрос.
		sqlDB.SetMaxIdleConns(30)

		// 3. Время жизни соединения в пуле (предотвращает утечки памяти и ресурсов на стороне СУБД)
		sqlDB.SetConnMaxLifetime(5 * time.Minute)
		// === КОНЕЦ ОПТИМИЗАЦИИ ===
		repo = repository.NewPostgresSitesRepository(sqlDB)
	}

	// not persisted random key for userAuthMiddleware
	hashKey := securecookie.GenerateRandomKey(64)

	sc := securecookie.New(hashKey, nil)

	// КРИТИЧЕСКАЯ ОПТИМИЗАЦИЯ: полностью отключаем Gob.
	// Теперь securecookie работает с бинарным UUID напрямую!
	sc.SetSerializer(pkg.UUIDCodec{})

	authMiddleware := auth.NewAuthMiddleware(sc)

	service := service.NewShortner(repo)

	// Передаем родительский ctx в аудитор
	auditor := audit.New(ctx, logger.Log, 500, 4)

	// Динамически подключаем аудит в файл, если передан параметр
	if config.AuditFile != "" {
		fileObs, err := audit.NewFileObserver(config.AuditFile, logger.Log)
		if err != nil {
			logger.Log.Error("Не удалось подключить файловый приемник аудита", zap.Error(err))
		} else {
			auditor.Register(fileObs)
			logger.Log.Info("Файловый приемник аудита успешно подключен")
		}
	}

	// и в сетевой приемник
	if config.AuditURL != "" {
		remoteObs, err := remote.NewRemoteObserver(config.AuditURL, logger.Log)
		if err != nil {
			logger.Log.Error("Не удалось подключить сетевой приемник аудита", zap.Error(err))
		} else {
			auditor.Register(remoteObs)
			logger.Log.Info("Сетевой приемник аудита успешно подключен", zap.String("target_url", config.AuditURL))
		}
	}

	// 1. Инициализируем кодек v0.0.4 через Functional Options.
	// Выставляем жесткий лимит входящего тела в 8 КБ (8192 байта) для защиты от OOM.
	// Настраиваем лимиты очистки мусора Keep-Alive сокетов и капы буферов ответов.
	codec := httpcodec.New(
		8192,
		httpcodec.WithMaxTrashRead(64*1024), // Очистка до 64 КБ для сохранения Keep-Alive сессий
		httpcodec.WithInitJSONBufferCap(4*1024),  // Старт буфера ответа с 4 КБ
		httpcodec.WithMaxJSONBufferCap(256*1024), // Защита от OOM: жесткий лимит буфера ответа 256 КБ
	)

	// 2. Собираем базовую цепочку Middleware через .Use() на корневом роутере.
	// codec.Middleware() автоматически синхронизирует MaxBytesReader сокета под лимит 8 КБ
	router := chi.NewRouter()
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

	return router, repo, auditor

}
