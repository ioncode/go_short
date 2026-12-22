package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "net/http/pprof"

	"github.com/ioncode/go_short/internal/config"
	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/internal/router"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

var (
	buildVersion = "N/A"
	buildDate    = "N/A"
	buildCommit  = "N/A"
)

func printBuildInfo() {
	fmt.Printf("Build version: %s\n", buildVersion)
	fmt.Printf("Build date: %s\n", buildDate)
	fmt.Printf("Build commit: %s\n", buildCommit)
}

func main() {
	printBuildInfo()
	// 1. Инициализируем глобальный логгер zap
	if err := logger.Initialize("INFO"); err != nil {
		log.Panic("Не удалось инициализировать логгер: ", err)
	}

	defer func() {
		_ = logger.Sync() // Сбрасываем буфер логов перед закрытием
	}()

	// 2. Загружаем флаги конфигурации
	cfg, err := config.ParseFlags(os.Args[1:])
	if err != nil {
		logger.Log.Error("Не удалось прочитать конфигурацию приложения", zap.Error(err))
		return
	}

	logger.Log.Info("Запуск приложения",
		zap.String("HTTP address", cfg.ServerAddress),
		zap.String("gRPC address", cfg.GRPCServerAddress),
		zap.String("storage_path", cfg.StoragePath),
		zap.Bool("database_enabled", cfg.DataBaseDSN != ""),
		zap.Bool("TLS", cfg.EnableHTTPS),
	)

	// 3. Создаем контекст перехвата сигналов ОС (Ctrl+C, kill)
	rootCtx, cancelApp := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	defer cancelApp()
	// 4. Создаем errgroup на базе фонового контекста для оркестрации компонентов
	g, gCtx := errgroup.WithContext(rootCtx)

	// 5. Запускаем Веб-сервер (внутри которого сгруппированы http.Server и Auditor)
	g.Go(func() error {
		// router.Serve блокируется, принимает контекст отмены и возвращает error
		return router.Serve(gCtx, cfg)
	})

	// Добавление изолированного сервера pprof в errgroup
	g.Go(func() error {
		pprofServer := &http.Server{
			Addr:    "localhost:6060",
			Handler: http.DefaultServeMux,
		}

		go func() {
			<-gCtx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = pprofServer.Shutdown(shutdownCtx)
		}()

		logger.Log.Info("Запуск профилировщика pprof", zap.String("pprof_address", "http://localhost:6060/debug/pprof/"))
		if err := pprofServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Log.Error("Сервер pprof аварийно остановлен", zap.Error(err))
			return err
		}
		return nil
	})

	// 6. Ожидаем завершения всех горутин в группе
	if err := g.Wait(); err != nil {
		logger.Log.Error("Приложение остановлено с ошибкой", zap.Error(err))
		return // Исправлено: просто выходим из main, давая отработать defer
	}

	logger.Log.Info("Приложение корректно остановлено")
}
