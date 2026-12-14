package authclient

import (
	pb "gateway/auth/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func New(address string) (pb.AuthServiceClient, func(), error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	return pb.NewAuthServiceClient(conn), func() { _ = conn.Close() }, nil
}
