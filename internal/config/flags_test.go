package config

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// helper для сброса глобального состояния флагов и аргументов перед каждым тестом
func setupArgs(t *testing.T, args []string) {
	t.Helper()
	oldArgs := os.Args
	oldCommandLine := flag.CommandLine

	os.Args = append([]string{"cmd"}, args...)
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)

	t.Cleanup(func() {
		os.Args = oldArgs
		flag.CommandLine = oldCommandLine
	})
}

func TestParseFlags_Defaults(t *testing.T) {
	setupArgs(t, nil)

	cfg := ParseFlags()

	assert.Equal(t, ":8080", cfg.ServerAddress)
	assert.Equal(t, "http://localhost:8080", cfg.ShortBaseURL.String())
	assert.Equal(t, "storage.json", cfg.StoragePath)
	assert.Empty(t, cfg.DataBaseDSN)
	assert.Equal(t, "audit.json", cfg.AuditFile)
	assert.Empty(t, cfg.AuditURL)
	assert.False(t, cfg.EnableHTTPS)
}

func TestParseFlags_PriorityChain(t *testing.T) {
	// Создаём временный JSON-файл с конфигурацией
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.json")
	jsonContent := `{
		"server_address": "localhost:9000",
		"base_url": "https://example.com",
		"file_storage_path": "/tmp/json_storage.json",
		"database_dsn": "postgres://json_user@localhost/db",
		"audit_file": "/tmp/json_audit.json",
		"audit_url": "http://json.local",
		"enable_https": true
	}`
	require.NoError(t, os.WriteFile(configFile, []byte(jsonContent), 0600))

	// 1. JSON-файл задаёт базу (переопределяет дефолты)
	// 2. Флаг -a и -f переопределяют JSON-файл
	// 3. Переменная окружения SERVER_ADDRESS переопределяет флаг -a
	setupArgs(t, []string{
		"-c", configFile,
		"-a", "localhost:7070",
		"-f", "/tmp/flag_storage.json",
	})

	t.Setenv("SERVER_ADDRESS", "localhost:5050")

	cfg := ParseFlags()

	// Взято из ENV (высший приоритет)
	assert.Equal(t, "localhost:5050", cfg.ServerAddress)
	// Взято из флага CLI (выше JSON)
	assert.Equal(t, "/tmp/flag_storage.json", cfg.StoragePath)
	// Взято из JSON-файла (выше дефолтов, нормализован слэш)
	assert.Equal(t, "https://example.com", cfg.ShortBaseURL.String())
	assert.Equal(t, "postgres://json_user@localhost/db", cfg.DataBaseDSN)
	assert.Equal(t, "/tmp/json_audit.json", cfg.AuditFile)
	assert.Equal(t, "http://json.local", cfg.AuditURL)
	assert.True(t, cfg.EnableHTTPS)
}

func TestParseFlags_ConfigEnvOverridesFlag(t *testing.T) {
	tmpDir := t.TempDir()

	wrongConfig := filepath.Join(tmpDir, "wrong.json")
	require.NoError(t, os.WriteFile(wrongConfig, []byte(`{"server_address": ":1111"}`), 0600))

	rightConfig := filepath.Join(tmpDir, "right.json")
	require.NoError(t, os.WriteFile(rightConfig, []byte(`{"server_address": ":2222"}`), 0600))

	// Передаём один файл через -config, а другой через переменную CONFIG
	setupArgs(t, []string{"-config", wrongConfig})
	t.Setenv("CONFIG", rightConfig)

	cfg := ParseFlags()

	// Переменная окружения CONFIG должна победить флаг -config
	assert.Equal(t, ":2222", cfg.ServerAddress)
}

func TestNormalizeURL(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: ""},
		{input: "   ", want: ""},
		{input: "localhost:8080", want: "http://localhost:8080"},
		{input: "http://localhost:8080/", want: "http://localhost:8080"},
		{input: "https://example.com", want: "https://example.com"},
		{input: "  https://short.ru  ", want: "https://short.ru"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, normalizeURL(tt.input))
		})
	}
}
