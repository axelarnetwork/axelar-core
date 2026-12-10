package recoverylock

import (
	sdk "github.com/cosmos/cosmos-sdk/types"

	axelarnet "github.com/axelarnetwork/axelar-core/x/axelarnet/exported"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
)

// NexusRoute checks the effective Axelar source of a general message while
// preserving incoming routes and consensus delivery for other sources.
func (l *Lock) NexusRoute(next nexus.MessageRoute) nexus.MessageRoute {
	return func(ctx sdk.Context, routing nexus.RoutingContext, msg nexus.GeneralMessage) error {
		if l.active(ctx) {
			if l.cfg.isListed(routing.Sender) || l.cfg.isListed(routing.FeeGranter) {
				return lockedf("listed accounts cannot fund or route cross-chain messages")
			}
			if msg.Sender.Chain.Name.Equals(axelarnet.Axelarnet.Name) {
				sender, err := l.addr.StringToBytes(msg.Sender.Address)
				if err == nil && l.cfg.isListed(sender) {
					return lockedf("listed accounts cannot originate cross-chain messages")
				}
			}
		}
		return next(ctx, routing, msg)
	}
}
