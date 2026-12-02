package grpcclients

import (
	pb "common/proto/user"
	"fmt"
	"time"

	"common/models"
)

func toUser(r *pb.UserResponse) (*models.User, error) {
	created, err := time.Parse(time.RFC3339, r.GetCreatedAt())
	if err != nil {
		return nil, fmt.Errorf("created_at: %w", err)
	}

	updated, err := time.Parse(time.RFC3339, r.GetUpdatedAt())
	if err != nil {
		return nil, fmt.Errorf("updated_at: %w", err)
	}

	return &models.User{
		ID:         r.GetId(),
		Role:       models.UserRole(r.GetRole()),
		TelegramId: r.GetTelegramId(),
		CreatedAt:  created,
		UpdatedAt:  updated,
	}, nil
}
