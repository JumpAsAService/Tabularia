package api

import (
	"net/netip"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/egress"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/mlflowconn"
)

// The tests of this package serve MLflow and Kafka from a local port: the loopback is allowed to
// the connections' clients here, nothing else (the rule is tested in mlflowconn and kafkaconn).
func init() {
	loopback := func(a netip.Addr) bool { return !a.Unmap().IsLoopback() && egress.Forbidden(a) }
	mlflowconn.ForbiddenAddress = loopback
	kafkaconn.ForbiddenAddress = loopback
}
