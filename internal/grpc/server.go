package grpcserver

import (
	"context"
	"errors"
	"net/url"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/internal/logger"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/go_short/internal/service"
	"github.com/ioncode/go_short/pkg/auth"
	"github.com/ioncode/go_short/proto"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

// ShortenerService определяет интерфейс бизнес-логики для gRPC-фасада.
type ShortenerService interface {
	Short(ctx context.Context, url model.URL, user model.User) (model.ShortURL, error)
	Get(ctx context.Context, alias model.ShortURL, userID uuid.UUID) (model.Site, error)
	GetByUser(ctx context.Context, userID uuid.UUID) ([]model.UserSitesResponseItem, error)
}

// ShortenerServer реализует gRPC-контракт proto.ShortenerServiceServer.
type ShortenerServer struct {
	proto.UnimplementedShortenerServiceServer
	svc     ShortenerService
	baseURL *url.URL
}

// NewShortenerServer создаёт экземпляр gRPC-сервера поверх сервисного слоя.
func NewShortenerServer(svc ShortenerService, baseURL *url.URL) *ShortenerServer {
	return &ShortenerServer{
		svc:     svc,
		baseURL: baseURL,
	}
}

func (s *ShortenerServer) ShortenURL(ctx context.Context, req *proto.URLShortenRequest) (*proto.URLShortenResponse, error) {
	if req.GetUrl() == "" {
		return nil, status.Error(codes.InvalidArgument, "url is required")
	}

	uid, err := auth.UserIDFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "unauthorized")
	}

	alias, err := s.svc.Short(ctx, model.URL(req.GetUrl()), model.User{ID: uid})
	if err != nil && !errors.Is(err, service.ErrURLAlreadyExists) {
		logger.Log.Error("gRPC ShortenURL: ошибка сокращения ссылки", zap.Error(err))
		return nil, status.Error(codes.Internal, "internal server error")
	}

	u := *s.baseURL
	u.Path = string(alias)

	return proto.URLShortenResponse_builder{
		Result: new(u.String()),
	}.Build(), nil
}

func (s *ShortenerServer) ExpandURL(ctx context.Context, req *proto.URLExpandRequest) (*proto.URLExpandResponse, error) {
	if req.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}

	uid, err := auth.UserIDFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "unauthorized")
	}

	site, err := s.svc.Get(ctx, model.ShortURL(req.GetId()), uid)
	if err != nil {
		if errors.Is(err, service.ErrURLNotFound) {
			return nil, status.Error(codes.NotFound, "url not found")
		}
		logger.Log.Error("gRPC ExpandURL: ошибка получения ссылки", zap.String("id", req.GetId()), zap.Error(err))
		return nil, status.Error(codes.Internal, "internal server error")
	}

	if site.DeletedFlag {
		return nil, status.Error(codes.FailedPrecondition, "url deleted")
	}

	return proto.URLExpandResponse_builder{
		Result: new(string(site.URL)),
	}.Build(), nil
}

func (s *ShortenerServer) ListUserURLs(ctx context.Context, _ *emptypb.Empty) (*proto.UserURLsResponse, error) {
	uid, err := auth.UserIDFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "unauthorized")
	}

	items, err := s.svc.GetByUser(ctx, uid)
	if err != nil {
		logger.Log.Error("gRPC ListUserURLs: ошибка получения списка ссылок", zap.Stringer("user_id", uid), zap.Error(err))
		return nil, status.Error(codes.Internal, "internal server error")
	}

	list := make([]*proto.URLData, 0, len(items))
	u := *s.baseURL
	for _, it := range items {
		u.Path = string(it.Alias)
		list = append(list, proto.URLData_builder{
			ShortUrl:    new(u.String()),
			OriginalUrl: new(string(it.URL)),
		}.Build())
	}

	return proto.UserURLsResponse_builder{
		Url: list,
	}.Build(), nil
}
