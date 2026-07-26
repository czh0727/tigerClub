package grpcserver

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/auth"
)

type authServer struct {
	tigerclubv1.UnimplementedAuthServiceServer
	service *auth.Service
}

func (s *authServer) Register(
	ctx context.Context,
	request *tigerclubv1.RegisterRequest,
) (*tigerclubv1.RegisterReply, error) {
	tokens, err := s.service.Register(ctx, auth.RegisterInput{
		AccountType: accountTypeFromProto(request.GetAccountType()),
		Account:     request.GetAccount(),
		Password:    request.GetPassword(),
		Nickname:    request.GetNickname(),
		DeviceID:    request.GetDeviceId(),
		DeviceName:  request.GetDeviceName(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.RegisterReply{Tokens: tokensToProto(tokens)}, nil
}

func (s *authServer) Login(
	ctx context.Context,
	request *tigerclubv1.LoginRequest,
) (*tigerclubv1.LoginReply, error) {
	tokens, err := s.service.Login(ctx, auth.LoginInput{
		AccountType: accountTypeFromProto(request.GetAccountType()),
		Account:     request.GetAccount(),
		Password:    request.GetPassword(),
		DeviceID:    request.GetDeviceId(),
		DeviceName:  request.GetDeviceName(),
	})
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.LoginReply{Tokens: tokensToProto(tokens)}, nil
}

func (s *authServer) Refresh(
	ctx context.Context,
	request *tigerclubv1.RefreshRequest,
) (*tigerclubv1.RefreshReply, error) {
	tokens, err := s.service.Refresh(ctx, request.GetRefreshToken())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.RefreshReply{Tokens: tokensToProto(tokens)}, nil
}

func (s *authServer) Logout(
	ctx context.Context,
	request *tigerclubv1.LogoutRequest,
) (*tigerclubv1.LogoutReply, error) {
	revoked, err := s.service.Logout(ctx, request.GetAccessToken())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.LogoutReply{Revoked: revoked}, nil
}

func (s *authServer) ValidateAccessToken(
	ctx context.Context,
	request *tigerclubv1.ValidateAccessTokenRequest,
) (*tigerclubv1.ValidateAccessTokenReply, error) {
	identity, err := s.service.ValidateAccessToken(ctx, request.GetAccessToken())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.ValidateAccessTokenReply{
		UserId:          identity.UserID,
		SessionId:       identity.SessionID,
		AccessExpiresAt: timestamppb.New(identity.AccessExpiresAt),
	}, nil
}

func (s *authServer) GetSession(
	ctx context.Context,
	request *tigerclubv1.GetSessionRequest,
) (*tigerclubv1.GetSessionReply, error) {
	session, err := s.service.GetSession(ctx, request.GetAccessToken())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.GetSessionReply{
		UserId:           session.UserID,
		SessionId:        session.ID,
		DeviceId:         session.DeviceID,
		DeviceName:       session.DeviceName,
		AccessExpiresAt:  timestamppb.New(session.AccessExpiresAt),
		RefreshExpiresAt: timestamppb.New(session.RefreshExpiresAt),
		CreatedAt:        timestamppb.New(session.CreatedAt),
	}, nil
}

func accountTypeFromProto(value tigerclubv1.AccountType) auth.AccountType {
	switch value {
	case tigerclubv1.AccountType_ACCOUNT_TYPE_PHONE:
		return auth.AccountTypePhone
	case tigerclubv1.AccountType_ACCOUNT_TYPE_EMAIL:
		return auth.AccountTypeEmail
	default:
		return 0
	}
}

func tokensToProto(tokens auth.Tokens) *tigerclubv1.AuthTokens {
	return &tigerclubv1.AuthTokens{
		UserId:           tokens.UserID,
		SessionId:        tokens.SessionID,
		AccessToken:      tokens.AccessToken,
		RefreshToken:     tokens.RefreshToken,
		AccessExpiresAt:  timestamppb.New(tokens.AccessExpiresAt),
		RefreshExpiresAt: timestamppb.New(tokens.RefreshExpiresAt),
	}
}
