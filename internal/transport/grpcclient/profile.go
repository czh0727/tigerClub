package grpcclient

import (
	"context"
	"time"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
)

// ProfileClient adapts UserService RPCs to the Auth profile port.
type ProfileClient struct {
	client  tigerclubv1.UserServiceClient
	timeout time.Duration
}

// NewProfileClient creates an Auth-to-User client.
func NewProfileClient(client tigerclubv1.UserServiceClient, timeout time.Duration) *ProfileClient {
	return &ProfileClient{client: client, timeout: timeout}
}

// InitializeProfile creates a pending profile.
func (c *ProfileClient) InitializeProfile(ctx context.Context, userID int64, nickname string) error {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.client.InitializeProfile(opCtx, &tigerclubv1.InitializeProfileRequest{
		UserId:   userID,
		Nickname: nickname,
	})
	return err
}

// ActivateProfile activates a pending profile.
func (c *ProfileClient) ActivateProfile(ctx context.Context, userID int64) error {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, err := c.client.ActivateProfile(opCtx, &tigerclubv1.ActivateProfileRequest{UserId: userID})
	return err
}

// DeletePendingProfile conditionally removes a pending profile.
func (c *ProfileClient) DeletePendingProfile(ctx context.Context, userID int64) (bool, error) {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	reply, err := c.client.DeletePendingProfile(
		opCtx,
		&tigerclubv1.DeletePendingProfileRequest{UserId: userID},
	)
	if err != nil {
		return false, err
	}
	return reply.GetDeleted(), nil
}
