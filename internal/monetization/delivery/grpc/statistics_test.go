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

func (s stubMonetization) GetAuthorIncome(ctx context.Context, req dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
	if s.authorIncome != nil {
		return s.authorIncome(ctx, req)
	}
	return nil, nil
}

func incomeRPCRequest() *monetizationpb.GetAuthorIncomeRequest {
	return &monetizationpb.GetAuthorIncomeRequest{
		AuthorId: uuid.NewString(), Timezone: "Europe/Moscow",
		AuthorCreatedAt: timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
		From:            timestamppb.New(time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)),
		To:              timestamppb.New(time.Date(2026, 12, 2, 21, 0, 0, 0, time.UTC)),
	}
}

func TestGetAuthorIncomeRPC(t *testing.T) {
	req := incomeRPCRequest()
	zero, amount := int64(0), int64(9700)
	client := newTestClient(t, stubMonetization{authorIncome: func(_ context.Context, got dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
		require.Equal(t, req.AuthorId, got.AuthorID.String())
		require.Equal(t, req.AuthorCreatedAt.AsTime(), got.AuthorCreatedAt)
		require.Equal(t, req.From.AsTime(), got.From)
		require.Equal(t, req.To.AsTime(), got.To)
		require.Equal(t, req.Timezone, got.Timezone)
		return &dto.AuthorIncome{
			Period: dto.IncomePeriod{From: "2026-12-01", To: "2026-12-02"}, GroupBy: "day", Currency: "RUB",
			Totals:          dto.IncomeAmounts{SubscriptionsMinor: &zero, DonationsMinor: &amount},
			DonationSources: &dto.DonationSources{PostsMinor: 4700, ProfileMinor: 5000},
			Points: []dto.IncomePoint{
				{From: "2026-12-01", To: "2026-12-01"},
				{From: "2026-12-02", To: "2026-12-02", IncomeAmounts: dto.IncomeAmounts{SubscriptionsMinor: &zero, DonationsMinor: &amount}},
			},
		}, nil
	}})
	response, err := client.GetAuthorIncome(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, "2026-12-01", response.Period.From)
	require.Equal(t, "day", response.GroupBy)
	require.Equal(t, "RUB", response.Currency)
	require.EqualValues(t, 4700, response.DonationSources.PostsMinor)
	require.EqualValues(t, 5000, response.DonationSources.ProfileMinor)
	require.Equal(t, amount, response.DonationSources.PostsMinor+response.DonationSources.ProfileMinor)
	require.Len(t, response.Points, 2)
	require.Nil(t, response.Points[0].SubscriptionsMinor)
	require.Nil(t, response.Points[0].DonationsMinor)
	require.NotNil(t, response.Points[1].SubscriptionsMinor)
	require.EqualValues(t, 0, *response.Points[1].SubscriptionsMinor)
	require.Equal(t, amount, *response.Totals.DonationsMinor)
}

func TestGetAuthorIncomeRPCInvalidRequest(t *testing.T) {
	tests := map[string]func(*monetizationpb.GetAuthorIncomeRequest){
		"invalid author":        func(r *monetizationpb.GetAuthorIncomeRequest) { r.AuthorId = "invalid" },
		"zero author":           func(r *monetizationpb.GetAuthorIncomeRequest) { r.AuthorId = uuid.Nil.String() },
		"missing creation date": func(r *monetizationpb.GetAuthorIncomeRequest) { r.AuthorCreatedAt = nil },
		"invalid creation date": func(r *monetizationpb.GetAuthorIncomeRequest) { r.AuthorCreatedAt = &timestamppb.Timestamp{Nanos: -1} },
		"missing from":          func(r *monetizationpb.GetAuthorIncomeRequest) { r.From = nil },
		"missing to":            func(r *monetizationpb.GetAuthorIncomeRequest) { r.To = nil },
		"invalid timestamp":     func(r *monetizationpb.GetAuthorIncomeRequest) { r.To = &timestamppb.Timestamp{Nanos: -1} },
	}
	client := newTestClient(t, stubMonetization{authorIncome: func(context.Context, dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
		t.Error("invalid request reached usecase")
		return nil, nil
	}})
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			req := incomeRPCRequest()
			mutate(req)
			_, err := client.GetAuthorIncome(context.Background(), req)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
	_, err := monetizationgrpc.NewHandler(stubMonetization{}, nil).GetAuthorIncome(context.Background(), nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestGetAuthorIncomeRPCErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{"validation", monetizationuc.ErrValidation, codes.InvalidArgument},
		{"missing author", monetizationuc.ErrNotFound, codes.NotFound},
		{"canceled", context.Canceled, codes.Internal},
		{"timeout", context.DeadlineExceeded, codes.Internal},
		{"database", errors.New("private database detail"), codes.Internal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, stubMonetization{authorIncome: func(context.Context, dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
				return nil, tt.err
			}})
			_, err := client.GetAuthorIncome(context.Background(), incomeRPCRequest())
			require.Equal(t, tt.code, status.Code(err))
			require.NotContains(t, status.Convert(err).Message(), "private database detail")
		})
	}
}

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
			next := "next-page"
			record := func(method string, params dto.PostStatisticsRequest) {
				called, got = method, params
			}
			uc := stubMonetization{
				byDonations: func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
					record("donations", params)
					return &dto.PostStatisticsPage{Items: items, NextCursor: &next}, nil
				},
				bySubscribers: func(_ context.Context, params dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
					record("subscribers", params)
					return &dto.PostStatisticsPage{Items: items, NextCursor: &next}, nil
				},
				byIDs: func(_ context.Context, params dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
					record("ids", params)
					return items, nil
				},
			}
			cursor := "previous-page"
			req.Cursor = &cursor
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
				require.Empty(t, got.Cursor)
			} else {
				require.Equal(t, req.GetCursor(), got.Cursor)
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
			if tt.method == "ids" {
				require.Nil(t, response.NextCursor)
			} else {
				require.Equal(t, next, *response.NextCursor)
			}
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
		require.Nil(t, response.NextCursor)
	})
	t.Run("empty batch does not fall back to all posts", func(t *testing.T) {
		req := postStatisticsRequest()
		req.SortBy = "views_desc"
		response, err := newTestClient(t, stubMonetization{}).GetPostStatistics(context.Background(), req)
		require.NoError(t, err)
		require.Empty(t, response.Items)
		require.Nil(t, response.NextCursor)
	})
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
		"invalid sort":      func(r *monetizationpb.GetPostStatisticsRequest) { r.SortBy = "popular" },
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
		require.Nil(t, response.NextCursor)
	}
	_, err := h.GetPostStatistics(context.Background(), nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
