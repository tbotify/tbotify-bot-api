package grpcclients

import (
	"auth-service/internal/config"
	pb "common/proto/user"
	"context"
	"fmt"
	"time"

	"common/crypto"
	"common/models"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

type UserClient struct {
	api  pb.UserServiceClient
	conn *grpc.ClientConn
}

func (c *UserClient) GetUser(ctx context.Context, telegramId string) (*models.User, error) {
	response, err := c.api.GetUser(ctx, &pb.GetUserRequest{TelegramId: telegramId})
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}

	user, err := toUser(response)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}

	return user, nil
}

func NewUserClient(cfg config.Config) (*UserClient, error) {
	creds, err := crypto.GetTransportCreds(cfg.GRPCTLSCert, cfg.GRPCTLSKey, cfg.GRPCTLSCA)
	if err != nil {
		return nil, fmt.Errorf("userclient creds: %w", err)
	}

	conn, err := grpc.NewClient(cfg.GRPCAddr,
		grpc.WithTransportCredentials(creds),
		grpc.WithChainUnaryInterceptor(crypto.DefaultTimeout(cfg.ShutdownTimeout)),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
	)

	if err != nil {
		return nil, fmt.Errorf("userclient dial: %w", err)
	}

	return &UserClient{api: pb.NewUserServiceClient(conn), conn: conn}, nil
}

func (c *UserClient) Close() error { return c.conn.Close() }
