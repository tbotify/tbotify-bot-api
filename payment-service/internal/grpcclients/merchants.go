package grpcclients

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"common/crypto"
	"common/models"
	merchantpb "common/proto/merchant"
	"common/robokassa"

	"payment-service/internal/config"
	"payment-service/internal/shop"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
)

var ErrItemNotFound = errors.New("item not found")

type cachedShop struct {
	shop  shop.Shop
	until time.Time
}

type MerchantClient struct {
	api  merchantpb.MerchantServiceClient
	conn *grpc.ClientConn

	rk  robokassa.Config
	ttl time.Duration
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cachedShop
}

func NewMerchantClient(cfg config.Config) (*MerchantClient, error) {
	creds, err := crypto.GetTransportCreds(cfg.GRPCTLSCert, cfg.GRPCTLSKey, cfg.GRPCTLSCA)
	if err != nil {
		return nil, fmt.Errorf("merchant client creds: %w", err)
	}

	conn, err := grpc.NewClient(cfg.MerchantGRPCAddr,
		grpc.WithTransportCredentials(creds),
		grpc.WithChainUnaryInterceptor(crypto.DefaultTimeout(cfg.ShutdownTimeout)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("merchant client dial: %w", err)
	}

	return &MerchantClient{
		api:  merchantpb.NewMerchantServiceClient(conn),
		conn: conn,
		rk: robokassa.Config{
			BaseURL:   cfg.RobokassaBaseURL,
			Algorithm: cfg.RobokassaAlgorithm,
			Test:      cfg.RobokassaTest,
		},
		ttl:   cfg.MerchantCacheTTL,
		now:   time.Now,
		cache: make(map[string]cachedShop),
	}, nil
}

func (c *MerchantClient) Close() error { return c.conn.Close() }

func (c *MerchantClient) ByAlias(ctx context.Context, alias string) (shop.Shop, error) {
	return c.ShopByRef(ctx, &merchantpb.MerchantRef{
		Identifier: &merchantpb.MerchantRef_Alias{Alias: alias},
	})
}

func (c *MerchantClient) ShopByRef(ctx context.Context, ref *merchantpb.MerchantRef) (shop.Shop, error) {
	key, req, err := lookupOf(ref)
	if err != nil {
		return shop.Shop{}, err
	}

	if s, ok := c.cached(key); ok {
		return s, nil
	}

	resp, err := c.api.GetMerchant(ctx, req)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return shop.Shop{}, models.ErrNotFound
		}
		return shop.Shop{}, fmt.Errorf("get merchant %s: %w", key, err)
	}

	d := resp.GetConfig().GetMerchant()

	rk := c.rk
	rk.Login = d.GetTerminalKey()
	rk.Password1 = d.GetTerminalPassword()
	rk.Password2 = d.GetTerminalPassword2()

	s := shop.Shop{MerchantID: resp.GetId(), Robokassa: rk}
	c.store(key, s)

	return s, nil
}

func (c *MerchantClient) Item(ctx context.Context, ref *merchantpb.MerchantRef, itemID string) (*merchantpb.GetItemResponse, error) {
	resp, err := c.api.GetItem(ctx, &merchantpb.GetItemRequest{Merchant: ref, ItemId: itemID})
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return nil, ErrItemNotFound
		}
		return nil, fmt.Errorf("get item %q: %w", itemID, err)
	}

	return resp, nil
}

func lookupOf(ref *merchantpb.MerchantRef) (string, *merchantpb.GetMerchantRequest, error) {
	switch id := ref.GetIdentifier().(type) {
	case *merchantpb.MerchantRef_Id:
		return "id:" + strconv.FormatInt(id.Id, 10),
			&merchantpb.GetMerchantRequest{Identifier: &merchantpb.GetMerchantRequest_Id{Id: id.Id}}, nil
	case *merchantpb.MerchantRef_Alias:
		return "alias:" + id.Alias,
			&merchantpb.GetMerchantRequest{Identifier: &merchantpb.GetMerchantRequest_Alias{Alias: id.Alias}}, nil
	default:
		return "", nil, errors.New("merchant ref is empty")
	}
}

func (c *MerchantClient) cached(key string) (shop.Shop, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	e, ok := c.cache[key]
	if !ok || !c.now().Before(e.until) {
		delete(c.cache, key)
		return shop.Shop{}, false
	}

	return e.shop, true
}

func (c *MerchantClient) store(key string, s shop.Shop) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.cache[key] = cachedShop{shop: s, until: c.now().Add(c.ttl)}
}
