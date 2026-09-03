package proto

import (
	context "context"
	grpc "google.golang.org/grpc"
	codes "google.golang.org/grpc/codes"
	status "google.golang.org/grpc/status"
)

// This is a compile-time assertion to ensure that this generated file
// is compatible with the grpc package it is being compiled against.
const _ = grpc.SupportPackageIsVersion9

const (
	VecDB_Execute_FullMethodName = "/vecdb.VecDB/Execute"
)

// VecDBClient is the client API for VecDB service.
// For semantics around ctx use and closing/ending streaming RPCs, please refer to https://pkg.go.dev/google.golang.org/grpc/?tab=doc#ClientConn.NewStream.
type VecDBClient interface {
	Execute(ctx context.Context, in *QueryRequest, opts ...grpc.CallOption) (*QueryResponse, error)
}

type vecDBClient struct {
	cc grpc.ClientConnInterface
}

func NewVecDBClient(cc grpc.ClientConnInterface) VecDBClient {
	return &vecDBClient{cc}
}

func (c *vecDBClient) Execute(ctx context.Context, in *QueryRequest, opts ...grpc.CallOption) (*QueryResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(QueryResponse)
	err := c.cc.Invoke(ctx, VecDB_Execute_FullMethodName, in, out, cOpts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// VecDBServer is the server API for VecDB service.
// All implementations must embed UnimplementedVecDBServer
// for forward compatibility.
type VecDBServer interface {
	Execute(context.Context, *QueryRequest) (*QueryResponse, error)
	mustEmbedUnimplementedVecDBServer()
}

// UnimplementedVecDBServer must be embedded to have
// forward compatible implementations.
//
// NOTE: this should be embedded by value instead of pointer to avoid a nil
// pointer dereference when methods are called.
type UnimplementedVecDBServer struct{}

func (UnimplementedVecDBServer) Execute(context.Context, *QueryRequest) (*QueryResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method Execute not implemented")
}
func (UnimplementedVecDBServer) mustEmbedUnimplementedVecDBServer() {}
func (UnimplementedVecDBServer) testEmbeddedByValue()               {}

// UnsafeVecDBServer may be embedded to opt out of forward compatibility for this service.
// Use of this interface is not recommended, as added methods to VecDBServer will
// result in compilation errors.
type UnsafeVecDBServer interface {
	mustEmbedUnimplementedVecDBServer()
}

func RegisterVecDBServer(s grpc.ServiceRegistrar, srv VecDBServer) {
	// If the following call pancis, it indicates UnimplementedVecDBServer was
	// embedded by pointer and is nil.  This will cause panics if an
	// unimplemented method is ever invoked, so we test this at initialization
	// time to prevent it from happening at runtime later due to I/O.
	if t, ok := srv.(interface{ testEmbeddedByValue() }); ok {
		t.testEmbeddedByValue()
	}
	s.RegisterService(&VecDB_ServiceDesc, srv)
}

func _VecDB_Execute_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(VecDBServer).Execute(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: VecDB_Execute_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(VecDBServer).Execute(ctx, req.(*QueryRequest))
	}
	return interceptor(ctx, in, info, handler)
}

// VecDB_ServiceDesc is the grpc.ServiceDesc for VecDB service.
// It's only intended for direct use with grpc.RegisterService,
// and not to be introspected or modified (even as a copy)
var VecDB_ServiceDesc = grpc.ServiceDesc{
	ServiceName: "vecdb.VecDB",
	HandlerType: (*VecDBServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Execute",
			Handler:    _VecDB_Execute_Handler,
		},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "proto/vecdb.proto",
}
