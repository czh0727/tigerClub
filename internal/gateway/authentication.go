package gateway

import (
	"context"
	"net/http"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/apperror"
)

type identityContextKey struct{}

// Identity is the trusted identity resolved by Auth Service.
type Identity struct {
	UserID    int64
	SessionID int64
}

// Authenticate validates Bearer access tokens for future protected Gateway routes.
func (h *Handler) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		token, ok := bearerToken(request)
		if !ok {
			h.writeError(
				writer,
				request,
				apperror.New(apperror.CodeSessionInvalid, "缺少 access token"),
			)
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
		defer cancel()
		reply, err := h.authClient.ValidateAccessToken(
			ctx,
			&tigerclubv1.ValidateAccessTokenRequest{AccessToken: token},
		)
		if err != nil {
			h.writeRPCError(writer, request, err)
			return
		}
		request = request.WithContext(context.WithValue(
			request.Context(),
			identityContextKey{},
			Identity{UserID: reply.GetUserId(), SessionID: reply.GetSessionId()},
		))
		next.ServeHTTP(writer, request)
	})
}

// IdentityFromContext returns only Gateway-validated identity.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityContextKey{}).(Identity)
	return identity, ok
}
