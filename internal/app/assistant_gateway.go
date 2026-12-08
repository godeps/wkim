// Hobby extension to the pinned embedded server.
package app

import (
	"net/http"

	accessgateway "github.com/godeps/wkim/internal/access/gateway"
)

type AssistantGateway = accessgateway.AssistantGateway

func WithAssistantGateway(policy AssistantGateway) Option {
	return func(a *App) { a.assistantGateway = policy }
}

// PrivateAPIHandler gives the embedding host control over API ingress.
func (a *App) PrivateAPIHandler() http.Handler {
	if a.assistantGateway.PrivateAPI {
		if api, ok := a.api.(interface{ Handler() http.Handler }); ok {
			return api.Handler()
		}
	}
	return http.NotFoundHandler()
}

// GatewayListenerAddr returns the live listener's address, including its kernel-assigned port.
func (a *App) GatewayListenerAddr(name string) string {
	if runtime, ok := a.gateway.(startupGatewayRuntime); ok {
		return runtime.ListenerAddr(name)
	}
	return ""
}
