package grpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	identityuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/authn"
	identitypb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/identity/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type IdentityUsecase interface {
	GetUsers(ctx context.Context, ids []uuid.UUID) ([]*dto.UserInfo, error)
	GetUserByUsername(ctx context.Context, username string) (*dto.UserInfo, error)
	VerifyToken(ctx context.Context, token string) (*authn.User, error)
}

type Handler struct {
	identitypb.UnimplementedIdentityServiceServer

	identity IdentityUsecase
	logger   *slog.Logger
}

func NewHandler(identity IdentityUsecase, logger *slog.Logger) *Handler {
	return &Handler{identity: identity, logger: logger}
}

func (h *Handler) GetUsers(ctx context.Context, req *identitypb.GetUsersRequest) (*identitypb.GetUsersResponse, error) {
	ids := h.parseIDs(ctx, req.GetIds()) // если отфильтрованы все id, то h.identity.GetUsers вернет пустой слайс

	users, err := h.identity.GetUsers(ctx, ids)
	if err != nil {
		return nil, h.toStatus(ctx, "get users", err)
	}

	return newGetUsersResponse(users), nil
}

func (h *Handler) GetUserByUsername(ctx context.Context, req *identitypb.GetUserByUsernameRequest) (*identitypb.UserInfo, error) {
	if req.GetUsername() == "" || strings.ContainsRune(req.GetUsername(), '\x00') {
		return nil, status.Error(codes.InvalidArgument, "username is required")
	}

	user, err := h.identity.GetUserByUsername(ctx, req.GetUsername())
	if err != nil {
		if errors.Is(err, identityuc.ErrUserNotFound) {
			return nil, status.Error(codes.NotFound, "user not found")
		}

		return nil, h.toStatus(ctx, "get user by username", err)
	}

	if user == nil {
		return nil, status.Error(codes.NotFound, "user not found")
	}

	return newUserInfo(user), nil
}

func (h *Handler) VerifyToken(ctx context.Context, req *identitypb.VerifyTokenRequest) (*identitypb.VerifyTokenResponse, error) {
	if req.GetToken() == "" {
		return nil, status.Error(codes.InvalidArgument, "token is required")
	}

	user, err := h.identity.VerifyToken(ctx, req.GetToken())
	if err != nil {
		if errors.Is(err, identityuc.ErrInvalidToken) {
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		}
		return nil, h.toStatus(ctx, "verify token", err)
	}
	if user == nil || user.ID == uuid.Nil {
		return nil, status.Error(codes.Unauthenticated, "invalid token")
	}

	return &identitypb.VerifyTokenResponse{
		UserId: user.ID.String(),
		Role:   user.Role,
	}, nil
}

func (h *Handler) toStatus(ctx context.Context, action string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		h.logError(ctx, action, err)
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		h.logError(ctx, action, err)
		return status.Error(codes.Canceled, "request canceled")
	default:
		h.logError(ctx, action, err)
		return status.Error(codes.Internal, "internal error")
	}
}

func (h *Handler) logError(ctx context.Context, action string, err error) {
	if h.logger == nil {
		return
	}

	h.logger.ErrorContext(ctx, "identity grpc error",
		slog.String("handler", action),
		slog.String("error", err.Error()),
	)
}

func (h *Handler) parseIDs(ctx context.Context, raw []string) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, value := range raw {
		id, err := uuid.Parse(value)
		if err != nil {
			h.logError(ctx, "identity grpc: invalid user id", fmt.Errorf("invalid user id: %s", value))
			continue
		}

		ids = append(ids, id)
	}

	return ids
}
