package grpcserver

import (
	"context"
	"crypto/tls"
	"net"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/gorilla/securecookie"
	"github.com/ioncode/go_short/internal/repository"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/internal/tlsutil"
	"github.com/ioncode/go_short/pkg"
	"github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

// startTestGRPCServer запускает изолированный gRPC-сервер на свободном локальном порту.
func startTestGRPCServer(t *testing.T, enableTLS bool) (string, *tls.Config) {
	t.Helper()

	storageFile := filepath.Join(t.TempDir(), "grpc_test_storage.json")
	repo := repository.NewMapRepository(storageFile)
	svc := service.NewShortner(repo)

	hashKey := securecookie.GenerateRandomKey(64)
	sc := securecookie.New(hashKey, nil)
	sc.SetSerializer(pkg.UUIDCodec{})
	tm := auth.NewTokenManager(sc)

	baseURL, err := url.Parse("http://localhost:8080/")
	require.NoError(t, err)

	var tlsCfg *tls.Config
	if enableTLS {
		tlsCfg, err = tlsutil.NewSelfSignedConfig("127.0.0.1:0", "localhost")
		require.NoError(t, err)
	}

	srv := NewServer(svc, baseURL, tm, tlsCfg)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	go func() {
		_ = srv.Serve(lis)
	}()

	t.Cleanup(func() {
		srv.Stop()
		_ = repo.Close()
	})

	return lis.Addr().String(), tlsCfg
}

func TestGRPCServer_FullFlow(t *testing.T) {
	addr, _ := startTestGRPCServer(t, false)

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	client := proto.NewShortenerServiceClient(conn)
	ctx := context.Background()

	// 1. Первый запрос без токена: сервер должен сократить URL и вернуть токен в metadata
	var respHeader metadata.MD
	shortenResp, err := client.ShortenURL(
		ctx,
		proto.URLShortenRequest_builder{
			Url: new("https://yandex.ru"),
		}.Build(),
		grpc.Header(&respHeader),
	)
	require.NoError(t, err)
	assert.Contains(t, shortenResp.GetResult(), "http://localhost:8080/")

	tokens := respHeader.Get(authMetadataKey)
	require.NotEmpty(t, tokens, "сервер должен выдать токен сессии в metadata")
	userToken := tokens[0]

	// Извлекаем короткий ID (алиас) из полученного URL
	parsedShort, err := url.Parse(shortenResp.GetResult())
	require.NoError(t, err)
	alias := parsedShort.Path[1:]

	// 2. Разворачивание ссылки по ID через ExpandURL
	expandResp, err := client.ExpandURL(ctx, proto.URLExpandRequest_builder{
		Id: new(alias),
	}.Build())
	require.NoError(t, err)
	assert.Equal(t, "https://yandex.ru", expandResp.GetResult())

	// 3. Проверка ListUserURLs с переданным токеном авторизации
	authCtx := metadata.AppendToOutgoingContext(ctx, authMetadataKey, userToken)
	listResp, err := client.ListUserURLs(authCtx, &emptypb.Empty{})
	require.NoError(t, err)
	require.Len(t, listResp.GetUrl(), 1)
	assert.Equal(t, shortenResp.GetResult(), listResp.GetUrl()[0].GetShortUrl())
	assert.Equal(t, "https://yandex.ru", listResp.GetUrl()[0].GetOriginalUrl())

	// 4. Проверка изоляции пользователей: запрос без токена вернёт пустой список нового пользователя
	emptyListResp, err := client.ListUserURLs(ctx, &emptypb.Empty{})
	require.NoError(t, err)
	assert.Empty(t, emptyListResp.GetUrl())
}

func TestGRPCServer_ErrorsAndTLS(t *testing.T) {
	addr, _ := startTestGRPCServer(t, true)

	// Клиент с TLS (разрешаем самоподписанный сертификат в тесте)
	creds := credentials.NewTLS(&tls.Config{InsecureSkipVerify: true})
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(creds))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	client := proto.NewShortenerServiceClient(conn)
	ctx := context.Background()

	t.Run("Пустой URL возвращает InvalidArgument", func(t *testing.T) {
		_, err := client.ShortenURL(ctx, proto.URLShortenRequest_builder{
			Url: new(""),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("Несуществующий ID возвращает NotFound", func(t *testing.T) {
		_, err := client.ExpandURL(ctx, proto.URLExpandRequest_builder{
			Id: new("nonexistent"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("Пустой токен в metadata возвращает Unauthenticated", func(t *testing.T) {
		emptyCtx := metadata.AppendToOutgoingContext(ctx, authMetadataKey, "")
		_, err := client.ListUserURLs(emptyCtx, &emptypb.Empty{})
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("Битый токен в metadata перевыпускает новую сессию", func(t *testing.T) {
		var respHeader metadata.MD
		corruptedCtx := metadata.AppendToOutgoingContext(ctx, authMetadataKey, "corrupted-token")
		resp, err := client.ListUserURLs(corruptedCtx, &emptypb.Empty{}, grpc.Header(&respHeader))
		require.NoError(t, err)
		assert.Empty(t, resp.GetUrl())

		newTokens := respHeader.Get(authMetadataKey)
		require.NotEmpty(t, newTokens)
		assert.NotEqual(t, "corrupted-token", newTokens[0])
	})
}
