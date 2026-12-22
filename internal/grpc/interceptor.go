package grpcserver

import (
	"context"
	"errors"
	"strings"

	"go.uber.org/zap"

	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/pkg/http/request/payload"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const authMetadataKey = "authorization"

// UnaryAuthInterceptor управляет контейнером payload и сессионным токеном в metadata.
func UnaryAuthInterceptor(tm *auth.TokenManager) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		container := payload.Get()
		defer container.Release()

		ctx = context.WithValue(ctx, payload.PayloadContextKey, container)

		var (
			token   string
			present bool
		)
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			if vals := md.Get(authMetadataKey); len(vals) > 0 {
				token = strings.TrimSpace(vals[0])
				present = true
			}
		}

		userID, newToken, issued, err := tm.ResolveSession(token, present)
		if err != nil {
			if errors.Is(err, auth.ErrEmptyToken) {
				return nil, status.Error(codes.Unauthenticated, "authorization token is empty")
			}
			logger.Log.Error("Ошибка инициализации сессии gRPC", zap.Error(err))
			return nil, status.Error(codes.Internal, "failed to issue user session")
		}

		if issued {
			if err := grpc.SendHeader(ctx, metadata.Pairs(authMetadataKey, newToken)); err != nil {
				logger.Log.Error("Ошибка отправки заголовка авторизации gRPC", zap.Error(err))
				return nil, status.Error(codes.Internal, "failed to send authorization header")
			}
		}

		payload.SetAuthorIDToContext(ctx, userID)
		return handler(ctx, req)
	}
}
