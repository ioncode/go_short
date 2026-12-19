package config

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config содержит глобальные настройки конфигурации приложения.
type Config struct {
	ShortBaseURL      *url.URL `json:"-"`
	ServerAddress     string   `json:"server_address"`
	BaseURL           string   `json:"base_url"`
	StoragePath       string   `json:"file_storage_path"`
	DataBaseDSN       string   `json:"database_dsn"`
	AuditFile         string   `json:"audit_file"`
	AuditURL          string   `json:"audit_url"`
	TrustedSubnet     string   `json:"trusted_subnet"`
	GRPCServerAddress string   `json:"grpc_server_address"`
	EnableHTTPS       bool     `json:"enable_https"`
}

func defaultConfig() Config {
	return Config{
		ServerAddress:     ":8080",
		BaseURL:           "http://localhost:8080",
		StoragePath:       "storage.json",
		AuditFile:         "audit.json",
		GRPCServerAddress: ":3200",
	}
}

// ParseFlags парсит переданные флаги командной строки и переменные окружения,
// а также выполняет нормализацию и валидацию критичных сетевых адресов.
func ParseFlags(args []string) (*Config, error) {
	cfg := defaultConfig()
	var configPath string
	fs := flag.NewFlagSet("shortener", flag.ContinueOnError)

	fs.StringVar(&cfg.ServerAddress, "a", cfg.ServerAddress, "адрес запуска HTTP-сервера")
	fs.StringVar(&cfg.BaseURL, "b", cfg.BaseURL, "базовый адрес сокращённого URL")
	fs.StringVar(&cfg.StoragePath, "f", cfg.StoragePath, "путь к файлу хранения")
	fs.StringVar(&cfg.DataBaseDSN, "d", cfg.DataBaseDSN, "строка подключения к БД")
	fs.StringVar(&cfg.AuditFile, "audit-file", cfg.AuditFile, "файл логов аудита")
	fs.StringVar(&cfg.AuditURL, "audit-url", cfg.AuditURL, "URL сервера аудита")
	fs.StringVar(&cfg.TrustedSubnet, "t", cfg.TrustedSubnet, "доверенная подсеть (CIDR)")
	fs.BoolVar(&cfg.EnableHTTPS, "s", cfg.EnableHTTPS, "включить HTTPS")
	fs.StringVar(&configPath, "c", "", "путь к JSON-конфигу")
	fs.StringVar(&configPath, "config", "", "путь к JSON-конфигу")
	fs.StringVar(&cfg.GRPCServerAddress, "g", cfg.GRPCServerAddress, "адрес запуска GRPC-сервера")

	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("parse flags: %w", err)
	}

	// 1. Если указан файл конфига — загружаем поверх дефолтов и накатываем явно переданные флаги
	if path := cmp.Or(os.Getenv("CONFIG"), configPath); path != "" {
		fileCfg := defaultConfig()
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config file: %w", err)
		}
		if err := json.Unmarshal(data, &fileCfg); err != nil {
			return nil, fmt.Errorf("parse config file: %w", err)
		}

		// Переносим поверх файла только те флаги, которые реально передали в CLI
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "a":
				fileCfg.ServerAddress = cfg.ServerAddress
			case "b":
				fileCfg.BaseURL = cfg.BaseURL
			case "f":
				fileCfg.StoragePath = cfg.StoragePath
			case "d":
				fileCfg.DataBaseDSN = cfg.DataBaseDSN
			case "audit-file":
				fileCfg.AuditFile = cfg.AuditFile
			case "audit-url":
				fileCfg.AuditURL = cfg.AuditURL
			case "t":
				fileCfg.TrustedSubnet = cfg.TrustedSubnet
			case "s":
				fileCfg.EnableHTTPS = cfg.EnableHTTPS
			case "g":
				fileCfg.GRPCServerAddress = cfg.GRPCServerAddress
			}
		})
		cfg = fileCfg
	}

	// 2. Переменные окружения (высший приоритет)
	cfg.ServerAddress = cmp.Or(os.Getenv("SERVER_ADDRESS"), cfg.ServerAddress)
	cfg.GRPCServerAddress = cmp.Or(os.Getenv("GRPC_SERVER_ADDRESS"), cfg.GRPCServerAddress)
	cfg.BaseURL = cmp.Or(os.Getenv("BASE_URL"), cfg.BaseURL)
	cfg.StoragePath = cmp.Or(os.Getenv("FILE_STORAGE_PATH"), cfg.StoragePath)
	cfg.DataBaseDSN = cmp.Or(os.Getenv("DATABASE_DSN"), cfg.DataBaseDSN)
	cfg.AuditFile = cmp.Or(os.Getenv("AUDIT_FILE"), cfg.AuditFile)
	cfg.AuditURL = cmp.Or(os.Getenv("AUDIT_URL"), cfg.AuditURL)
	if v, ok := os.LookupEnv("TRUSTED_SUBNET"); ok {
		cfg.TrustedSubnet = v
	}

	if v, err := strconv.ParseBool(os.Getenv("ENABLE_HTTPS")); err == nil {
		cfg.EnableHTTPS = v
	}

	// 3. Нормализация URL
	cfg.AuditURL = normalizeURL(cfg.AuditURL)
	parsedURL, err := url.Parse(normalizeURL(cfg.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	cfg.ShortBaseURL = parsedURL

	return &cfg, nil
}

// normalizeURL автоматически добавляет http:// к сырым адресам (например, "localhost:8080"),
// если пользователь забыл указать протокол схемы при запуске.
func normalizeURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}

	// Если адрес передан без протокола, url.Parse воспримет его некорректно.
	// Проверяем явное наличие разделителя схемы.
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		// Автоматически подставляем дефолтный http://
		rawURL = "http://" + rawURL
	}

	// Гарантируем отсутствие слэша на конце для будущих хэндлеров
	rawURL = strings.TrimSuffix(rawURL, "/")

	return rawURL
}
