package grpcserver

import (
	pb "auth/auth/v1"
	"auth/internal/service"
	"context"
	"errors"
	"finance/shared/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedAuthServiceServer
	Service *service.Service
	Tokens  *security.Tokens
}

func (s *Server) result(id int64, err error) (*pb.TokenResponse, error) {
	switch {
	case errors.Is(err, service.ErrValidation):
		return nil, status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, service.ErrCredentials):
		return nil, status.Error(codes.Unauthenticated, err.Error())
	case errors.Is(err, service.ErrExists):
		return nil, status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	case err != nil:
		return nil, status.Error(codes.Internal, "internal server error")
	}
	token, err := s.Tokens.Issue(id)
	if err != nil {
		return nil, status.Error(codes.Internal, "internal server error")
	}
	return &pb.TokenResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: int64(s.Tokens.TTL.Seconds())}, nil
}
func (s *Server) Register(ctx context.Context, r *pb.Credentials) (*pb.TokenResponse, error) {
	id, err := s.Service.Register(ctx, r.GetEmail(), r.GetPassword())
	return s.result(id, err)
}
func (s *Server) Login(ctx context.Context, r *pb.Credentials) (*pb.TokenResponse, error) {
	id, err := s.Service.Login(ctx, r.GetEmail(), r.GetPassword())
	return s.result(id, err)
}
