// Modified for wkim: relocated pinned WuKongIM Go imports.
package binding

import "github.com/godeps/wkim/pkg/gateway"

const DefaultWSPath = ""

func listener(name, network, address, transport, protocol string) gateway.ListenerOptions {
	return gateway.ListenerOptions{
		Name:      name,
		Network:   network,
		Address:   address,
		Transport: transport,
		Protocol:  protocol,
	}
}
