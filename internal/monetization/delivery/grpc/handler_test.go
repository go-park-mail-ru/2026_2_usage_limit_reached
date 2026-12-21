package grpc_test

import (
	"context"
	"errors"
	"net"
	"testing"

	monetizationgrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/grpc"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type stubMonetization struct {
	monetizationgrpc.MonetizationUsecase
	updateSubscriberNickname func(context.Context, uuid.UUID, string) error
	registerAuthorPost       func(context.Context, uuid.UUID, uuid.UUID) error
	byDonations              func(context.Context, dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error)
	bySubscribers            func(context.Context, dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error)
	byIDs                    func(context.Context, dto.PostStatisticsRequest) ([]dto.PostStatistics, error)
	checkAccess              func(context.Context, *uuid.UUID, []dto.AccessQuery, bool) ([]dto.AccessDecision, error)
	validateTiers            func(context.Context, uuid.UUID, []uuid.UUID) ([]dto.TierValidation, error)
	listAccessibleTiers      func(context.Context, *uuid.UUID) ([]uuid.UUID, error)
}

func (s stubMonetization) CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []dto.AccessQuery, includeRestriction bool) ([]dto.AccessDecision, error) {
	if s.checkAccess != nil {
		return s.checkAccess(ctx, viewerID, queries, includeRestriction)
	}

	return nil, nil
}

func (s stubMonetization) ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]dto.TierValidation, error) {
	if s.validateTiers != nil {
		return s.validateTiers(ctx, authorID, tierIDs)
	}

	return nil, nil
}

func (s stubMonetization) ListAccessibleTiers(ctx context.Context, viewerID *uuid.UUID) ([]uuid.UUID, error) {
	if s.listAccessibleTiers != nil {
		return s.listAccessibleTiers(ctx, viewerID)
	}

	return nil, nil
}

func newTestClient(t *testing.T, monetization monetizationgrpc.MonetizationUsecase) monetizationpb.MonetizationServiceClient {
	t.Helper()

	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	monetizationpb.RegisterMonetizationServiceServer(server, monetizationgrpc.NewHandler(monetization, nil))

	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return monetizationpb.NewMonetizationServiceClient(conn)
}

