module gateway

go 1.27.1

require (
	finance/shared v0.0.0
	github.com/go-chi/chi/v5 v5.2.3
	google.golang.org/grpc v1.86.0
	google.golang.org/protobuf v1.36.12
)

replace finance/shared => ../shared

require (
	github.com/golang-jwt/jwt/v5 v5.3.1 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261110000943-09e21b237f2c // indirect
)
