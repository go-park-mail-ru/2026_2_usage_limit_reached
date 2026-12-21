package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	monetizationgrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/grpc"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func postStatisticsRequest() *monetizationpb.GetPostStatisticsRequest {
	return &monetizationpb.GetPostStatisticsRequest{
		AuthorId: uuid.NewString(),
		From:     timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
		To:       timestamppb.New(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)),
	}
}

func TestGetPostStatisticsDispatchAndResponse(t *testing.T) {
	tests := []struct{ sort, method string }{
		{"", "donations"}, {"donations_desc", "donations"}, {"donations_asc", "donations"},
		{"subscribers_desc", "subscribers"}, {"subscribers_asc", "subscribers"},
		{"new", "ids"}, {"old", "ids"},
		{"views_desc", "ids"}, {"views_asc", "ids"}, {"likes_desc", "ids"}, {"likes_asc", "ids"},
	}
	for _, tt := range tests {
		t.Run(tt.sort, func(t *testing.T) {
			req := postStatisticsRequest()
			req.SortBy = tt.sort
			first, second := uuid.New(), uuid.New()
			req.PostIds = []string{first.String(), second.String(), first.String()}
			amount, subscribers, zero := int64(9700), int64(3), int64(0)
			items := []dto.PostStatistics{
				{PostID: first, DonationsMinor: &amount, NewSubscribersCount: &subscribers},
				{PostID: second, NewSubscribersCount: &zero},
			}
			var called string
			var got dto.PostStatisticsRequest
			record := func(method string, params dto.PostStatisticsRequest) {
				called, got = method, params
			}
			uc := stubMonetization{
				byDonations: func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
					record("donations", params)
					return &dto.PostStatisticsPage{Items: items, HasMore: true}, nil
				},
				bySubscribers: func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
					record("subscribers", params)
					return &dto.PostStatisticsPage{Items: items, HasMore: true}, nil
				},
				byIDs: func(_ context.Context, params dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
					record("ids", params)
					return items, nil
				},
			}
			req.After = &monetizationpb.PostStatisticsCursor{PostId: first.String(), Value: 123}
			response, err := newTestClient(t, uc).GetPostStatistics(context.Background(), req)
			require.NoError(t, err)
			require.Equal(t, tt.method, called)
			require.Equal(t, req.AuthorId, got.AuthorID.String())
			require.Equal(t, req.From.AsTime(), got.From)
			require.Equal(t, req.To.AsTime(), got.To)
			require.Equal(t, []uuid.UUID{first, second}, got.PostIDs)
			if tt.sort == "" {
				require.Equal(t, "donations_desc", got.Sort)
			} else {
				require.Equal(t, tt.sort, got.Sort)
			}
			if tt.method == "ids" {
				require.Empty(t, got.After)
			} else {
				require.Equal(t, &dto.PostStatisticsCursor{PostID: first, Value: 123}, got.After)
			}
			require.Len(t, response.Items, 2)
			require.Equal(t, first.String(), response.Items[0].PostId)
			require.Equal(t, second.String(), response.Items[1].PostId)
			require.Equal(t, amount, *response.Items[0].DonationsMinor)
			require.Equal(t, subscribers, *response.Items[0].NewSubscribersCount)
			require.Nil(t, response.Items[1].DonationsMinor)
			require.NotNil(t, response.Items[1].NewSubscribersCount)
			require.Equal(t, zero, *response.Items[1].NewSubscribersCount)
			require.Equal(t, "RUB", response.Currency)
			require.Equal(t, tt.method != "ids", response.HasMore)
		})
	}
}

func TestGetPostStatisticsWithoutIDs(t *testing.T) {
	t.Run("financial sort covers author posts", func(t *testing.T) {
		req := postStatisticsRequest()
		client := newTestClient(t, stubMonetization{byDonations: func(_ context.Context, got dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
			require.Empty(t, got.PostIDs)
			return &dto.PostStatisticsPage{}, nil
		}})
		response, err := client.GetPostStatistics(context.Background(), req)
		require.NoError(t, err)
		require.Empty(t, response.Items)
		require.False(t, response.HasMore)
	})
	t.Run("empty batch does not fall back to all posts", func(t *testing.T) {
		req := postStatisticsRequest()
		req.SortBy = "views_desc"
		response, err := newTestClient(t, stubMonetization{}).GetPostStatistics(context.Background(), req)
		require.NoError(t, err)
		require.Empty(t, response.Items)
		require.False(t, response.HasMore)
	})
}

