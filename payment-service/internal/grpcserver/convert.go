package grpcserver

import (
	"fmt"
	"time"

	"common/models"
	pb "common/proto/payment"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func toPBOrder(o *models.Order, payURL string, now time.Time) *pb.Order {
	st := o.Status
	if st == models.OrderPending && !o.ExpiresAt.After(now) {
		st = models.OrderExpired
	}
	if st != models.OrderPending {
		payURL = ""
	}

	out := &pb.Order{
		Id:          o.ID,
		ItemId:      o.ItemID,
		ItemTitle:   o.ItemTitle,
		AmountMinor: o.AmountMinor,
		Currency:    o.Currency,
		Status:      toPBStatus(st),
		PayUrl:      payURL,
		Attributes:  mapSlice(o.Attributes, toPBAttribute),
		ExpiresAt:   timestamppb.New(o.ExpiresAt),
		CreatedAt:   timestamppb.New(o.CreatedAt),
	}
	if o.PaidAt != nil {
		out.PaidAt = timestamppb.New(*o.PaidAt)
	}

	return out
}

func toPBAttribute(a models.OrderAttribute) *pb.OrderAttribute {
	return &pb.OrderAttribute{Id: a.ID, Name: a.Name, Value: a.Value}
}

func toPBStatus(s models.OrderStatus) pb.OrderStatus {
	switch s {
	case models.OrderPending:
		return pb.OrderStatus_ORDER_STATUS_PENDING
	case models.OrderPaid:
		return pb.OrderStatus_ORDER_STATUS_PAID
	case models.OrderCancelled:
		return pb.OrderStatus_ORDER_STATUS_CANCELLED
	case models.OrderExpired:
		return pb.OrderStatus_ORDER_STATUS_EXPIRED
	default:
		return pb.OrderStatus_ORDER_STATUS_UNSPECIFIED
	}
}

func fromPBStatus(s pb.OrderStatus) (models.OrderStatus, error) {
	switch s {
	case pb.OrderStatus_ORDER_STATUS_PENDING:
		return models.OrderPending, nil
	case pb.OrderStatus_ORDER_STATUS_PAID:
		return models.OrderPaid, nil
	case pb.OrderStatus_ORDER_STATUS_CANCELLED:
		return models.OrderCancelled, nil
	case pb.OrderStatus_ORDER_STATUS_EXPIRED:
		return models.OrderExpired, nil
	default:
		return "", fmt.Errorf("unknown order status %v", s)
	}
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
