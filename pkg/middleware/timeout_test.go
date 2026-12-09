package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWithContextTimeoutAddsRequestDeadline(t *testing.T) {
	handler := WithContextTimeout(time.Second, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("request context has no deadline")
		}
		if time.Until(deadline) <= 0 {
			t.Fatal("request deadline has already expired")
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
}
