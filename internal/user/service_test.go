package user

import (
	"context"
	"testing"
)

type fakeRepository struct {
	summary     Summary
	initialized bool
	activated   bool
	deleted     bool
}

func (r *fakeRepository) Initialize(_ context.Context, userID int64, nickname string) error {
	r.initialized = true
	r.summary = Summary{UserID: userID, Nickname: nickname, CreditScore: 60}
	return nil
}

func (r *fakeRepository) Activate(context.Context, int64) error {
	r.activated = true
	return nil
}

func (r *fakeRepository) DeletePending(context.Context, int64) (bool, error) {
	r.deleted = true
	return true, nil
}

func (r *fakeRepository) GetSummary(context.Context, int64) (Summary, error) {
	return r.summary, nil
}

func TestServiceProfileLifecycle(t *testing.T) {
	t.Parallel()
	repository := &fakeRepository{}
	service := NewService(repository)
	ctx := context.Background()
	if err := service.InitializeProfile(ctx, 1001, "小虎"); err != nil {
		t.Fatalf("InitializeProfile() error = %v", err)
	}
	if err := service.ActivateProfile(ctx, 1001); err != nil {
		t.Fatalf("ActivateProfile() error = %v", err)
	}
	summary, err := service.GetUserSummary(ctx, 1001)
	if err != nil {
		t.Fatalf("GetUserSummary() error = %v", err)
	}
	if summary.UserID != 1001 || summary.Nickname != "小虎" {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if !repository.initialized || !repository.activated {
		t.Fatal("profile lifecycle did not reach repository")
	}
}

func TestServiceRejectsInvalidProfile(t *testing.T) {
	t.Parallel()
	service := NewService(&fakeRepository{})
	if err := service.InitializeProfile(context.Background(), 0, "小虎"); err == nil {
		t.Fatal("zero user id should fail")
	}
	if err := service.InitializeProfile(context.Background(), 1, ""); err == nil {
		t.Fatal("empty nickname should fail")
	}
}
