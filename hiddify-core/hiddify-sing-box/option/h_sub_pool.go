package option

import "github.com/sagernet/sing/common/json/badoption"

// SubPoolOutboundOptions configures a warm multi-subscription failover pool (up to 3 subscriptions).
// Standby subscriptions are kept warm in the background, and any dial or first-response stall
// exceeding FailoverTimeout (default 1s) immediately fails over to the next healthy subscription.
type SubPoolOutboundOptions struct {
	Outbounds       []string           `json:"outbounds"`
	FailoverTimeout badoption.Duration `json:"failover_timeout,omitempty"`
	ProbeInterval   badoption.Duration `json:"probe_interval,omitempty"`
	ProbeURLs       []string           `json:"probe_urls,omitempty"`
}
