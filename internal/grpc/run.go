package grpcserver

import (
	"crypto/tls"
	"net/url"

	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/pkg/http/auth"
	"github.com/ioncode/go_short/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// NewServer собирает сконфигурированный gRPC-сервер с перехватчиком авторизации
// и опциональным шифрованием TLS.
func NewServer(
	svc *service.Shortner,
	baseURL *url.URL,
	authMW *auth.AuthMiddleware,
	tlsCfg *tls.Config,
) *grpc.Server {
	opts := []grpc.ServerOption{
		grpc.UnaryInterceptor(UnaryAuthInterceptor(authMW)),
	}
	if tlsCfg != nil {
		opts = append(opts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}

	srv := grpc.NewServer(opts...)
	proto.RegisterShortenerServiceServer(srv, NewShortenerServer(svc, baseURL))

	return srv
}
