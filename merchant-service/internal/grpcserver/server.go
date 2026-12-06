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
	MAX_ALIAS_LEN  = 128
	MAX_FILTER_IDS = 100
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

func (s *MerchantServer) ListCategories(ctx context.Context, req *pb.ListCategoriesRequest) (*pb.ListCategoriesResponse, error) {
	m, err := s.lookup(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	return &pb.ListCategoriesResponse{
		Categories: mapSlice(m.Config.Categories, fromModelCategory),
	}, nil
}

func (s *MerchantServer) ListProducts(ctx context.Context, req *pb.ListProductsRequest) (*pb.ListProductsResponse, error) {
	m, err := s.lookup(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	cfg := &m.Config

	ids, err := checkIDs("category", req.GetCategoryIds(), func(id string) bool { return cfg.Category(id) != nil })
	if err != nil {
		return nil, err
	}

	return &pb.ListProductsResponse{
		Products: mapSlice(cfg.ProductsByCategories(ids), fromModelProduct),
	}, nil
}

func (s *MerchantServer) ListItems(ctx context.Context, req *pb.ListItemsRequest) (*pb.ListItemsResponse, error) {
	m, err := s.lookup(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	cfg := &m.Config

	ids, err := checkIDs("product", req.GetProductIds(), func(id string) bool { return cfg.Product(id) != nil })
	if err != nil {
		return nil, err
	}

	items := cfg.ItemsByProducts(ids)

	return &pb.ListItemsResponse{
		Items:   mapSlice(items, fromModelItem),
		Pricing: cfg.PricesOf(items),
	}, nil
}

func (s *MerchantServer) GetItem(ctx context.Context, req *pb.GetItemRequest) (*pb.GetItemResponse, error) {
	if req.GetItemId() == "" {
		return nil, status.Error(codes.InvalidArgument, "item id is required")
	}

	m, err := s.lookup(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	cfg := &m.Config

	item := cfg.ResolvedItem(req.GetItemId())
	if item == nil {
		return nil, status.Errorf(codes.NotFound, "item %q not found", req.GetItemId())
	}

	return &pb.GetItemResponse{
		Item:  fromModelItem(*item),
		Price: cfg.Pricing[item.ID],
	}, nil
}

// lookup finds a merchant by id or alias.
func (s *MerchantServer) lookup(ctx context.Context, ref *pb.MerchantRef) (*models.Merchant, error) {
	var (
		merchant *models.Merchant
		err      error
	)

	switch id := ref.GetIdentifier().(type) {
	case *pb.MerchantRef_Id:
		if err := validateID(id.Id); err != nil {
			return nil, err
		}
		merchant, err = s.repo.GetByID(ctx, id.Id)

	case *pb.MerchantRef_Alias:
		if err := validateAlias(id.Alias); err != nil {
			return nil, err
		}
		merchant, err = s.repo.GetByAlias(ctx, id.Alias)

	default:
		return nil, status.Error(codes.InvalidArgument, "merchant id or alias is required")
	}

	if err != nil {
		return nil, mapError(ctx, "get merchant", err)
	}

	return merchant, nil
}

// checkIDs drops duplicates and verifies that every requested id exists.
func checkIDs(kind string, ids []string, exists func(string) bool) ([]string, error) {
	if len(ids) > MAX_FILTER_IDS {
		return nil, status.Errorf(codes.InvalidArgument, "too many %s ids (max %d)", kind, MAX_FILTER_IDS)
	}

	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))

	for _, id := range ids {
		if id == "" {
			return nil, status.Errorf(codes.InvalidArgument, "%s id must not be empty", kind)
		}

		if _, dup := seen[id]; dup {
			continue
		}

		if !exists(id) {
			return nil, status.Errorf(codes.NotFound, "%s %q not found", kind, id)
		}

		seen[id] = struct{}{}
		out = append(out, id)
	}

	return out, nil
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
