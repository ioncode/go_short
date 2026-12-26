package grpcserver

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/securecookie"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/go_short/internal/repository"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/internal/tlsutil"
	"github.com/ioncode/go_short/pkg"
	"github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/pkg/payload"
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
	svc := service.NewShortner(repo, nil)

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

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(lis)
	}()

	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()

		if serveErr := <-serveErrCh; serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
			t.Errorf("неожиданная ошибка работы gRPC-сервера: %v", serveErr)
		}

		require.NoError(t, repo.Close())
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

type mockShortenerService struct {
	shortFn     func(ctx context.Context, url model.URL, user model.User) (model.ShortURL, error)
	getFn       func(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error)
	getByUserFn func(ctx context.Context, userID uuid.UUID) ([]model.UserSitesResponseItem, error)
}

func (m *mockShortenerService) Short(ctx context.Context, u model.URL, user model.User) (model.ShortURL, error) {
	return m.shortFn(ctx, u, user)
}

func (m *mockShortenerService) Get(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error) {
	return m.getFn(ctx, alias, userID)
}

func (m *mockShortenerService) GetByUser(ctx context.Context, userID uuid.UUID) ([]model.UserSitesResponseItem, error) {
	return m.getByUserFn(ctx, userID)
}

// contextWithUserID создаёт контекст с записанным в payload идентификатором пользователя.
func contextWithUserID(id uuid.UUID) context.Context {
	container := payload.Get()
	ctx := context.WithValue(context.Background(), payload.PayloadContextKey, container)
	payload.SetAuthorID(ctx, id)
	return ctx
}

func TestShortenerServer_Unit(t *testing.T) {
	baseURL, err := url.Parse("http://localhost:8080/")
	require.NoError(t, err)

	testUserID := uuid.New()
	authCtx := contextWithUserID(testUserID)

	t.Run("ShortenURL: отсутствие userID в контексте возвращает Unauthenticated", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{}, baseURL)

		_, err := srv.ShortenURL(context.Background(), proto.URLShortenRequest_builder{
			Url: new("https://example.com"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("ShortenURL: сбой сервисного слоя возвращает Internal", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			shortFn: func(ctx context.Context, u model.URL, user model.User) (model.ShortURL, error) {
				return "", errors.New("db write failed")
			},
		}, baseURL)

		_, err := srv.ShortenURL(authCtx, proto.URLShortenRequest_builder{
			Url: new("https://example.com"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.Internal, status.Code(err))
	})

	t.Run("ShortenURL: ErrSiteExists возвращает результат без ошибки", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			shortFn: func(ctx context.Context, u model.URL, user model.User) (model.ShortURL, error) {
				assert.Equal(t, testUserID, user.ID)
				return "abc12345", service.ErrURLAlreadyExists
			},
		}, baseURL)

		resp, err := srv.ShortenURL(authCtx, proto.URLShortenRequest_builder{
			Url: new("https://example.com"),
		}.Build())
		require.NoError(t, err)
		assert.Equal(t, "http://localhost:8080/abc12345", resp.GetResult())
	})

	t.Run("ExpandURL: пустой ID возвращает InvalidArgument", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{}, baseURL)

		_, err := srv.ExpandURL(authCtx, proto.URLExpandRequest_builder{
			Id: new(""),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("ExpandURL: удалённая ссылка (DeletedFlag) возвращает FailedPrecondition", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			getFn: func(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error) {
				assert.Equal(t, model.ShortURL("del123"), alias)
				return model.Site{
					URL:         "https://example.com",
					DeletedFlag: true,
				}, nil
			},
		}, baseURL)

		_, err := srv.ExpandURL(authCtx, proto.URLExpandRequest_builder{
			Id: new("del123"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	})

	t.Run("ListUserURLs: отсутствие userID в контексте возвращает Unauthenticated", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{}, baseURL)

		_, err := srv.ListUserURLs(context.Background(), &emptypb.Empty{})
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("ListUserURLs: сбой GetByUser возвращает Internal", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			getByUserFn: func(ctx context.Context, userID uuid.UUID) ([]model.UserSitesResponseItem, error) {
				return nil, errors.New("db query failed")
			},
		}, baseURL)

		_, err := srv.ListUserURLs(authCtx, &emptypb.Empty{})
		require.Error(t, err)
		assert.Equal(t, codes.Internal, status.Code(err))
	})

	t.Run("ExpandURL: отсутствие userID в контексте возвращает Unauthenticated", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{}, baseURL)

		_, err := srv.ExpandURL(context.Background(), proto.URLExpandRequest_builder{
			Id: new("abc12345"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("ExpandURL: ненайденная ссылка (ErrURLNotFound) возвращает NotFound", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			getFn: func(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error) {
				assert.Equal(t, model.ShortURL("missing1"), alias)
				assert.Equal(t, testUserID, userID)
				return model.Site{}, service.ErrURLNotFound
			},
		}, baseURL)

		_, err := srv.ExpandURL(authCtx, proto.URLExpandRequest_builder{
			Id: new("missing1"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
		assert.Equal(t, "url not found", status.Convert(err).Message())
	})

	t.Run("ExpandURL: сбой хранилища возвращает Internal без утечки деталей", func(t *testing.T) {
		srv := NewShortenerServer(&mockShortenerService{
			getFn: func(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error) {
				return model.Site{}, errors.New("pq: connection refused")
			},
		}, baseURL)

		_, err := srv.ExpandURL(authCtx, proto.URLExpandRequest_builder{
			Id: new("any12345"),
		}.Build())
		require.Error(t, err)
		assert.Equal(t, codes.Internal, status.Code(err))
		assert.Equal(t, "internal server error", status.Convert(err).Message())
	})

}
