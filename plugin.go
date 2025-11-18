package main

import (
	"log"

	"go.rpcplugin.org/rpcplugin"
	"google.golang.org/grpc"

	"github.com/apparentlymart/terraform-provider-alloc/internal/alloc"
	"github.com/apparentlymart/terraform-provider-alloc/internal/tfplugin6"
)

// protocolVersion1 is an implementation of rpcplugin.ServerVersion that implements
// protocol version 6.
type protocolVersion6 struct {
	logger *log.Logger
}

// protocolVersion1 must implement the rpcplugin.ServerVersion interface
var _ rpcplugin.ServerVersion = protocolVersion6{}

func (p protocolVersion6) RegisterServer(server *grpc.Server) error {
	tfplugin6.RegisterProviderServer(server, alloc.NewProvider(p.logger))
	return nil
}
