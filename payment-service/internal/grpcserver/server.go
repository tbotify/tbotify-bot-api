package grpcserver

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"common/models"
	merchantpb "common/proto/merchant"
	pb "common/proto/payment"
	"common/robokassa"

	"payment-service/internal/database/repository"
	"payment-service/internal/grpcclients"
	"payment-service/internal/handlers"
	"payment-service/internal/shop"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	ORDER_TTL = 5 * time.Minute

	DEFAULT_PAGE_SIZE = 20
	MAX_PAGE_SIZE     = 100

	MAX_ALIAS_LEN     = 128
	MAX_ITEM_ID_LEN   = 128
	MAX_IDEMPOTENCY   = 128
	MAX_ATTRIBUTES    = 50
	MAX_ATTRIBUTE_LEN = 512
	MAX_DESCRIPTION   = 100
	DEFAULT_CURRENCY  = "RUB"
)

type Merchants interface {
	ShopByRef(ctx context.Context, ref *merchantpb.MerchantRef) (shop.Shop, error)
	Item(ctx context.Context, ref *merchantpb.MerchantRef, itemID string) (*merchantpb.GetItemResponse, error)
}

type PaymentServer struct {
	pb.UnimplementedPaymentServiceServer
	repo      *repository.PaymentRepository
	merchants Merchants
	now       func() time.Time
}

func NewPaymentServer(repo *repository.PaymentRepository, merchants Merchants) *PaymentServer {
	return &PaymentServer{repo: repo, merchants: merchants, now: time.Now}
}

