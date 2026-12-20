package grpc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	monetizationgrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/grpc"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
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
		{"canceled", context.Canceled, codes.Canceled},
		{"timeout", context.DeadlineExceeded, codes.DeadlineExceeded},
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
