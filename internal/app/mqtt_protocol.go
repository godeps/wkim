// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	adapter "github.com/godeps/wkim/pkg/gateway/protocol/mqtt"
	wire "github.com/godeps/wkim/pkg/protocol/mqtt"
	"github.com/godeps/wkim/pkg/protocol/publication"
)

// newMQTTProtocol preserves inbound admission while reserving output headroom
// for six server identities, a subscription identifier and native expiry. Packet
// and peer bounds are unchanged; oversized properties fail without truncation.
func newMQTTProtocol(inbound wire.Limits) *adapter.Adapter {
	outbound := inbound
	outbound.MaxProperties = publication.MaxProperties + 8
	outbound.MaxPropertyBytes = 64 << 10
	return adapter.NewWithOutboundLimits(inbound, outbound)
}
