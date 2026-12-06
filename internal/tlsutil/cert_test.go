package tlsutil

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSelfSignedConfig(t *testing.T) {
	serverAddr := "192.168.1.50:8443"
	baseURLHost := "shortener.local"

	tlsCfg, err := NewSelfSignedConfig(serverAddr, baseURLHost)
	require.NoError(t, err)
	require.NotNil(t, tlsCfg)

	assert.Equal(t, uint16(tls.VersionTLS12), tlsCfg.MinVersion)
	require.Len(t, tlsCfg.Certificates, 1)

	// Парсим сгенерированный сертификат, чтобы проверить его поля
	certBytes := tlsCfg.Certificates[0].Certificate[0]
	x509Cert, err := x509.ParseCertificate(certBytes)
	require.NoError(t, err)

	// Проверяем срок действия
	now := time.Now()
	assert.True(t, now.After(x509Cert.NotBefore))
	assert.True(t, now.Before(x509Cert.NotAfter))

	// Проверяем добавленные DNS-имена
	assert.Contains(t, x509Cert.DNSNames, "localhost")
	assert.Contains(t, x509Cert.DNSNames, "shortener.local")

	// Проверяем добавленные IP-адреса
	var ipStrings []string
	for _, ip := range x509Cert.IPAddresses {
		ipStrings = append(ipStrings, ip.String())
	}
	assert.Contains(t, ipStrings, "127.0.0.1")
	assert.Contains(t, ipStrings, "::1")
	assert.Contains(t, ipStrings, "192.168.1.50")
}

func TestExtractHosts(t *testing.T) {
	tests := []struct {
		name        string
		serverAddr  string
		baseURLHost string
		wantIPs     []string
		wantDNS     []string
	}{
		{
			name:        "стандартные локальные настройки",
			serverAddr:  ":8080",
			baseURLHost: "localhost",
			wantIPs:     []string{"127.0.0.1", "::1"},
			wantDNS:     []string{"localhost"},
		},
		{
			name:        "нулевой адрес прослушивания отбрасывается",
			serverAddr:  "0.0.0.0:8443",
			baseURLHost: "my-service.ru",
			wantIPs:     []string{"127.0.0.1", "::1"},
			wantDNS:     []string{"localhost", "my-service.ru"},
		},
		{
			name:        "кастомный IP и домен",
			serverAddr:  "10.0.0.5:443",
			baseURLHost: "example.org",
			wantIPs:     []string{"127.0.0.1", "::1", "10.0.0.5"},
			wantDNS:     []string{"localhost", "example.org"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ips, dnsNames := extractHosts(tt.serverAddr, tt.baseURLHost)

			var gotIPs []string
			for _, ip := range ips {
				gotIPs = append(gotIPs, ip.String())
			}

			assert.ElementsMatch(t, tt.wantIPs, gotIPs)
			assert.ElementsMatch(t, tt.wantDNS, dnsNames)
		})
	}
}

func TestTLSServerHandshake(t *testing.T) {
	tlsCfg, err := NewSelfSignedConfig("127.0.0.1:0", "localhost")
	require.NoError(t, err)

	// Поднимаем тестовый HTTPS-сервер с нашей конфигурацией
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secure ok"))
	}))
	ts.TLS = tlsCfg
	ts.StartTLS()
	defer ts.Close()

	// Создаём клиент, который доверяет самоподписанному сертификату
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	resp, err := client.Get(ts.URL)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, resp.Body.Close())
	}()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "secure ok", string(body))
}
