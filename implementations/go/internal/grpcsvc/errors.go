package grpcsvc

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// errUnimplemented is returned for gRPC methods that are not yet implemented.
var errUnimplemented = status.Error(codes.Unimplemented, "method not implemented")
