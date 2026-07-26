package grpcserver

import (
	"context"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/user"
)

type userServer struct {
	tigerclubv1.UnimplementedUserServiceServer
	service *user.Service
}

func (s *userServer) InitializeProfile(
	ctx context.Context,
	request *tigerclubv1.InitializeProfileRequest,
) (*tigerclubv1.InitializeProfileReply, error) {
	if err := s.service.InitializeProfile(ctx, request.GetUserId(), request.GetNickname()); err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.InitializeProfileReply{UserId: request.GetUserId()}, nil
}

func (s *userServer) ActivateProfile(
	ctx context.Context,
	request *tigerclubv1.ActivateProfileRequest,
) (*tigerclubv1.ActivateProfileReply, error) {
	if err := s.service.ActivateProfile(ctx, request.GetUserId()); err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.ActivateProfileReply{Active: true}, nil
}

func (s *userServer) DeletePendingProfile(
	ctx context.Context,
	request *tigerclubv1.DeletePendingProfileRequest,
) (*tigerclubv1.DeletePendingProfileReply, error) {
	deleted, err := s.service.DeletePendingProfile(ctx, request.GetUserId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.DeletePendingProfileReply{Deleted: deleted}, nil
}

func (s *userServer) GetUserSummary(
	ctx context.Context,
	request *tigerclubv1.GetUserSummaryRequest,
) (*tigerclubv1.GetUserSummaryReply, error) {
	summary, err := s.service.GetUserSummary(ctx, request.GetUserId())
	if err != nil {
		return nil, rpcError(err)
	}
	return &tigerclubv1.GetUserSummaryReply{
		User: &tigerclubv1.UserSummary{
			UserId:      summary.UserID,
			Nickname:    summary.Nickname,
			AvatarUrl:   summary.AvatarURL,
			CreditScore: summary.CreditScore,
		},
	}, nil
}
