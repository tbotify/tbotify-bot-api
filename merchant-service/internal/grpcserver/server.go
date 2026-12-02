package grpcserver

import (
	"context"
	"errors"
	"log/slog"
	"unicode/utf8"

	"common/models"
	apperrors "common/network/errors"
	pb "common/proto/merchant"

	"merchant-service/internal/database/repository"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	MAX_ALIAS_LEN = 128
)

type MerchantServer struct {
	pb.UnimplementedMerchantServiceServer
	repo *repository.MerchantRepository
}

func NewMerchantServer(repo *repository.MerchantRepository) *MerchantServer {
	return &MerchantServer{repo: repo}
}

func (s *MerchantServer) GetMerchant(ctx context.Context, req *pb.GetMerchantRequest) (*pb.MerchantResponse, error) {
	var (
		merchant *models.Merchant
		err      error
	)

	switch id := req.GetIdentifier().(type) {
	case *pb.GetMerchantRequest_Id:
		if err := validateID(id.Id); err != nil {
			return nil, err
		}
		merchant, err = s.repo.GetByID(ctx, id.Id)

	case *pb.GetMerchantRequest_Alias:
		if err := validateAlias(id.Alias); err != nil {
			return nil, err
		}
		merchant, err = s.repo.GetByAlias(ctx, id.Alias)

	default:
		return nil, status.Error(codes.InvalidArgument, "id or alias is required")
	}

	if err != nil {
		return nil, mapError(ctx, "get merchant", err)
	}

	return &pb.MerchantResponse{
		Id:        merchant.ID,
		Alias:     merchant.Alias,
		Config:    fromModelConfig(merchant.Config),
		CreatedAt: timestamppb.New(merchant.CreatedAt),
		UpdatedAt: timestamppb.New(merchant.UpdatedAt),
	}, nil
}

func (s *MerchantServer) CreateMerchant(ctx context.Context, req *pb.CreateMerchantRequest) (*pb.MerchantCreatedResponse, error) {
	if err := validateAlias(req.GetAlias()); err != nil {
		return nil, err
	}

	cfg, err := toModelConfig(req.GetConfig())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	id, err := s.repo.Create(ctx, req.GetAlias(), cfg)
	if err != nil {
		return nil, mapError(ctx, "create merchant", err)
	}

	return &pb.MerchantCreatedResponse{Id: id}, nil
}

func (s *MerchantServer) UpdateMerchant(ctx context.Context, req *pb.UpdateMerchantRequest) (*pb.MerchantUpdatedResponse, error) {
	if err := validateID(req.GetId()); err != nil {
		return nil, err
	}

	if err := validateAlias(req.GetAlias()); err != nil {
		return nil, err
	}

	cfg, err := toModelConfig(req.GetConfig())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	updatedAt, err := s.repo.Update(ctx, req.GetId(), req.GetAlias(), cfg)
	if err != nil {
		return nil, mapError(ctx, "update merchant", err)
	}

	return &pb.MerchantUpdatedResponse{UpdatedAt: timestamppb.New(updatedAt)}, nil
}

func (s *MerchantServer) DeleteMerchant(ctx context.Context, req *pb.DeleteMerchantRequest) (*pb.MerchantDeletedResponse, error) {
	if err := validateID(req.GetId()); err != nil {
		return nil, err
	}

	if err := s.repo.Delete(ctx, req.GetId()); err != nil {
		return nil, mapError(ctx, "delete merchant", err)
	}

	return &pb.MerchantDeletedResponse{}, nil
}

func validateID(id int64) error {
	if id <= 0 {
		return status.Error(codes.InvalidArgument, "id must be positive")
	}
	return nil
}

func validateAlias(alias string) error {
	if alias == "" {
		return status.Error(codes.InvalidArgument, "alias is required")
	}
	if utf8.RuneCountInString(alias) > MAX_ALIAS_LEN {
		return status.Errorf(codes.InvalidArgument, "alias too long (max %d)", MAX_ALIAS_LEN)
	}
	return nil
}

func mapError(ctx context.Context, op string, err error) error {
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "merchant not found")
	case errors.Is(err, apperrors.ErrMerchantAliasTaken):
		return status.Error(codes.AlreadyExists, err.Error())
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return status.FromContextError(ctxErr).Err()
	}

	slog.ErrorContext(ctx, op+" failed", "err", err)
	return status.Error(codes.Internal, "internal error")
}
