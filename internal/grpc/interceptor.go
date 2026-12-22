package grpcserver

import (
	"context"
	"strings"

	"github.com/google/uuid"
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

		var token string
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			if vals := md.Get(authMetadataKey); len(vals) > 0 {
				token = strings.TrimSpace(vals[0])
			}
		}

		var userID uuid.UUID
		if token != "" {
			var err error
			userID, err = tm.DecodeToken(token)
			if err != nil {
				return nil, status.Error(codes.Unauthenticated, "invalid authorization token")
			}
		} else {
			userID = uuid.New()
			encoded, err := tm.EncodeToken(userID)
			if err != nil {
				logger.Log.Error("Ошибка кодирования токена сессии", zap.Error(err))
				return nil, status.Error(codes.Internal, "failed to issue user session")
			}
			if err := grpc.SendHeader(ctx, metadata.Pairs(authMetadataKey, encoded)); err != nil {
				logger.Log.Error("Ошибка отправки заголовка авторизации gRPC", zap.Error(err))
				return nil, status.Error(codes.Internal, "failed to send authorization header")
			}
		}

		payload.SetAuthorIDToContext(ctx, userID)

		return handler(ctx, req)
	}
}
