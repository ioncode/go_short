package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/go-resty/resty/v2"
	"github.com/ioncode/go_short/internal/config"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/go_short/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_main(t *testing.T) {
	// запускаем тестовый сервер, будет выбран первый свободный порт
	shortBaseURL, _ := url.Parse("http://localhost:8080/")
	router, repo, _, err := router.SetupRouter(context.Background(), &config.Config{
		ServerAddress: ":8080",
		ShortBaseURL:  shortBaseURL,
		StoragePath:   "test_storage.json",
	})
	require.NoError(t, err)
	srv := httptest.NewServer(router)

	t.Cleanup(func() {
		// останавливаем сервер после завершения теста
		srv.Close()
		//закрываем репозиторий
		_ = repo.Close()
		//удаляем файл хранения
		_ = os.Remove("test_storage.json")
	})

	//save site for reading in tests
	request := resty.New().R()
	request.Method = http.MethodPost
	request.Body = "https://yandex.ru"
	request.URL = srv.URL + "/"
	resp, err := request.Send()
	assert.NoError(t, err, "error making HTTP request for store site")
	body := string(resp.Body())
	alias := body[len(body)-8:]

	tests := []struct {
		name                    string
		method                  string
		path                    string
		body                    string
		expectedLocation        string
		expectedBody            string
		contentType             string
		expectedContentType     string
		contentEncoding         string
		expectedContentEncoding string
		expectedCode            int
	}{
		{
			name:         "Short new site",
			method:       http.MethodPost,
			path:         "/",
			body:         "ya.ru",
			expectedCode: http.StatusCreated,
		},
		{
			name:             "Get stored site",
			method:           http.MethodGet,
			path:             "/" + alias,
			expectedCode:     http.StatusTemporaryRedirect,
			expectedLocation: "https://yandex.ru",
		},
		{
			name:         "Get not existing site",
			method:       http.MethodGet,
			path:         "/123",
			expectedCode: http.StatusBadRequest,
		},
		{
			name:                    "Store allready stored VIA REST",
			method:                  http.MethodPost,
			path:                    "/api/shorten",
			body:                    `{"url": "Https://yandex.Ru"}`,
			contentType:             "application/json",
			expectedCode:            http.StatusConflict,
			expectedBody:            "{\"result\":\"http://localhost:8080/" + alias + "\"}\n",
			expectedContentEncoding: "gzip",
		},
		{
			name:                    "Short site via JSON REST API",
			method:                  http.MethodPost,
			path:                    "/api/shorten",
			body:                    `{"url": "Https://practicum.yandex.Ru"}`,
			expectedCode:            http.StatusCreated,
			contentType:             "application/json",
			expectedContentType:     "application/json",
			contentEncoding:         "gzip",
			expectedContentEncoding: "gzip",
		},
		{
			name:                "Payload error in JSON REST API",
			method:              http.MethodPost,
			path:                "/api/shorten",
			body:                `{"badkey": "Https://practicum.yandex.Ru"}`,
			expectedCode:        http.StatusBadRequest,
			contentType:         "application/json",
			expectedContentType: "application/json",
		},
		{
			name:                    "Batch Store allready stored",
			method:                  http.MethodPost,
			path:                    "/api/shorten/batch",
			body:                    `[{"original_url": "Https://yandex.Ru","correlation_id": "uuid1"}, {"original_url": "Https://yandex.Ru","correlation_id": "uuid2"}]`,
			contentType:             "application/json",
			expectedCode:            http.StatusCreated,
			expectedBody:            "[{\"short_url\":\"http://localhost:8080/" + alias + "\",\"correlation_id\":\"uuid1\"},{\"short_url\":\"http://localhost:8080/" + alias + "\",\"correlation_id\":\"uuid2\"}]\n",
			expectedContentEncoding: "gzip",
		},
		{
			name:                    "Empty Batch Store",
			method:                  http.MethodPost,
			path:                    "/api/shorten/batch",
			body:                    `[]`,
			contentType:             "application/json",
			expectedCode:            http.StatusBadRequest,
			expectedBody:            "{\"error\":\"No items in request\"}\n",
			expectedContentEncoding: "gzip",
		},
		{
			name:                    "Invalid Batch Store",
			method:                  http.MethodPost,
			path:                    "/api/shorten/batch",
			body:                    `[{"original_url": "Https://yandex.Ru"}, {"correlation_id": "uuid2"}]`,
			contentType:             "application/json",
			expectedCode:            http.StatusBadRequest,
			expectedBody:            "{\"error\":\"No valid items in request\"}\n",
			expectedContentEncoding: "gzip",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			//disable resty redirects
			req := resty.New().SetRedirectPolicy(resty.NoRedirectPolicy()).R().SetDoNotParseResponse(true)
			req.Method = tt.method
			req.SetHeader("Content-Encoding", tt.contentEncoding)
			if tt.contentType != "" {
				req.SetHeader("Content-Type", tt.contentType)
			}
			if tt.contentEncoding == "gzip" {
				var buf bytes.Buffer
				gzipWriter := gzip.NewWriter(&buf)

				_, err := gzipWriter.Write([]byte(tt.body))
				assert.NoError(t, err, "Error comressing request body")

				err = gzipWriter.Close()
				assert.NoError(t, err, "Error closing gzipWriter")
				req.Body = &buf
			} else {
				req.Body = tt.body
			}
			if tt.expectedContentEncoding != "" {
				req.SetHeader("Accept-Encoding", tt.expectedContentEncoding)
			}
			req.URL = srv.URL + tt.path

			resp, err := req.Send()
			defer func() {
				_ = resp.RawBody().Close()
			}()
			if !errors.Is(err, resty.ErrAutoRedirectDisabled) {
				assert.NoError(t, err, "error making HTTP request")
			}

			assert.Equal(t, tt.expectedCode, resp.StatusCode(), "Response code didn't match expected")

			// проверяем корректность полученного в заголовке редиректа
			if tt.expectedLocation != "" {
				assert.Equal(t, tt.expectedLocation, string(resp.Header().Get("Location")))
			}

			if tt.expectedContentType != "" {
				assert.Equal(t, tt.expectedContentType, string(resp.Header().Get("Content-Type")))
			}

			if tt.expectedContentEncoding != "" {
				assert.Equal(t, tt.expectedContentEncoding, string(resp.Header().Get("Content-Encoding")))
			}

			if tt.expectedContentEncoding == "gzip" && tt.expectedBody != "" {
				gzipReader, err := gzip.NewReader(resp.RawBody())
				assert.NoError(t, err, "error reading gzipped response")
				defer func() {
					_ = gzipReader.Close()
				}()
				unzippedData, err := io.ReadAll(gzipReader)
				assert.NoError(t, err, "error reading unGzipped data")
				assert.Equal(t, tt.expectedBody, string(unzippedData))
			} else if tt.expectedBody != "" {
				assert.Equal(t, tt.expectedBody, string(resp.Body()))
			}
		})
	}
}

