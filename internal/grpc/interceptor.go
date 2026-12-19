package grpcserver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/pkg/http/auth"
	"github.com/ioncode/go_short/pkg/http/request/payload"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const authMetadataKey = "authorization"

// UnaryAuthInterceptor управляет контейнером payload и сессионным токеном в metadata.
func UnaryAuthInterceptor(am *auth.AuthMiddleware) grpc.UnaryServerInterceptor {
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
			userID, err = am.DecodeToken(token)
			if err != nil {
				return nil, status.Error(codes.Unauthenticated, "invalid authorization token")
			}
		} else {
			userID = uuid.New()
			encoded, err := am.EncodeToken(userID)
			if err != nil {
				return nil, status.Error(codes.Internal, "failed to issue user session")
			}
			_ = grpc.SendHeader(ctx, metadata.Pairs(authMetadataKey, encoded))
		}

		payload.SetAuthorIDToContext(ctx, userID)

		return handler(ctx, req)
	}
}
