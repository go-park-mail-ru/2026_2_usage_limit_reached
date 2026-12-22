package router

import (
	"net/http"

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

type PaymentHandler interface {
	GetPayment(w http.ResponseWriter, r *http.Request)
}

type PayoutHandler interface {
	GetAuthorBalance(w http.ResponseWriter, r *http.Request)
	CreateAuthorPayout(w http.ResponseWriter, r *http.Request)
	GetPayoutSettings(w http.ResponseWriter, r *http.Request)
	BindPayoutMethod(w http.ResponseWriter, r *http.Request)
	RevokePayoutMethod(w http.ResponseWriter, r *http.Request)
	GetAuthorPayouts(w http.ResponseWriter, r *http.Request)
}

type StatisticsHandler interface {
	GetAuthorIncome(w http.ResponseWriter, r *http.Request)
	GetAuthorSubscribersStatistics(w http.ResponseWriter, r *http.Request)
	GetActiveSubscribers(w http.ResponseWriter, r *http.Request)
}

type Router struct {
	Statistics   StatisticsHandler
	Payout       PayoutHandler
	Payment      PaymentHandler
	Donation     DonationHandler
	Subscription SubscriptionHandler
}

func RegisterRoutes(public *mux.Router, private *mux.Router, deps Router) {
	private.HandleFunc("/profile/me/balance", deps.Payout.GetAuthorBalance).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/payouts", deps.Payout.CreateAuthorPayout).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/profile/me/payout-settings", deps.Payout.GetPayoutSettings).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/payout-method", deps.Payout.BindPayoutMethod).Methods(http.MethodPut, http.MethodOptions)
	private.HandleFunc("/profile/me/payout-method", deps.Payout.RevokePayoutMethod).Methods(http.MethodDelete, http.MethodOptions)
	private.HandleFunc("/profile/me/payouts", deps.Payout.GetAuthorPayouts).Methods(http.MethodGet, http.MethodOptions)

	private.HandleFunc("/payments/{payment_order_id}", deps.Payment.GetPayment).Methods(http.MethodGet, http.MethodOptions)

	private.HandleFunc("/authors/{author_id}/donations", deps.Donation.SendDonation).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/profile/me/donations/sent", deps.Donation.GetMySentDonations).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/donations/received", deps.Donation.GetMyReceivedDonations).Methods(http.MethodGet, http.MethodOptions)

	public.HandleFunc("/authors/{author_id}/subscription-options", deps.Subscription.GetSubscriptionOptions).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/tiers", deps.Subscription.GetMySubscriptionTiers).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/tiers", deps.Subscription.CreateSubscriptionTier).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/profile/me/tiers/{id}", deps.Subscription.UpdateSubscriptionTier).Methods(http.MethodPatch, http.MethodOptions)
	private.HandleFunc("/authors/{author_id}/subscriptions", deps.Subscription.CreateSubscription).Methods(http.MethodPost, http.MethodOptions)

	private.HandleFunc("/profile/me/statistics/income", deps.Statistics.GetAuthorIncome).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/statistics/subscribers", deps.Statistics.GetAuthorSubscribersStatistics).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/statistics/subscribers/active", deps.Statistics.GetActiveSubscribers).Methods(http.MethodGet, http.MethodOptions)
}

type WebhookHandler interface {
	HandleYooKassaWebhook(w http.ResponseWriter, r *http.Request)
}

func RegisterWebhookRoutes(root *mux.Router, handler WebhookHandler) {
	root.HandleFunc("/webhooks/yookassa", handler.HandleYooKassaWebhook).Methods(http.MethodPost)
}
