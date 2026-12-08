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
	ShortBaseURL  *url.URL `json:"-"`
	ServerAddress string   `json:"server_address"`
	BaseURL       string   `json:"base_url"`
	StoragePath   string   `json:"file_storage_path"`
	DataBaseDSN   string   `json:"database_dsn"`
	AuditFile     string   `json:"audit_file"`
	AuditURL      string   `json:"audit_url"`
	EnableHTTPS   bool     `json:"enable_https"`
}

func defaultConfig() Config {
	return Config{
		ServerAddress: ":8080",
		BaseURL:       "http://localhost:8080",
		StoragePath:   "storage.json",
		AuditFile:     "audit.json",
	}
}

// ParseFlags парсит переданные флаги командной строки и переменные окружения,
// а также выполняет нормализацию и валидацию критичных сетевых адресов.
func ParseFlags() *Config {
	cfg := defaultConfig()
	var configPath string

	flag.StringVar(&cfg.ServerAddress, "a", cfg.ServerAddress, "адрес запуска HTTP-сервера")
	flag.StringVar(&cfg.BaseURL, "b", cfg.BaseURL, "базовый адрес сокращённого URL")
	flag.StringVar(&cfg.StoragePath, "f", cfg.StoragePath, "путь к файлу хранения")
	flag.StringVar(&cfg.DataBaseDSN, "d", cfg.DataBaseDSN, "строка подключения к БД")
	flag.StringVar(&cfg.AuditFile, "audit-file", cfg.AuditFile, "файл логов аудита")
	flag.StringVar(&cfg.AuditURL, "audit-url", cfg.AuditURL, "URL сервера аудита")
	flag.BoolVar(&cfg.EnableHTTPS, "s", cfg.EnableHTTPS, "включить HTTPS")
	flag.StringVar(&configPath, "c", "", "путь к JSON-конфигу")
	flag.StringVar(&configPath, "config", "", "путь к JSON-конфигу")
	flag.Parse()

	// 1. Если указан файл конфига — загружаем поверх дефолтов и накатываем явно переданные флаги
	if path := cmp.Or(os.Getenv("CONFIG"), configPath); path != "" {
		fileCfg := defaultConfig()
		data, err := os.ReadFile(path)
		if err != nil {
			panic(fmt.Sprintf("read config file: %v", err))
		}
		if err := json.Unmarshal(data, &fileCfg); err != nil {
			panic(fmt.Sprintf("parse config file: %v", err))
		}

		// Переносим поверх файла только те флаги, которые реально передали в CLI
		flag.Visit(func(f *flag.Flag) {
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
			case "s":
				fileCfg.EnableHTTPS = cfg.EnableHTTPS
			}
		})
		cfg = fileCfg
	}

	// 2. Переменные окружения (высший приоритет)
	cfg.ServerAddress = cmp.Or(os.Getenv("SERVER_ADDRESS"), cfg.ServerAddress)
	cfg.BaseURL = cmp.Or(os.Getenv("BASE_URL"), cfg.BaseURL)
	cfg.StoragePath = cmp.Or(os.Getenv("FILE_STORAGE_PATH"), cfg.StoragePath)
	cfg.DataBaseDSN = cmp.Or(os.Getenv("DATABASE_DSN"), cfg.DataBaseDSN)
	cfg.AuditFile = cmp.Or(os.Getenv("AUDIT_FILE"), cfg.AuditFile)
	cfg.AuditURL = cmp.Or(os.Getenv("AUDIT_URL"), cfg.AuditURL)
	if v, err := strconv.ParseBool(os.Getenv("ENABLE_HTTPS")); err == nil {
		cfg.EnableHTTPS = v
	}

	// 3. Нормализация URL
	cfg.AuditURL = normalizeURL(cfg.AuditURL)
	parsedURL, err := url.Parse(normalizeURL(cfg.BaseURL))
	if err != nil {
		panic("invalid base URL: " + err.Error())
	}
	cfg.ShortBaseURL = parsedURL

	return &cfg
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