func (s *PaymentServer) CreateOrder(ctx context.Context, req *pb.CreateOrderRequest) (*pb.Order, error) {
	if err := validateRef(req.GetMerchant()); err != nil {
		return nil, err
	}
	if err := validateTelegramID(req.GetTelegramId()); err != nil {
		return nil, err
	}
	if err := validateString("item id", req.GetItemId(), MAX_ITEM_ID_LEN); err != nil {
		return nil, err
	}
	if err := validateString("idempotency key", req.GetIdempotencyKey(), MAX_IDEMPOTENCY); err != nil {
		return nil, err
	}
	if len(req.GetAttributes()) > MAX_ATTRIBUTES {
		return nil, status.Errorf(codes.InvalidArgument, "too many attributes (max %d)", MAX_ATTRIBUTES)
	}

	sh, err := s.shop(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}
	if sh.Robokassa.Login == "" || sh.Robokassa.Password1 == "" {
		return nil, status.Error(codes.FailedPrecondition, "merchant payments are not configured")
	}

	resp, err := s.merchants.Item(ctx, req.GetMerchant(), req.GetItemId())
	switch {
	case errors.Is(err, grpcclients.ErrItemNotFound):
		return nil, status.Errorf(codes.NotFound, "item %q not found", req.GetItemId())
	case err != nil:
		return nil, mapError(ctx, "get item", err)
	}

	if resp.Price == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "item %q has no price", req.GetItemId())
	}
	amount, err := robokassa.ParseSum(resp.GetPrice())
	if err != nil || amount <= 0 {
		slog.ErrorContext(ctx, "item has invalid price", "item", req.GetItemId(), "price", resp.GetPrice())
		return nil, status.Errorf(codes.FailedPrecondition, "item %q has invalid price", req.GetItemId())
	}

	attrs, email, err := buildAttributes(resp.GetItem(), req.GetAttributes())
	if err != nil {
		return nil, err
	}

	order, created, err := s.repo.Create(ctx, models.Order{
		MerchantID:     sh.MerchantID,
		TelegramID:     req.GetTelegramId(),
		ItemID:         resp.GetItem().GetId(),
		ItemTitle:      resp.GetItem().GetTitle(),
		AmountMinor:    amount,
		Currency:       DEFAULT_CURRENCY,
		Attributes:     attrs,
		Provider:       handlers.ProviderRobokassa,
		IdempotencyKey: req.GetIdempotencyKey(),
		ExpiresAt:      s.now().Add(ORDER_TTL),
	})
	if err != nil {
		return nil, mapError(ctx, "create order", err)
	}

	if !created && order.ItemID != resp.GetItem().GetId() {
		return nil, status.Error(codes.AlreadyExists, "idempotency key already used for another item")
	}

	payURL, err := s.payURL(sh, order, email)
	if err != nil {
		slog.ErrorContext(ctx, "build pay url", "order", order.ID, "err", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toPBOrder(order, payURL, s.now()), nil
}

func (s *PaymentServer) GetOrder(ctx context.Context, req *pb.GetOrderRequest) (*pb.Order, error) {
	if err := validateRef(req.GetMerchant()); err != nil {
		return nil, err
	}
	if err := validateTelegramID(req.GetTelegramId()); err != nil {
		return nil, err
	}
	if err := validateOrderID(req.GetOrderId()); err != nil {
		return nil, err
	}

	sh, err := s.shop(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	order, err := s.repo.Get(ctx, req.GetOrderId())
	if err != nil {
		return nil, mapError(ctx, "get order", err)
	}

	if order.MerchantID != sh.MerchantID || order.TelegramID != req.GetTelegramId() {
		return nil, status.Error(codes.NotFound, "order not found")
	}

	return s.respond(ctx, sh, order)
}

func (s *PaymentServer) ListOrders(ctx context.Context, req *pb.ListOrdersRequest) (*pb.ListOrdersResponse, error) {
	if err := validateRef(req.GetMerchant()); err != nil {
		return nil, err
	}
	if err := validateTelegramID(req.GetTelegramId()); err != nil {
		return nil, err
	}

	size := int(req.GetPageSize())
	switch {
	case size < 0 || size > MAX_PAGE_SIZE:
		return nil, status.Errorf(codes.InvalidArgument, "page size must be between 0 and %d", MAX_PAGE_SIZE)
	case size == 0:
		size = DEFAULT_PAGE_SIZE
	}

	statuses := make([]models.OrderStatus, 0, len(req.GetStatuses()))
	for _, st := range req.GetStatuses() {
		m, err := fromPBStatus(st)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		statuses = append(statuses, m)
	}

	beforeID, err := decodePageToken(req.GetPageToken())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid page token")
	}

	sh, err := s.shop(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	orders, err := s.repo.ListByUser(ctx, sh.MerchantID, req.GetTelegramId(), statuses, beforeID, size+1)
	if err != nil {
		return nil, mapError(ctx, "list orders", err)
	}

	next := ""
	if len(orders) > size {
		orders = orders[:size]
		next = encodePageToken(orders[len(orders)-1].ID)
	}

	now := s.now()
	out := make([]*pb.Order, 0, len(orders))
	for i := range orders {
		url, err := s.payURLFor(sh, &orders[i])
		if err != nil {
			slog.ErrorContext(ctx, "build pay url", "order", orders[i].ID, "err", err)
			return nil, status.Error(codes.Internal, "internal error")
		}
		out = append(out, toPBOrder(&orders[i], url, now))
	}

	return &pb.ListOrdersResponse{Orders: out, NextPageToken: next}, nil
}

func (s *PaymentServer) CancelOrder(ctx context.Context, req *pb.CancelOrderRequest) (*pb.Order, error) {
	if err := validateRef(req.GetMerchant()); err != nil {
		return nil, err
	}
	if err := validateTelegramID(req.GetTelegramId()); err != nil {
		return nil, err
	}
	if err := validateOrderID(req.GetOrderId()); err != nil {
		return nil, err
	}

	sh, err := s.shop(ctx, req.GetMerchant())
	if err != nil {
		return nil, err
	}

	order, err := s.repo.Cancel(ctx, sh.MerchantID, req.GetTelegramId(), req.GetOrderId())
	if err != nil {
		return nil, mapError(ctx, "cancel order", err)
	}

	return toPBOrder(order, "", s.now()), nil
}

func (s *PaymentServer) shop(ctx context.Context, ref *merchantpb.MerchantRef) (shop.Shop, error) {
	sh, err := s.merchants.ShopByRef(ctx, ref)
	switch {
	case err == nil:
		return sh, nil
	case errors.Is(err, models.ErrNotFound):
		return shop.Shop{}, status.Error(codes.NotFound, "merchant not found")
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return shop.Shop{}, status.FromContextError(ctxErr).Err()
	}

	slog.ErrorContext(ctx, "merchant lookup failed", "err", err)
	return shop.Shop{}, status.Error(codes.Unavailable, "merchant service unavailable")
}

func (s *PaymentServer) respond(ctx context.Context, sh shop.Shop, o *models.Order) (*pb.Order, error) {
	url, err := s.payURLFor(sh, o)
	if err != nil {
		slog.ErrorContext(ctx, "build pay url", "order", o.ID, "err", err)
		return nil, status.Error(codes.Internal, "internal error")
	}

	return toPBOrder(o, url, s.now()), nil
}

func (s *PaymentServer) payURLFor(sh shop.Shop, o *models.Order) (string, error) {
	if o.Status != models.OrderPending || !o.ExpiresAt.After(s.now()) {
		return "", nil
	}

	return s.payURL(sh, o, "")
}

func (s *PaymentServer) payURL(sh shop.Shop, o *models.Order, email string) (string, error) {
	return sh.Robokassa.PayURL(robokassa.Payment{
		AmountMinor: o.AmountMinor,
		InvID:       o.ID,
		Description: truncate(o.ItemTitle, MAX_DESCRIPTION),
		Email:       email,
	})
}

func buildAttributes(item *merchantpb.Item, values map[string]string) ([]models.OrderAttribute, string, error) {
	known := make(map[string]struct{}, len(item.GetAttributes()))
	out := make([]models.OrderAttribute, 0, len(item.GetAttributes()))
	email := ""

	for _, a := range item.GetAttributes() {
		known[a.GetId()] = struct{}{}

		v := strings.TrimSpace(values[a.GetId()])
		if v == "" {
			return nil, "", status.Errorf(codes.InvalidArgument, "attribute %q is required", a.GetId())
		}
		if utf8.RuneCountInString(v) > MAX_ATTRIBUTE_LEN {
			return nil, "", status.Errorf(codes.InvalidArgument, "attribute %q is too long (max %d)", a.GetId(), MAX_ATTRIBUTE_LEN)
		}

		check := toModelCheck(a.GetCheck())
		if !check.Validate(v) {
			return nil, "", status.Errorf(codes.InvalidArgument, "attribute %q has invalid value", a.GetId())
		}
		if check == models.CheckEmail && email == "" {
			email = v
		}

		out = append(out, models.OrderAttribute{ID: a.GetId(), Name: a.GetName(), Value: v})
	}

	for id := range values {
		if _, ok := known[id]; !ok {
			return nil, "", status.Errorf(codes.InvalidArgument, "unknown attribute %q", id)
		}
	}

	return out, email, nil
}

func toModelCheck(c merchantpb.ItemAttributeCheck) models.ItemAttributeCheck {
	if c == merchantpb.ItemAttributeCheck_ITEM_ATTRIBUTE_CHECK_EMAIL {
		return models.CheckEmail
	}
	return models.CheckNone
}

func encodePageToken(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(id, 10)))
}