func Test_InternalStats(t *testing.T) {
	shortBaseURL, _ := url.Parse("http://localhost:8080/")
	storageFile := "test_stats_storage.json"

	r, repo, _, err := router.SetupRouter(context.Background(), &config.Config{
		ServerAddress: ":8080",
		ShortBaseURL:  shortBaseURL,
		StoragePath:   storageFile,
		TrustedSubnet: "192.168.1.0/24",
	})
	require.NoError(t, err)
	srv := httptest.NewServer(r)
	t.Cleanup(func() {
		srv.Close()
		_ = repo.Close()
		_ = os.Remove(storageFile)
	})

	// 1. Пользователь №1 создаёт 2 уникальные ссылки (клиент сохраняет куку user_id)
	user1Client := resty.New().SetBaseURL(srv.URL)

	resp1, err := user1Client.R().
		SetHeader("Content-Type", "text/plain").
		SetBody("https://example.com").
		Post("/")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp1.StatusCode())

	resp2, err := user1Client.R().
		SetHeader("Content-Type", "text/plain").
		SetBody("https://example.com1").
		Post("/")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp2.StatusCode())

	// 2. Пользователь №2 (новый клиент без кук) создаёт 1 ссылку
	user2Client := resty.New().SetBaseURL(srv.URL)

	resp3, err := user2Client.R().
		SetHeader("Content-Type", "text/plain").
		SetBody("https://example.com2").
		Post("/")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusCreated, resp3.StatusCode())

	// 3. Проверяем доступ к /api/internal/stats без X-Real-IP -> 403 Forbidden
	adminClient := resty.New().SetBaseURL(srv.URL)

	forbidNoHeader, err := adminClient.R().Get("/api/internal/stats")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, forbidNoHeader.StatusCode())

	// 4. Проверяем доступ с IP вне доверенной подсети -> 403 Forbidden
	forbidWrongIP, err := adminClient.R().
		SetHeader("X-Real-IP", "10.0.0.15").
		Get("/api/internal/stats")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, forbidWrongIP.StatusCode())

	// 5. Проверяем доступ с IP из доверенной подсети -> 200 OK и корректные счётчики
	okResp, err := adminClient.R().
		SetHeader("X-Real-IP", "192.168.1.42").
		Get("/api/internal/stats")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, okResp.StatusCode())

	var stats model.StatsResponse
	err = json.Unmarshal(okResp.Body(), &stats)
	assert.NoError(t, err)
	assert.Equal(t, 3, stats.URLs)
	assert.Equal(t, 2, stats.Users)
}

func Test_InternalStats_EmptySubnet(t *testing.T) {
	shortBaseURL, _ := url.Parse("http://localhost:8080/")
	storageFile := "test_empty_subnet_storage.json"

	r, repo, _, err := router.SetupRouter(context.Background(), &config.Config{
		ServerAddress: ":8080",
		ShortBaseURL:  shortBaseURL,
		StoragePath:   storageFile,
		TrustedSubnet: "",
	})
	require.NoError(t, err)
	srv := httptest.NewServer(r)
	t.Cleanup(func() {
		srv.Close()
		_ = repo.Close()
		_ = os.Remove(storageFile)
	})

	client := resty.New().SetBaseURL(srv.URL)

	// 1. Запрос без заголовка X-Real-IP -> 403 Forbidden
	respNoHeader, err := client.R().Get("/api/internal/stats")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, respNoHeader.StatusCode())

	// 2. Запрос с валидным локальным IP в X-Real-IP -> 403 Forbidden
	respWithHeader, err := client.R().
		SetHeader("X-Real-IP", "127.0.0.1").
		Get("/api/internal/stats")
	assert.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, respWithHeader.StatusCode())
}
