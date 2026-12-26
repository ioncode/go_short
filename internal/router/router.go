package router

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/gorilla/securecookie"
	"github.com/ioncode/go_short/internal/config"
	"github.com/ioncode/go_short/internal/config/db"
	grpcserver "github.com/ioncode/go_short/internal/grpc"
	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/internal/repository"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/internal/tlsutil"
	"github.com/ioncode/go_short/pkg"
	"github.com/ioncode/go_short/pkg/audit"
	"github.com/ioncode/go_short/pkg/audit/remote"
	tokenauth "github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/pkg/http/auth"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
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
	router, repo, auditor, svc, tokenManager, err := initCore(ctx, config)
	if err != nil {
		if repo != nil {
			_ = repo.Close()
		}
		return err
	}
	defer func() {
		if closeErr := repo.Close(); closeErr != nil {
			logger.Log.Error("Ошибка при закрытии БД", zap.Error(closeErr))
		}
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

	var (
		tlsCfg *tls.Config
	)
	// Настраиваем TLS до запуска горутин, чтобы сразу вернуть ошибку при сбое генерации
	if config.EnableHTTPS {
		tlsCfg, err = tlsutil.NewSelfSignedConfig(config.ServerAddress, config.ShortBaseURL.Hostname())
		if err != nil {
			return fmt.Errorf("ошибка генерации TLS конфигурации: %w", err)
		}
		srv.TLSConfig = tlsCfg
	}
	grpcSrv := grpcserver.NewServer(svc, config.ShortBaseURL, tokenManager, tlsCfg)

	// Открываем оба сокета синхронно до запуска горутин (fail-fast при занятом порте)
	httpLis, err := net.Listen("tcp", config.ServerAddress)
	if err != nil {
		return fmt.Errorf("ошибка привязки HTTP-адреса %s: %w", config.ServerAddress, err)
	}

	grpcLis, err := net.Listen("tcp", config.GRPCServerAddress)
	if err != nil {
		_ = httpLis.Close()
		return fmt.Errorf("ошибка привязки gRPC-адреса %s: %w", config.GRPCServerAddress, err)
	}

	// 1. Запуск HTTP/HTTPS-сервера на готовом listener
	eg.Go(func() error {
		if config.EnableHTTPS {
			logger.Log.Info("Запуск HTTPS сервера", zap.String("address", httpLis.Addr().String()))
			if err := srv.ServeTLS(httpLis, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("ошибка запуска HTTPS сервера: %w", err)
			}
			return nil
		}

		logger.Log.Info("Запуск HTTP сервера", zap.String("address", httpLis.Addr().String()))
		if err := srv.Serve(httpLis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("ошибка запуска HTTP сервера: %w", err)
		}
		return nil
	})

	// 2. Запуск gRPC-сервера на готовом listener
	eg.Go(func() error {
		logger.Log.Info("Запуск gRPC сервера", zap.String("address", grpcLis.Addr().String()))
		if err := grpcSrv.Serve(grpcLis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("ошибка запуска gRPC сервера: %w", err)
		}
		return nil
	})

	// 3. Параллельный Graceful Shutdown по <-localCtx.Done()
	eg.Go(func() error {
		<-localCtx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var (
			wg      sync.WaitGroup
			httpErr error
		)

		// Параллельно запускаем плавную остановку HTTP-сервера
		wg.Go(func() {
			if err := srv.Shutdown(shutdownCtx); err != nil {
				httpErr = fmt.Errorf("остановка HTTP-сервера: %w", err)
			}
		})

		// Параллельно запускаем плавную остановку gRPC-сервера с принудительным Stop по общему дедлайну
		grpcDone := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(grpcDone)
		}()

		wg.Go(func() {
			select {
			case <-grpcDone:
			case <-shutdownCtx.Done():
				logger.Log.Warn("Таймаут плавной остановки gRPC-сервера, активные запросы будут принудительно прерваны")
				grpcSrv.Stop()
				<-grpcDone
			}
		})

		wg.Wait()

		var errs error
		errs = errors.Join(errs, httpErr)
		if err := auditor.Shutdown(5 * time.Second); err != nil {
			errs = errors.Join(errs, fmt.Errorf("остановка подсистемы аудита: %w", err))
		}

		return errs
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
// Возвращает готовый к работе http.Handler, интерфейс хранилища, инстанс аудитора
// для последующего контроля их жизненного цикла и ошибку инициализации.
func SetupRouter(ctx context.Context, config *config.Config) (http.Handler, service.SiteRepository, *audit.Auditor, error) {
	h, repo, auditor, _, _, err := initCore(ctx, config)
	if err != nil {
		return nil, nil, nil, err
	}
	return h, repo, auditor, nil
}

func initCore(ctx context.Context, config *config.Config) (http.Handler, service.SiteRepository, *audit.Auditor, *service.Shortner, *tokenauth.TokenManager, error) {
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

	tokenManager := tokenauth.NewTokenManager(sc)
	authMiddleware := auth.NewAuthMiddleware(tokenManager)

	// Передаем родительский ctx в аудитор
	auditor := audit.New(ctx, logger.Log, 500, 4)

	service := service.NewShortner(repo, auditor)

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

	router, err := buildHTTPRouter(config, repo, service, authMiddleware)
	return router, repo, auditor, service, tokenManager, err
}
