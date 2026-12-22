package config

import (
	"context"
	"fmt"
	"strings"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

const maxSubscriptionPoolSlots = 3

// buildSubscriptionPoolOutbounds loads up to 3 subscription profiles into isolated per-subscription
// lowest-delay groups and fronts them with a SubPool ("pool-auto") outbound that keeps standby
// subscriptions warm and fails over within FailoverTimeoutMs (default 1000ms).
func buildSubscriptionPoolOutbounds(
	ctx context.Context,
	options *option.Options,
	opt *HiddifyOptions,
	staticIPs *map[string][]string,
) (bool, error) {
	pool := opt.SubscriptionPool
	if !pool.Enabled || len(pool.ProfilePaths) == 0 {
		return false, nil
	}

	type slotSource struct {
		path string
		name string
	}
	seenPaths := make(map[string]bool, maxSubscriptionPoolSlots)
	sources := make([]slotSource, 0, maxSubscriptionPoolSlots)
	for i, p := range pool.ProfilePaths {
		p = strings.TrimSpace(p)
		if p == "" || seenPaths[p] {
			continue
		}
		seenPaths[p] = true
		name := ""
		if i < len(pool.ProfileNames) {
			name = strings.TrimSpace(pool.ProfileNames[i])
		}
		sources = append(sources, slotSource{path: p, name: name})
		if len(sources) >= maxSubscriptionPoolSlots {
			break
		}
	}
	if len(sources) == 0 {
		return false, nil
	}

	OutboundMainDetour = OutboundSelectTag
	OutboundWARPConfigDetour = OutboundDirectFragmentTag

	var (
		allOutbounds    []option.Outbound
		allEndpoints    []option.Endpoint
		allMemberTags   []string
		slotGroupTags   []string
		slotGroups      []option.Outbound
		chainPsiphon    = chainUsesPsiphon(opt)
		keptPsiphon     = ""
		removedPsiphon  = map[string]bool{}
	)

	for slotIdx, src := range sources {
		slotInput, err := readPoolSlotOptions(ctx, src.path, opt)
		if err != nil {
			fmt.Printf("[SubscriptionPool] skipping slot %d (%s): %v\n", slotIdx+1, src.path, err)
			continue
		}

		prefix := fmt.Sprintf("P%d · ", slotIdx+1)
		tagMap := make(map[string]string, len(slotInput.Outbounds)+len(slotInput.Endpoints))
		for _, out := range slotInput.Outbounds {
			if out.Tag == "" || contains(PredefinedOutboundTags, out.Tag) || contains([]string{"direct", "bypass", "block"}, out.Tag) {
				continue
			}
			tagMap[out.Tag] = prefix + out.Tag
		}
		for _, end := range slotInput.Endpoints {
			if end.Tag == "" || contains(PredefinedOutboundTags, end.Tag) {
				continue
			}
			tagMap[end.Tag] = prefix + end.Tag
		}

		var slotTags []string
		for _, out := range slotInput.Outbounds {
			if contains(PredefinedOutboundTags, out.Tag) || isDNSOutbound(out) {
				continue
			}
			if mapped, ok := tagMap[out.Tag]; ok {
				out.Tag = mapped
			}
			remapInternalDetour(out.Options, tagMap)

			patched, err := patchOutbound(out, *opt, staticIPs)
			if err != nil {
				continue
			}
			out = *patched

			switch out.Type {
			case C.TypeBlock, C.TypeSelector, C.TypeURLTest, C.TypeCustom, C.TypeBalancer, C.TypeFallback, C.TypeSubPool:
				continue
			default:
				if contains([]string{"direct", "bypass", "block"}, out.Tag) {
					continue
				}
				if out.Type == C.TypePsiphon {
					if chainPsiphon || keptPsiphon != "" {
						removedPsiphon[out.Tag] = true
						continue
					}
					keptPsiphon = out.Tag
				}
				if !strings.Contains(out.Tag, "§hide§") {
					slotTags = append(slotTags, out.Tag)
					allMemberTags = append(allMemberTags, out.Tag)
				}
				allOutbounds = append(allOutbounds, out)
			}
		}

		for _, end := range slotInput.Endpoints {
			if contains(PredefinedOutboundTags, end.Tag) {
				continue
			}
			if mapped, ok := tagMap[end.Tag]; ok {
				end.Tag = mapped
			}
			remapInternalDetour(end.Options, tagMap)

			patched, err := patchEndpoint(&end, *opt, staticIPs)
			if err != nil {
				continue
			}
			if !strings.Contains(patched.Tag, "§hide§") {
				slotTags = append(slotTags, patched.Tag)
				allMemberTags = append(allMemberTags, patched.Tag)
			}
			allEndpoints = append(allEndpoints, *patched)
		}

		if len(slotTags) == 0 {
			continue
		}

		groupTag := formatPoolSlotGroupTag(slotIdx+1, src.name)
		slotGroup := option.Outbound{
			Type: C.TypeBalancer,
			Tag:  groupTag,
			Options: &option.BalancerOutboundOptions{
				Outbounds:                 slotTags,
				Strategy:                  "lowest-delay",
				DelayAcceptableRatio:      2,
				Tolerance:                 BalancerTolerance,
				ToleranceRatio:            BalancerToleranceRatio,
				InterruptExistConnections: false,
			},
		}
		slotGroups = append(slotGroups, slotGroup)
		slotGroupTags = append(slotGroupTags, groupTag)
	}

	if len(slotGroupTags) == 0 {
		return false, nil
	}

	redirectRemovedPsiphon(allOutbounds, allEndpoints, removedPsiphon, keptPsiphon)
	if err := setChainHop(opt, &allOutbounds, &allEndpoints); err != nil {
		return false, err
	}
	fitWireGuardInWireGuard(allEndpoints)
	warpBehindDetour(allOutbounds, allEndpoints)
	systemEngine := ""
	if opt.UseSystemTLSEngine == nil || *opt.UseSystemTLSEngine {
		systemEngine = usableTLSEngine()
	}
	chooseTLSEngines(allOutbounds, systemEngine)

	if len(opt.ConnectionTestUrls) == 0 {
		opt.ConnectionTestUrls = []string{opt.ConnectionTestUrl, "https://www.google.com/generate_204", "http://captive.apple.com/generate_204", "https://cp.cloudflare.com"}
		if isBlockedConnectionTestUrl(opt.ConnectionTestUrl) {
			opt.ConnectionTestUrls = []string{opt.ConnectionTestUrl}
		}
	}

	failoverMs := pool.FailoverTimeoutMs
	if failoverMs < 250 {
		failoverMs = 1000
	}
	probeSec := pool.ProbeIntervalSec
	if probeSec < 2 {
		probeSec = 10
	}

	poolAuto := option.Outbound{
		Type: C.TypeSubPool,
		Tag:  OutboundSubPoolTag,
		Options: &option.SubPoolOutboundOptions{
			Outbounds:       slotGroupTags,
			FailoverTimeout: badoption.Duration(time.Duration(failoverMs) * time.Millisecond),
			ProbeInterval:   badoption.Duration(time.Duration(probeSec) * time.Second),
			ProbeURLs:       opt.ConnectionTestUrls,
		},
	}

	selectorTags := make([]string, 0, 1+len(slotGroupTags)+len(allMemberTags))
	selectorTags = append(selectorTags, OutboundSubPoolTag)
	selectorTags = append(selectorTags, slotGroupTags...)
	selectorTags = append(selectorTags, allMemberTags...)

	selector := option.Outbound{
		Type: C.TypeSelector,
		Tag:  OutboundSelectTag,
		Options: &option.SelectorOutboundOptions{
			Outbounds:                 selectorTags,
			Default:                   OutboundSubPoolTag,
			InterruptExistConnections: true,
		},
	}

	built := make([]option.Outbound, 0, 2+len(slotGroups)+len(allOutbounds)+2)
	built = append(built, selector, poolAuto)
	built = append(built, slotGroups...)
	built = append(built, allOutbounds...)
	built = append(
		built,
		option.Outbound{
			Tag:     OutboundDirectTag,
			Type:    C.TypeDirect,
			Options: &option.DirectOutboundOptions{},
		},
		option.Outbound{
			Tag:  OutboundDirectFragmentTag,
			Type: C.TypeDirect,
			Options: &option.DirectOutboundOptions{
				DialerOptions: option.DialerOptions{
					AbstractDialerOptions: option.AbstractDialerOptions{
						TCPFastOpen: false,
					},
					TLSFragment: option.TLSFragmentOptions{
						Enabled: true,
						Size:    opt.TLSTricks.FragmentSize,
						Sleep:   opt.TLSTricks.FragmentSleep,
					},
				},
			},
		},
	)

	options.Endpoints = allEndpoints
	options.Outbounds = built
	return true, nil
}

func readPoolSlotOptions(ctx context.Context, path string, opt *HiddifyOptions) (*option.Options, error) {
	readOpt := &ReadOptions{Path: path}
	parsed, err := ReadSingOptions(ctx, readOpt)
	if err == nil && parsed != nil && (len(parsed.Outbounds) > 0 || len(parsed.Endpoints) > 0) {
		return parsed, nil
	}
	return ParseConfig(ctx, &ReadOptions{Path: path}, false, opt, false)
}

func remapInternalDetour(opts any, tagMap map[string]string) {
	wrapper, ok := opts.(option.DialerOptionsWrapper)
	if !ok {
		return
	}
	dialer := wrapper.TakeDialerOptions()
	if dialer.Detour == "" {
		return
	}
	if mapped, exists := tagMap[dialer.Detour]; exists {
		dialer.Detour = mapped
		wrapper.ReplaceDialerOptions(dialer)
	}
}

func formatPoolSlotGroupTag(index int, name string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(name, "§", ""))
	if len([]rune(clean)) > 24 {
		clean = string([]rune(clean)[:24])
	}
	if clean == "" {
		return fmt.Sprintf("Pool %d", index)
	}
	return fmt.Sprintf("Pool %d · %s", index, clean)
}