func TestCheckAccess(t *testing.T) {
	viewerID := uuid.New()
	postID := uuid.New()
	authorID := uuid.New()
	requiredTierID := uuid.New()
	currentTierID := uuid.New()
	price := int64(1200)

	var (
		gotViewerID           *uuid.UUID
		gotQueries            []dto.AccessQuery
		gotIncludeRestriction bool
	)

	client := newTestClient(t, stubMonetization{
		checkAccess: func(_ context.Context, gotViewer *uuid.UUID, queries []dto.AccessQuery, includeRestriction bool) ([]dto.AccessDecision, error) {
			gotViewerID = gotViewer
			gotQueries = queries
			gotIncludeRestriction = includeRestriction
			return []dto.AccessDecision{
				{PostID: postID, Allowed: true},
				{
					PostID: postID,
					Restriction: &dto.AccessRestriction{
						Reason: "upgrade_required",
						RequiredTier: dto.SubscriptionTierReference{
							ID: requiredTierID, Name: "Gold", Status: "open",
						},
						CurrentTier: &dto.SubscriptionTierReference{
							ID: currentTierID, Name: "Silver",
						},
						LowestAvailablePriceMinor: &price,
						Currency:                  "RUB",
					},
				},
			}, nil
		},
	})

	resp, err := client.CheckAccess(context.Background(), &monetizationpb.CheckAccessRequest{
		ViewerId:           stringPointer(viewerID.String()),
		IncludeRestriction: true,
		Queries: []*monetizationpb.AccessQuery{
			{PostId: postID.String(), AuthorId: authorID.String(), RequiredTierId: requiredTierID.String()},
			{PostId: postID.String(), AuthorId: authorID.String(), RequiredTierId: requiredTierID.String()},
			{PostId: "invalid", AuthorId: authorID.String(), RequiredTierId: requiredTierID.String()},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if gotViewerID == nil || *gotViewerID != viewerID {
		t.Fatalf("viewer id = %v, want %s", gotViewerID, viewerID)
	}
	if len(gotQueries) != 1 || gotQueries[0] != (dto.AccessQuery{
		PostID: postID, AuthorID: authorID, RequiredTierID: requiredTierID,
	}) {
		t.Fatalf("queries = %+v", gotQueries)
	}
	if !gotIncludeRestriction {
		t.Fatal("include restriction = false, want true")
	}
	if len(resp.GetDecisions()) != 2 {
		t.Fatalf("decisions count = %d, want 2", len(resp.GetDecisions()))
	}
	if !resp.GetDecisions()[0].GetAllowed() {
		t.Fatal("first decision should be allowed")
	}

	restriction := resp.GetDecisions()[1].GetRestriction()
	if restriction == nil {
		t.Fatal("expected restriction in response")
	}
	if restriction.GetReason() != "upgrade_required" || restriction.GetCurrency() != "RUB" {
		t.Fatalf("restriction = %+v", restriction)
	}
	if restriction.GetRequiredTier().GetId() != requiredTierID.String() ||
		restriction.GetRequiredTier().GetName() != "Gold" ||
		restriction.GetRequiredTier().GetStatus() != "open" {
		t.Fatalf("required tier = %+v", restriction.GetRequiredTier())
	}
	if restriction.GetCurrentTier().GetId() != currentTierID.String() ||
		restriction.GetCurrentTier().GetName() != "Silver" {
		t.Fatalf("current tier = %+v", restriction.GetCurrentTier())
	}
	if restriction.GetLowestAvailablePriceMinor() != price {
		t.Fatalf("lowest price = %d, want %d", restriction.GetLowestAvailablePriceMinor(), price)
	}
}

func TestCheckAccessSkipsUsecaseWhenQueriesAreInvalid(t *testing.T) {
	called := false
	client := newTestClient(t, stubMonetization{
		checkAccess: func(context.Context, *uuid.UUID, []dto.AccessQuery, bool) ([]dto.AccessDecision, error) {
			called = true
			return nil, nil
		},
	})

	resp, err := client.CheckAccess(context.Background(), &monetizationpb.CheckAccessRequest{
		Queries: []*monetizationpb.AccessQuery{{PostId: "invalid"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("usecase called for invalid queries")
	}
	if len(resp.GetDecisions()) != 0 {
		t.Fatalf("decisions = %v, want empty", resp.GetDecisions())
	}
}

func TestCheckAccessInvalidViewerID(t *testing.T) {
	client := newTestClient(t, stubMonetization{})

	_, err := client.CheckAccess(context.Background(), &monetizationpb.CheckAccessRequest{
		ViewerId: stringPointer("invalid"),
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want %v", status.Code(err), codes.InvalidArgument)
	}
}

func TestCheckAccessUsecaseErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: monetizationuc.ErrValidation, code: codes.InvalidArgument},
		{name: "not found", err: monetizationuc.ErrNotFound, code: codes.NotFound},
		{name: "canceled", err: context.Canceled, code: codes.Internal},
		{name: "deadline", err: context.DeadlineExceeded, code: codes.Internal},
		{name: "internal", err: errors.New("database failure"), code: codes.Internal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, stubMonetization{
				checkAccess: func(context.Context, *uuid.UUID, []dto.AccessQuery, bool) ([]dto.AccessDecision, error) {
					return nil, tt.err
				},
			})

			_, err := client.CheckAccess(context.Background(), &monetizationpb.CheckAccessRequest{
				Queries: []*monetizationpb.AccessQuery{{
					PostId: uuid.NewString(), AuthorId: uuid.NewString(), RequiredTierId: uuid.NewString(),
				}},
			})
			if status.Code(err) != tt.code {
				t.Fatalf("code = %v, want %v", status.Code(err), tt.code)
			}
		})
	}
}

func TestValidateTiers(t *testing.T) {
	authorID := uuid.New()
	tierID := uuid.New()
	var gotAuthorID uuid.UUID
	var gotTierIDs []uuid.UUID

	client := newTestClient(t, stubMonetization{
		validateTiers: func(_ context.Context, author uuid.UUID, tiers []uuid.UUID) ([]dto.TierValidation, error) {
			gotAuthorID = author
			gotTierIDs = tiers
			return []dto.TierValidation{
				{TierID: tierID, BelongsToAuthor: true, Status: "open"},
				{TierID: uuid.New(), BelongsToAuthor: false},
			}, nil
		},
	})

	resp, err := client.ValidateTiers(context.Background(), &monetizationpb.ValidateTiersRequest{
		AuthorId: authorID.String(),
		TierIds:  []string{tierID.String(), tierID.String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuthorID != authorID {
		t.Fatalf("author id = %s, want %s", gotAuthorID, authorID)
	}
	if len(gotTierIDs) != 1 || gotTierIDs[0] != tierID {
		t.Fatalf("tier ids = %v, want [%s]", gotTierIDs, tierID)
	}
	if len(resp.GetTiers()) != 2 {
		t.Fatalf("tiers count = %d, want 2", len(resp.GetTiers()))
	}
	if resp.GetTiers()[0].GetTierId() != tierID.String() ||
		!resp.GetTiers()[0].GetBelongsToAuthor() ||
		resp.GetTiers()[0].GetStatus() != "open" {
		t.Fatalf("first tier = %+v", resp.GetTiers()[0])
	}
	if resp.GetTiers()[1].GetBelongsToAuthor() {
		t.Fatalf("second tier should not belong to author: %+v", resp.GetTiers()[1])
	}
}

func TestValidateTiersInvalidIDs(t *testing.T) {
	client := newTestClient(t, stubMonetization{})

	tests := []struct {
		name string
		req  *monetizationpb.ValidateTiersRequest
	}{
		{name: "author", req: &monetizationpb.ValidateTiersRequest{AuthorId: "invalid"}},
		{name: "tier", req: &monetizationpb.ValidateTiersRequest{AuthorId: uuid.NewString(), TierIds: []string{"invalid"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.ValidateTiers(context.Background(), tt.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("code = %v, want %v", status.Code(err), codes.InvalidArgument)
			}
		})
	}
}

func TestListAccessibleTiers(t *testing.T) {
	viewerID := uuid.New()
	tierIDs := []uuid.UUID{uuid.New(), uuid.New()}
	var calls int

	client := newTestClient(t, stubMonetization{
		listAccessibleTiers: func(_ context.Context, gotViewer *uuid.UUID) ([]uuid.UUID, error) {
			calls++
			switch calls {
			case 1:
				if gotViewer != nil {
					t.Errorf("viewer id = %v, want nil", gotViewer)
				}
			case 2:
				if gotViewer == nil || *gotViewer != viewerID {
					t.Errorf("viewer id = %v, want %s", gotViewer, viewerID)
				}
			}
			return tierIDs, nil
		},
	})

	for _, req := range []*monetizationpb.ListAccessibleTiersRequest{
		{},
		{ViewerId: viewerID.String()},
	} {
		resp, err := client.ListAccessibleTiers(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.GetTierIds()) != len(tierIDs) {
			t.Fatalf("tier ids = %v", resp.GetTierIds())
		}
		for i, id := range tierIDs {
			if resp.GetTierIds()[i] != id.String() {
				t.Fatalf("tier_ids[%d] = %q, want %q", i, resp.GetTierIds()[i], id)
			}
		}
	}
}

func TestListAccessibleTiersInvalidViewerID(t *testing.T) {
	client := newTestClient(t, stubMonetization{})

	_, err := client.ListAccessibleTiers(context.Background(), &monetizationpb.ListAccessibleTiersRequest{
		ViewerId: "invalid",
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want %v", status.Code(err), codes.InvalidArgument)
	}
}

func stringPointer(value string) *string {
	return &value
}
