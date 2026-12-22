package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFlags_Defaults(t *testing.T) {
	cfg, err := ParseFlags(nil)
	require.NoError(t, err)

	assert.Equal(t, ":8080", cfg.ServerAddress)
	assert.Equal(t, "http://localhost:8080", cfg.ShortBaseURL.String())
	assert.Equal(t, "storage.json", cfg.StoragePath)
	assert.Empty(t, cfg.DataBaseDSN)
	assert.Equal(t, "audit.json", cfg.AuditFile)
	assert.Empty(t, cfg.AuditURL)
	assert.False(t, cfg.EnableHTTPS)
	assert.Empty(t, cfg.TrustedSubnet)
	assert.Equal(t, ":3200", cfg.GRPCServerAddress)
}

func TestParseFlags_PriorityChain(t *testing.T) {
	// Создаём временный JSON-файл с конфигурацией
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.json")
	jsonContent := `{
		"server_address": "localhost:9000",
		"grpc_server_address": "localhost:9200",
		"base_url": "https://example.com",
		"file_storage_path": "/tmp/json_storage.json",
		"database_dsn": "postgres://json_user@localhost/db",
		"audit_file": "/tmp/json_audit.json",
		"audit_url": "http://json.local",
		"enable_https": true,
		"trusted_subnet": "10.0.0.0/8"
	}`
	require.NoError(t, os.WriteFile(configFile, []byte(jsonContent), 0600))

	// 1. JSON-файл задаёт базу (переопределяет дефолты)
	// 2. Флаг -a и -f переопределяют JSON-файл
	// 3. Переменная окружения SERVER_ADDRESS переопределяет флаг -a

	t.Setenv("SERVER_ADDRESS", "localhost:5050")

	cfg, err := ParseFlags([]string{
		"-c", configFile,
		"-a", "localhost:7070",
		"-f", "/tmp/flag_storage.json",
	})
	require.NoError(t, err)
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
	assert.Equal(t, "10.0.0.0/8", cfg.TrustedSubnet)
	assert.Equal(t, "localhost:9200", cfg.GRPCServerAddress)
}

func TestParseFlags_ConfigEnvOverridesFlag(t *testing.T) {
	tmpDir := t.TempDir()

	wrongConfig := filepath.Join(tmpDir, "wrong.json")
	require.NoError(t, os.WriteFile(wrongConfig, []byte(`{"server_address": ":1111"}`), 0600))

	rightConfig := filepath.Join(tmpDir, "right.json")
	require.NoError(t, os.WriteFile(rightConfig, []byte(`{"server_address": ":2222"}`), 0600))

	// Передаём один файл через -config, а другой через переменную CONFIG
	t.Setenv("CONFIG", rightConfig)

	cfg, err := ParseFlags([]string{"-config", wrongConfig})
	require.NoError(t, err)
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

func TestParseFlags_Errors(t *testing.T) {
	t.Run("missing config file", func(t *testing.T) {
		cfg, err := ParseFlags([]string{"-c", "/non/existent/path/config.json"})
		require.Error(t, err)
		assert.Nil(t, cfg)
	})

	t.Run("invalid json in config file", func(t *testing.T) {
		tmpDir := t.TempDir()
		badConfig := filepath.Join(tmpDir, "bad.json")
		require.NoError(t, os.WriteFile(badConfig, []byte("{invalid-json}"), 0600))

		cfg, err := ParseFlags([]string{"-c", badConfig})
		require.Error(t, err)
		assert.Nil(t, cfg)
	})

	t.Run("unknown flag", func(t *testing.T) {
		cfg, err := ParseFlags([]string{"--unknown-flag"})
		require.Error(t, err)
		assert.Nil(t, cfg)
	})

	t.Run("invalid base url", func(t *testing.T) {
		cfg, err := ParseFlags([]string{"-b", "http://[::1]:namedport"})
		require.Error(t, err)
		assert.Nil(t, cfg)
	})
}

func TestParseFlags_TrustedSubnetPriority(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "subnet.json")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`{"trusted_subnet":"10.10.0.0/16"}`), 0600))

	t.Run("flag overrides json", func(t *testing.T) {
		got, err := ParseFlags([]string{"-c", cfgPath, "-t", "172.16.0.0/12"})
		require.NoError(t, err)
		assert.Equal(t, "172.16.0.0/12", got.TrustedSubnet)
	})

	t.Run("env overrides flag", func(t *testing.T) {
		t.Setenv("TRUSTED_SUBNET", "192.168.100.0/24")
		got, err := ParseFlags([]string{"-c", cfgPath, "-t", "172.16.0.0/12"})
		require.NoError(t, err)
		assert.Equal(t, "192.168.100.0/24", got.TrustedSubnet)
	})

	t.Run("empty env resets subnet from json and flag", func(t *testing.T) {
		t.Setenv("TRUSTED_SUBNET", "")
		got, err := ParseFlags([]string{"-c", cfgPath, "-t", "172.16.0.0/12"})
		require.NoError(t, err)
		assert.Empty(t, got.TrustedSubnet)
	})

}

func TestParseFlags_GRPCServerAddressPriority(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "grpc.json")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`{"grpc_server_address":":3300"}`), 0600))

	t.Run("flag overrides json", func(t *testing.T) {
		got, err := ParseFlags([]string{"-c", cfgPath, "-g", ":3400"})
		require.NoError(t, err)
		assert.Equal(t, ":3400", got.GRPCServerAddress)
	})

	t.Run("env overrides flag", func(t *testing.T) {
		t.Setenv("GRPC_SERVER_ADDRESS", ":3500")
		got, err := ParseFlags([]string{"-c", cfgPath, "-g", ":3400"})
		require.NoError(t, err)
		assert.Equal(t, ":3500", got.GRPCServerAddress)
	})
}
