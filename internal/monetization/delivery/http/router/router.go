package router

import (
	"net/http"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/gorilla/mux"
)

type DonationHandler interface {
	SendDonation(w http.ResponseWriter, r *http.Request)
	GetMySentDonations(w http.ResponseWriter, r *http.Request)
	GetMyReceivedDonations(w http.ResponseWriter, r *http.Request)
}

type SubscriptionHandler interface {
	GetMySubscriptionTiers(w http.ResponseWriter, r *http.Request)
	CreateSubscriptionTier(w http.ResponseWriter, r *http.Request)
	UpdateSubscriptionTier(w http.ResponseWriter, r *http.Request)
	GetSubscriptionOptions(w http.ResponseWriter, r *http.Request)
	CreateSubscription(w http.ResponseWriter, r *http.Request)
}

type Router struct {
	Donation     DonationHandler
	Subscription SubscriptionHandler
}

func RegisterRoutes(public *mux.Router, private *mux.Router, deps Router, requestTimeout time.Duration) {
	register(private, "/authors/{author_id}/donations", requestTimeout, deps.Donation.SendDonation, http.MethodPost, http.MethodOptions)
	register(private, "/profile/me/donations/sent", requestTimeout, deps.Donation.GetMySentDonations, http.MethodGet, http.MethodOptions)
	register(private, "/profile/me/donations/received", requestTimeout, deps.Donation.GetMyReceivedDonations, http.MethodGet, http.MethodOptions)

	if deps.Subscription == nil {
		return
	}

	register(public, "/authors/{author_id}/subscription-options", requestTimeout, deps.Subscription.GetSubscriptionOptions, http.MethodGet, http.MethodOptions)
	register(private, "/profile/me/tiers", requestTimeout, deps.Subscription.GetMySubscriptionTiers, http.MethodGet, http.MethodOptions)
	register(private, "/profile/me/tiers", requestTimeout, deps.Subscription.CreateSubscriptionTier, http.MethodPost, http.MethodOptions)
	register(private, "/profile/me/tiers/{id}", requestTimeout, deps.Subscription.UpdateSubscriptionTier, http.MethodPatch, http.MethodOptions)
	register(private, "/authors/{author_id}/subscriptions", requestTimeout, deps.Subscription.CreateSubscription, http.MethodPost, http.MethodOptions)
}

func register(router *mux.Router, path string, timeout time.Duration, handler http.HandlerFunc, methods ...string) {
	router.Handle(path, middleware.WithContextTimeout(timeout, handler)).Methods(methods...)
}
