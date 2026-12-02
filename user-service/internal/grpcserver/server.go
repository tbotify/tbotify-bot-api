package grpcserver

import (
	"context"
	"database/sql"
	"errors"
	"time"

	pb "common/proto/user"

	"user-service/internal/database/repository"

	apperrors "common/network/errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type UserServer struct {
	pb.UnimplementedUserServiceServer
	repo *repository.UserRepository
}

func NewUserServer(repo *repository.UserRepository) *UserServer {
	return &UserServer{repo: repo}
}

func (s *UserServer) GetUser(ctx context.Context, req *pb.GetUserRequest) (*pb.UserResponse, error) {
	user, err := s.repo.Get(ctx, req.GetTelegramId())

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "user not found")
		}

		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.UserResponse{
		Id:         user.ID,
		Role:       string(user.Role),
		TelegramId: user.TelegramId,
		CreatedAt:  user.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:  user.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *UserServer) CreateUser(ctx context.Context, req *pb.CreateUserRequest) (*pb.UserCreatedResponse, error) {
	id, err := s.repo.Create(ctx, req.GetTelegramId())

	if err != nil {
		switch {
		case errors.Is(err, apperrors.ErrTelegramIdTaken):
			return nil, status.Error(codes.AlreadyExists, err.Error())
		default:
			return nil, status.Error(codes.Internal, err.Error())
		}
	}

	return &pb.UserCreatedResponse{Id: id}, nil
}

func (s *UserServer) DeleteUser(ctx context.Context, req *pb.DeleteUserRequest) (*pb.UserDeletedResponse, error) {
	err := s.repo.Delete(ctx, req.GetTelegramId())

	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pb.UserDeletedResponse{}, nil
}
