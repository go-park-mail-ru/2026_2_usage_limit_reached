package grpc

import (
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
)

func newCheckAccessResponse(decisions []dto.AccessDecision) *monetizationpb.CheckAccessResponse {
	resp := &monetizationpb.CheckAccessResponse{Decisions: make([]*monetizationpb.AccessDecision, 0, len(decisions))}
	for _, d := range decisions {
		item := &monetizationpb.AccessDecision{PostId: d.PostID.String(), Allowed: d.Allowed}
		if d.Restriction != nil {
			item.Restriction = newAccessRestriction(d.Restriction)
		}
		resp.Decisions = append(resp.Decisions, item)
	}

	return resp
}

func newAccessRestriction(r *dto.AccessRestriction) *monetizationpb.AccessRestriction {
	out := &monetizationpb.AccessRestriction{
		Reason:                    r.Reason,
		RequiredTier:              newTierRef(r.RequiredTier),
		LowestAvailablePriceMinor: r.LowestAvailablePriceMinor,
		Currency:                  r.Currency,
	}
	if r.CurrentTier != nil {
		ref := newTierRef(*r.CurrentTier)
		out.CurrentTier = ref
	}

	return out
}

func newTierRef(t dto.SubscriptionTierReference) *monetizationpb.TierRef {
	return &monetizationpb.TierRef{Id: t.ID.String(), Name: t.Name, Status: t.Status}
}

func newListAccessibleTiersResponse(tierIDs []uuid.UUID) *monetizationpb.ListAccessibleTiersResponse {
	resp := &monetizationpb.ListAccessibleTiersResponse{TierIds: make([]string, 0, len(tierIDs))}
	for _, id := range tierIDs {
		resp.TierIds = append(resp.TierIds, id.String())
	}

	return resp
}

func newValidateTiersResponse(tiers []dto.TierValidation) *monetizationpb.ValidateTiersResponse {
	resp := &monetizationpb.ValidateTiersResponse{Tiers: make([]*monetizationpb.TierValidation, 0, len(tiers))}
	for _, t := range tiers {
		resp.Tiers = append(resp.Tiers, &monetizationpb.TierValidation{
			TierId:          t.TierID.String(),
			BelongsToAuthor: t.BelongsToAuthor,
			Status:          t.Status,
		})
	}

	return resp
}

func newAuthorIncomeResponse(result *dto.AuthorIncome) *monetizationpb.GetAuthorIncomeResponse {
	response := &monetizationpb.GetAuthorIncomeResponse{
		Period:  &monetizationpb.IncomePeriod{From: result.Period.From, To: result.Period.To},
		GroupBy: result.GroupBy, Currency: result.Currency,
		Totals: &monetizationpb.IncomeAmounts{
			SubscriptionsMinor: result.Totals.SubscriptionsMinor, DonationsMinor: result.Totals.DonationsMinor,
		},
		Points: make([]*monetizationpb.IncomePoint, 0, len(result.Points)),
	}
	if result.DonationSources != nil {
		response.DonationSources = &monetizationpb.DonationSources{
			PostsMinor: result.DonationSources.PostsMinor, ProfileMinor: result.DonationSources.ProfileMinor,
		}
	}
	for _, point := range result.Points {
		response.Points = append(response.Points, &monetizationpb.IncomePoint{
			From: point.From, To: point.To,
			SubscriptionsMinor: point.SubscriptionsMinor, DonationsMinor: point.DonationsMinor,
		})
	}
	return response
}

func newPostStatisticsResponse(page *dto.PostStatisticsPage) *monetizationpb.GetPostStatisticsResponse {
	response := &monetizationpb.GetPostStatisticsResponse{
		Items:      make([]*monetizationpb.PostStatistics, 0, len(page.Items)),
		NextCursor: page.NextCursor,
		Currency:   "RUB",
	}
	for _, item := range page.Items {
		response.Items = append(response.Items, &monetizationpb.PostStatistics{
			PostId:              item.PostID.String(),
			DonationsMinor:      item.DonationsMinor,
			NewSubscribersCount: item.NewSubscribersCount,
		})
	}
	return response
}
