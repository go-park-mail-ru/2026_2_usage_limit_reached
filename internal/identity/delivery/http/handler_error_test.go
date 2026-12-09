package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleErrorMapsDeadlineToServiceUnavailable(t *testing.T) {
	recorder := httptest.NewRecorder()

	handleError(context.Background(), nil, recorder, "test", context.DeadlineExceeded)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
