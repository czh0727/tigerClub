package grpcserver

import (
	"strconv"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/tigerclub/tigerclub/internal/apperror"
)

func rpcError(err error) error {
	appErr, ok := apperror.As(err)
	if !ok {
		return status.Error(codes.Internal, apperror.CodeInternal)
	}
	code := codes.Internal
	switch appErr.Code {
	case apperror.CodeInvalidArgument:
		code = codes.InvalidArgument
	case apperror.CodeAccountExists:
		code = codes.AlreadyExists
	case apperror.CodeInvalidCredentials, apperror.CodeSessionInvalid, apperror.CodeRefreshInvalid:
		code = codes.Unauthenticated
	case apperror.CodeAccountCooldown, apperror.CodeRateLimited:
		code = codes.ResourceExhausted
	case apperror.CodeRefreshConflict:
		code = codes.Aborted
	case apperror.CodeRegistrationPending, apperror.CodeDependencyUnavailable:
		code = codes.Unavailable
	case apperror.CodeNotFound:
		code = codes.NotFound
	}
	st := status.New(code, appErr.Message)
	metadata := map[string]string{}
	if appErr.RetryAfter > 0 {
		metadata["retry_after_seconds"] = strconv.FormatInt(
			int64(appErr.RetryAfter.Seconds()),
			10,
		)
	}
	withDetails, detailErr := st.WithDetails(&errdetails.ErrorInfo{
		Reason:   appErr.Code,
		Domain:   "tigerclub",
		Metadata: metadata,
	})
	if detailErr != nil {
		return st.Err()
	}
	return withDetails.Err()
}