func decodePageToken(token string) (int64, error) {
	if token == "" {
		return 0, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, err
	}

	id, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("bad token")
	}

	return id, nil
}

func validateRef(ref *merchantpb.MerchantRef) error {
	switch id := ref.GetIdentifier().(type) {
	case *merchantpb.MerchantRef_Id:
		if id.Id <= 0 {
			return status.Error(codes.InvalidArgument, "merchant id must be positive")
		}
	case *merchantpb.MerchantRef_Alias:
		return validateString("merchant alias", id.Alias, MAX_ALIAS_LEN)
	default:
		return status.Error(codes.InvalidArgument, "merchant id or alias is required")
	}
	return nil
}

func validateTelegramID(id int64) error {
	if id <= 0 {
		return status.Error(codes.InvalidArgument, "telegram id must be positive")
	}
	return nil
}

func validateOrderID(id int64) error {
	if id <= 0 {
		return status.Error(codes.InvalidArgument, "order id must be positive")
	}
	return nil
}

func validateString(name, v string, max int) error {
	if v == "" {
		return status.Errorf(codes.InvalidArgument, "%s is required", name)
	}
	if utf8.RuneCountInString(v) > max {
		return status.Errorf(codes.InvalidArgument, "%s too long (max %d)", name, max)
	}
	return nil
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func mapError(ctx context.Context, op string, err error) error {
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "order not found")
	case errors.Is(err, repository.ErrOrderNotPending):
		return status.Error(codes.FailedPrecondition, "order is not pending")
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return status.FromContextError(ctxErr).Err()
	}

	slog.ErrorContext(ctx, op+" failed", "err", err)
	return status.Error(codes.Internal, "internal error")
}