func TestGetPostStatisticsZeroCursor(t *testing.T) {
	for _, sort := range []string{"donations_asc", "donations_desc", "subscribers_asc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			id := uuid.New()
			req := postStatisticsRequest()
			req.SortBy = sort
			req.After = &monetizationpb.PostStatisticsCursor{PostId: id.String(), Value: 0}
			var after *dto.PostStatisticsCursor
			record := func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
				after = params.After
				return &dto.PostStatisticsPage{}, nil
			}
			client := newTestClient(t, stubMonetization{byDonations: record, bySubscribers: record})
			_, err := client.GetPostStatistics(t.Context(), req)
			require.NoError(t, err)
			require.Equal(t, &dto.PostStatisticsCursor{PostID: id, Value: 0}, after)
		})
	}
}

func TestGetPostStatisticsValidation(t *testing.T) {
	tests := map[string]func(*monetizationpb.GetPostStatisticsRequest){
		"invalid author":    func(r *monetizationpb.GetPostStatisticsRequest) { r.AuthorId = "bad" },
		"zero author":       func(r *monetizationpb.GetPostStatisticsRequest) { r.AuthorId = uuid.Nil.String() },
		"missing from":      func(r *monetizationpb.GetPostStatisticsRequest) { r.From = nil },
		"missing to":        func(r *monetizationpb.GetPostStatisticsRequest) { r.To = nil },
		"invalid timestamp": func(r *monetizationpb.GetPostStatisticsRequest) { r.From.Nanos = -1 },
		"empty interval":    func(r *monetizationpb.GetPostStatisticsRequest) { r.To = r.From },
		"reversed interval": func(r *monetizationpb.GetPostStatisticsRequest) { r.From, r.To = r.To, r.From },
		"invalid post": func(r *monetizationpb.GetPostStatisticsRequest) {
			r.After = &monetizationpb.PostStatisticsCursor{PostId: "bad", Value: 1}
		},
		"zero post": func(r *monetizationpb.GetPostStatisticsRequest) {
			r.After = &monetizationpb.PostStatisticsCursor{PostId: uuid.Nil.String(), Value: 1}
		},
		"negative value": func(r *monetizationpb.GetPostStatisticsRequest) {
			r.After = &monetizationpb.PostStatisticsCursor{PostId: uuid.NewString(), Value: -1}
		},
		"invalid sort": func(r *monetizationpb.GetPostStatisticsRequest) { r.SortBy = "popular" },
	}
	client := newTestClient(t, stubMonetization{})
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			req := postStatisticsRequest()
			mutate(req)
			_, err := client.GetPostStatistics(context.Background(), req)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}

func TestGetPostStatisticsUsecaseErrors(t *testing.T) {
	for _, sort := range []string{"donations_desc", "subscribers_asc", "new"} {
		for _, cause := range []error{monetizationuc.ErrValidation, monetizationuc.ErrNotFound, errors.New("private SQL detail")} {
			t.Run(sort+"/"+cause.Error(), func(t *testing.T) {
				req := postStatisticsRequest()
				req.SortBy, req.PostIds = sort, []string{uuid.NewString()}
				failedPage := func(context.Context, dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) { return nil, cause }
				uc := stubMonetization{
					byDonations: failedPage, bySubscribers: failedPage,
					byIDs: func(context.Context, dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
						return nil, cause
					},
				}
				_, err := newTestClient(t, uc).GetPostStatistics(context.Background(), req)
				code := codes.Internal
				if errors.Is(cause, monetizationuc.ErrValidation) {
					code = codes.InvalidArgument
				} else if errors.Is(cause, monetizationuc.ErrNotFound) {
					code = codes.NotFound
				}
				require.Equal(t, code, status.Code(err))
				require.NotContains(t, status.Convert(err).Message(), "private SQL detail")
			})
		}
	}
}

func (s stubMonetization) GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	if s.byDonations != nil {
		return s.byDonations(ctx, req)
	}
	return &dto.PostStatisticsPage{}, nil
}

