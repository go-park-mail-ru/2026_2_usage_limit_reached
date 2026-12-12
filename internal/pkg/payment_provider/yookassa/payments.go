package yookassa

import "time"

type CreatePaymentRequest struct {
	Amount            Amount                `json:"amount"`
	Capture           bool                  `json:"capture"`
	Confirmation      *RedirectConfirmation `json:"confirmation,omitempty"`
	PaymentMethodID   string                `json:"payment_method_id,omitempty"`
	Description       string                `json:"description,omitempty"`
	Metadata          map[string]string     `json:"metadata,omitempty"`
	SavePaymentMethod bool                  `json:"save_payment_method,omitempty"`
}

type Amount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type RedirectConfirmation struct {
	Type      string `json:"type"`
	ReturnURL string `json:"return_url"`
}

type Payment struct {
	Metadata            map[string]string    `json:"metadata,omitempty"`
	ID                  string               `json:"id"`
	Status              string               `json:"status"`
	Paid                bool                 `json:"paid"`
	Amount              Amount               `json:"amount"`
	Confirmation        *PaymentConfirmation `json:"confirmation,omitempty"`
	PaymentMethod       *PaymentMethod       `json:"payment_method,omitempty"`
	CancellationDetails *CancellationDetails `json:"cancellation_details,omitempty"`
	CapturedAt          *time.Time           `json:"captured_at,omitempty"`
}

type PaymentConfirmation struct {
	Type            string `json:"type"`
	ConfirmationURL string `json:"confirmation_url"`
}

type PaymentMethod struct {
	ID    string       `json:"id"`
	Type  string       `json:"type"`
	Saved bool         `json:"saved"`
	Title string       `json:"title,omitempty"`
	Card  *PaymentCard `json:"card,omitempty"`
}

type PaymentCard struct {
	First6      string `json:"first6,omitempty"`
	Last4       string `json:"last4,omitempty"`
	ExpiryMonth string `json:"expiry_month,omitempty"`
	ExpiryYear  string `json:"expiry_year,omitempty"`
	CardType    string `json:"card_type,omitempty"`
}

type CancellationDetails struct {
	Party  string `json:"party,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type PaymentList struct {
	Items      []Payment `json:"items"`
	NextCursor string    `json:"next_cursor"`
}
