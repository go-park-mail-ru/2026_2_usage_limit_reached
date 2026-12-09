package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/http/mock_delivery_http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	identityuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestAuthHandler_LoginSyntaxIsPassedAsValue(t *testing.T) {
	login := "' OR '1'='1"
	uc := mock_delivery_http.NewMockIdentityUsecase(t)
	uc.EXPECT().Login(
		mock.Anything,
		dto.LoginRequest{Login: login, Password: "password123"},
	).Return(nil, "", identityuc.ErrLoginFailed)

	handler := handlers.NewAuthHandler(uc, testutils.SetupValidator(), nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"/login",
		strings.NewReader(`{"login":"' OR '1'='1","password":"password123"}`),
	)
	recorder := httptest.NewRecorder()

	handler.Login(recorder, request)

	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}