func (s stubMonetization) GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	if s.bySubscribers != nil {
		return s.bySubscribers(ctx, req)
	}
	return &dto.PostStatisticsPage{}, nil
}

func (s stubMonetization) GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
	if s.byIDs != nil {
		return s.byIDs(ctx, req)
	}
	return nil, nil
}

func TestGetPostStatisticsSkipsInvalidPostIDs(t *testing.T) {
	for _, sort := range []string{"donations_desc", "subscribers_asc", "likes_desc"} {
		t.Run(sort, func(t *testing.T) {
			first, second := uuid.New(), uuid.New()
			req := postStatisticsRequest()
			req.SortBy = sort
			req.PostIds = []string{"bad", first.String(), uuid.Nil.String(), first.String(), second.String()}
			var got dto.PostStatisticsRequest
			called := 0
			record := func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
				got = params
				called++
				return &dto.PostStatisticsPage{}, nil
			}
			h := monetizationgrpc.NewHandler(stubMonetization{
				byDonations: record, bySubscribers: record,
				byIDs: func(ctx context.Context, params dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
					_, err := record(ctx, params)
					return nil, err
				},
			}, testutils.SetupLogger())
			response, err := h.GetPostStatistics(context.Background(), req)
			require.NoError(t, err)
			require.Empty(t, response.Items)
			require.Equal(t, 1, called)
			require.Equal(t, []uuid.UUID{first, second}, got.PostIDs)
		})
	}
}

func TestGetPostStatisticsEmptyBatchSkipsUsecase(t *testing.T) {
	h := monetizationgrpc.NewHandler(stubMonetization{byIDs: func(context.Context, dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
		t.Fatal("empty batch reached usecase")
		return nil, nil
	}}, testutils.SetupLogger())
	for _, ids := range [][]string{nil, {"bad", uuid.Nil.String()}} {
		req := postStatisticsRequest()
		req.SortBy, req.PostIds = "views_desc", ids
		response, err := h.GetPostStatistics(context.Background(), req)
		require.NoError(t, err)
		require.Empty(t, response.Items)
		require.False(t, response.HasMore)
	}
	_, err := h.GetPostStatistics(context.Background(), nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func (s stubMonetization) RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error {
	return s.registerAuthorPost(ctx, authorID, postID)
}

func TestRegisterAuthorPost(t *testing.T) {
	authorID, postID := uuid.New(), uuid.New()
	client := newTestClient(t, stubMonetization{
		registerAuthorPost: func(_ context.Context, author, post uuid.UUID) error {
			if author != authorID || post != postID {
				return errors.New("unexpected author or post")
			}
			return nil
		},
	})
	_, err := client.RegisterAuthorPost(t.Context(), &monetizationpb.RegisterAuthorPostRequest{
		AuthorId: authorID.String(), PostId: postID.String(),
	})
	require.NoError(t, err)
	for _, req := range []*monetizationpb.RegisterAuthorPostRequest{
		{AuthorId: "bad", PostId: postID.String()},
		{AuthorId: authorID.String(), PostId: uuid.Nil.String()},
	} {
		_, err := client.RegisterAuthorPost(t.Context(), req)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
}

func (s stubMonetization) UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error {
	return s.updateSubscriberNickname(ctx, userID, nickname)
}

func TestUpdateSubscriberNickname(t *testing.T) {
	id := uuid.New()
	client := newTestClient(t, stubMonetization{
		updateSubscriberNickname: func(_ context.Context, userID uuid.UUID, nickname string) error {
			if userID != id || nickname != "Марта" {
				return errors.New("unexpected subscriber profile")
			}
			return nil
		},
	})
	_, err := client.UpdateSubscriberNickname(t.Context(), &monetizationpb.UpdateSubscriberNicknameRequest{UserId: id.String(), Nickname: "Марта"})
	require.NoError(t, err)
	for _, req := range []*monetizationpb.UpdateSubscriberNicknameRequest{
		{UserId: uuid.Nil.String(), Nickname: "Марта"}, {UserId: "bad", Nickname: "Марта"}, {UserId: id.String()},
	} {
		_, err := client.UpdateSubscriberNickname(t.Context(), req)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
}
