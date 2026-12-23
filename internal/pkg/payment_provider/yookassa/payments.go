package yookassa

import "time"

//easyjson:json
type CreatePaymentRequest struct {
	Amount            Amount                `json:"amount"`
	Capture           bool                  `json:"capture"`
	Confirmation      *RedirectConfirmation `json:"confirmation,omitempty"`
	PaymentMethodID   string                `json:"payment_method_id,omitempty"`
	Description       string                `json:"description,omitempty"`
	Metadata          map[string]string     `json:"metadata,omitempty"`
	SavePaymentMethod bool                  `json:"save_payment_method,omitempty"`
}

//easyjson:json
type Amount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

//easyjson:json
type RedirectConfirmation struct {
	Type      string `json:"type"`
	ReturnURL string `json:"return_url"`
}

//easyjson:json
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

//easyjson:json
type PaymentConfirmation struct {
	Type            string `json:"type"`
	ConfirmationURL string `json:"confirmation_url"`
}

//easyjson:json
type PaymentMethod struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Saved bool   `json:"saved"`
}

//easyjson:json
type CancellationDetails struct {
	Party  string `json:"party,omitempty"`
	Reason string `json:"reason,omitempty"`
}

//easyjson:json
type PaymentList struct {
	Items      []Payment `json:"items"`
	NextCursor string    `json:"next_cursor"`
}
