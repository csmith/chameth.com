// Package temporal connects to the Temporal frontend over the tailnet.
package temporal

import (
	"context"
	"flag"

	"chameth.com/x/oidc"
	xtemporal "chameth.com/x/temporal"
	"go.temporal.io/sdk/client"
	"tailscale.com/tsnet"
)

var (
	address = flag.String(
		"temporal-address",
		"temporal.yak-wall.ts.net:7233",
		"Host and port of the Temporal frontend",
	)
	namespace = flag.String("temporal-namespace", "personal-prod", "Temporal namespace workflows run in")
	resource  = flag.String(
		"temporal-resource",
		"https://temporal.yak-wall.ts.net",
		"Resource identifier of the Temporal API, the audience of its tokens",
	)
)

// New returns a lazy client that dials the frontend through the tailnet. It
// connects on first use, so it can be created before the tailnet is up. With
// tokens, every call carries one of its access tokens.
func New(ts *tsnet.Server, tokens *oidc.ClientCredentials) (client.Client, error) {
	var token func(context.Context) (string, error)
	if tokens != nil {
		token = tokens.TokenFunc(*resource)
	}
	return client.NewLazyClient(xtemporal.ClientOptions(*address, *namespace, token, xtemporal.WithDialer(ts.Dial)))
}
