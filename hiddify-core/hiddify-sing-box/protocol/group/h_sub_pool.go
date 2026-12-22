package group

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/interrupt"
	"github.com/sagernet/sing-box/common/sniff"
	"github.com/sagernet/sing-box/common/urltest"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/common/bufio"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
)

const (
	defaultSubPoolFailoverTimeout = time.Second
	defaultSubPoolProbeInterval   = 10 * time.Second
	subPoolDegradedProbeInterval  = 3 * time.Second
	subPoolCooldownDuration       = 10 * time.Second
	subPoolFirstPayloadWait       = 200 * time.Millisecond
	subPoolMaxReplayBytes         = 16 * 1024
)

var defaultSubPoolProbeURLs = []string{
	"http://cp.cloudflare.com/",
	"http://connectivitycheck.gstatic.com/generate_204",
	"http://captive.apple.com/hotspot-detect.html",
}

func RegisterSubPool(registry *outbound.Registry) {
	outbound.Register[option.SubPoolOutboundOptions](registry, C.TypeSubPool, NewSubPool)
}

var (
	_ adapter.OutboundGroup              = (*SubPool)(nil)
	_ adapter.PerConnectionOutboundGroup = (*SubPool)(nil)
	_ adapter.Referrer                   = (*SubPool)(nil)
	_ adapter.ConnectionHandler          = (*SubPool)(nil)
)

type subPoolSlot struct {
	index         int
	tag           string
	outbound      adapter.Outbound
	transport     *http.Transport
	client        *http.Client
	healthy       atomic.Bool
	lastRTTMs     atomic.Int64
	cooldownUntil atomic.Int64
	lastProbeAt   atomic.Int64
}

func (sl *subPoolSlot) inCooldown(nowMs int64) bool {
	return sl.cooldownUntil.Load() > nowMs
}

func (sl *subPoolSlot) markHealthy(rtt time.Duration) {
	sl.healthy.Store(true)
	sl.cooldownUntil.Store(0)
	ms := rtt.Milliseconds()
	if ms <= 0 {
		ms = 1
	}
	sl.lastRTTMs.Store(ms)
	sl.lastProbeAt.Store(time.Now().UnixMilli())
}

func (sl *subPoolSlot) markFailed(cooldown time.Duration) {
	sl.healthy.Store(false)
	sl.cooldownUntil.Store(time.Now().Add(cooldown).UnixMilli())
	sl.lastProbeAt.Store(time.Now().UnixMilli())
}

// SubPool keeps up to 3 subscription outbounds warm simultaneously and fails over within
// failoverTimeout (default 1s) whenever the active subscription fails to connect or stalls
// without returning a first response byte. Once the first byte arrives, traffic streams
// directly at full native sing-box speed with zero extra proxy hops.
type SubPool struct {
	outbound.Adapter
	ctx             context.Context
	outbound        adapter.OutboundManager
	connection      adapter.ConnectionManager
	logger          logger.ContextLogger
	history         *urltest.HistoryStorage
	tags            []string
	failoverTimeout time.Duration
	probeInterval   time.Duration
	probeURLs       []string

	slots          []*subPoolSlot
	activeIdx      atomic.Int32
	interruptGroup *interrupt.Group

	reprobeCh chan struct{}
	closeCh   chan struct{}
	closeOnce sync.Once
}

func NewSubPool(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.SubPoolOutboundOptions) (adapter.Outbound, error) {
	if len(options.Outbounds) == 0 {
		return nil, E.New("sub-pool: missing outbounds")
	}
	failoverTimeout := time.Duration(options.FailoverTimeout)
	if failoverTimeout <= 0 {
		failoverTimeout = defaultSubPoolFailoverTimeout
	}
	probeInterval := time.Duration(options.ProbeInterval)
	if probeInterval <= 0 {
		probeInterval = defaultSubPoolProbeInterval
	}
	probeURLs := make([]string, 0, len(options.ProbeURLs))
	for _, u := range options.ProbeURLs {
		u = strings.TrimSpace(u)
		if u != "" {
			probeURLs = append(probeURLs, u)
		}
	}
	if len(probeURLs) == 0 {
		probeURLs = append([]string(nil), defaultSubPoolProbeURLs...)
	}

	return &SubPool{
		Adapter:         outbound.NewAdapter(C.TypeSubPool, tag, []string{N.NetworkTCP, N.NetworkUDP}, options.Outbounds),
		ctx:             ctx,
		outbound:        service.FromContext[adapter.OutboundManager](ctx),
		connection:      service.FromContext[adapter.ConnectionManager](ctx),
		logger:          logger,
		history:         service.PtrFromContext[urltest.HistoryStorage](ctx),
		tags:            options.Outbounds,
		failoverTimeout: failoverTimeout,
		probeInterval:   probeInterval,
		probeURLs:       probeURLs,
		interruptGroup:  interrupt.NewGroup(),
		reprobeCh:       make(chan struct{}, 1),
		closeCh:         make(chan struct{}),
	}, nil
}

func (s *SubPool) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	switch stage {
	case adapter.StartStateStart:
		s.slots = make([]*subPoolSlot, 0, len(s.tags))
		for i, tag := range s.tags {
			detour, loaded := s.outbound.Outbound(tag)
			if !loaded {
				return E.New("sub-pool: outbound ", i, " not found: ", tag)
			}
			slot := &subPoolSlot{
				index:    i,
				tag:      tag,
				outbound: detour,
			}
			// Optimistically healthy until the initial warm probe completes.
			slot.healthy.Store(true)
			slot.lastRTTMs.Store(int64(i+1) * 50)
			slot.transport = &http.Transport{
				MaxIdleConns:          2,
				MaxIdleConnsPerHost:   2,
				IdleConnTimeout:       60 * time.Second,
				DisableCompression:    true,
				ResponseHeaderTimeout: max(s.failoverTimeout*2, 2*time.Second),
				DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
					return detour.DialContext(dctx, network, M.ParseSocksaddr(addr))
				},
			}
			slot.client = &http.Client{
				Transport: slot.transport,
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			}
			s.slots = append(s.slots, slot)
		}
		s.activeIdx.Store(0)
	case adapter.StartStatePostStart:
		if scope != nil {
			scope.Add(s.Close)
		}
		go s.warmLoop()
	}
	return nil
}

func (s *SubPool) Close() error {
	s.closeOnce.Do(func() {
		close(s.closeCh)
		for _, slot := range s.slots {
			if slot.transport != nil {
				slot.transport.CloseIdleConnections()
			}
		}
	})
	return nil
}

func (s *SubPool) SelectsPerConnection() {}

func (s *SubPool) Now() string {
	idx := int(s.activeIdx.Load())
	if idx >= 0 && idx < len(s.slots) {
		return s.slots[idx].tag
	}
	if len(s.tags) > 0 {
		return s.tags[0]
	}
	return ""
}

func (s *SubPool) All() []string {
	return s.tags
}

// References returns all subscription slots so monitoring and keep-top keep every standby
// subscription awake and continuously ready.
func (s *SubPool) References() []string {
	return s.tags
}

func (s *SubPool) Selected(network string) adapter.Outbound {
	idx := int(s.activeIdx.Load())
	if idx >= 0 && idx < len(s.slots) {
		return s.slots[idx].outbound
	}
	if len(s.slots) > 0 {
		return s.slots[0].outbound
	}
	return nil
}

func (s *SubPool) AttachConnection(closer io.Closer) func() {
	return s.interruptGroup.Add(closer, true)
}

func (s *SubPool) triggerReprobe() {
	select {
	case s.reprobeCh <- struct{}{}:
	default:
	}
}

func (s *SubPool) promote(idx int, rtt time.Duration, reason string) {
	if idx < 0 || idx >= len(s.slots) {
		return
	}
	slot := s.slots[idx]
	if rtt > 0 {
		slot.markHealthy(rtt)
	} else {
		slot.healthy.Store(true)
		slot.cooldownUntil.Store(0)
	}
	prev := int(s.activeIdx.Swap(int32(idx)))
	if prev != idx {
		prevTag := ""
		if prev >= 0 && prev < len(s.slots) {
			prevTag = s.slots[prev].tag
		}
		s.logger.Info("sub-pool: switched active subscription ", prevTag, " -> ", slot.tag, " (", reason, ")")
		if s.history != nil {
			s.history.NotifyUpdated()
		}
	}
}

// candidates returns slots ordered for a connection: active slot first (if healthy and not in
// cooldown), then healthy standby slots sorted by lowest RTT, then cooled-down slots last.
func (s *SubPool) candidates() []*subPoolSlot {
	n := len(s.slots)
	if n == 0 {
		return nil
	}
	nowMs := time.Now().UnixMilli()
	active := int(s.activeIdx.Load())
	if active < 0 || active >= n {
		active = 0
	}

	var primary []*subPoolSlot
	var standbys []*subPoolSlot
	var cooled []*subPoolSlot

	for i, sl := range s.slots {
		if sl.inCooldown(nowMs) || !sl.healthy.Load() {
			cooled = append(cooled, sl)
			continue
		}
		if i == active {
			primary = append(primary, sl)
		} else {
			standbys = append(standbys, sl)
		}
	}

	sort.Slice(standbys, func(i, j int) bool {
		return standbys[i].lastRTTMs.Load() < standbys[j].lastRTTMs.Load()
	})
	sort.Slice(cooled, func(i, j int) bool {
		return cooled[i].cooldownUntil.Load() < cooled[j].cooldownUntil.Load()
	})

	out := make([]*subPoolSlot, 0, n)
	out = append(out, primary...)
	out = append(out, standbys...)
	out = append(out, cooled...)
	return out
}

func (s *SubPool) warmLoop() {
	// Immediate warm-up of all subscriptions in parallel on startup.
	s.probeAll()

	for {
		interval := s.probeInterval
		if s.anyDegraded() && subPoolDegradedProbeInterval < interval {
			interval = subPoolDegradedProbeInterval
		}
		timer := time.NewTimer(interval)
		select {
		case <-s.closeCh:
			timer.Stop()
			return
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-s.reprobeCh:
			timer.Stop()
			s.probeAll()
		case <-timer.C:
			s.probeAll()
		}
	}
}

func (s *SubPool) anyDegraded() bool {
	nowMs := time.Now().UnixMilli()
	for _, sl := range s.slots {
		if !sl.healthy.Load() || sl.inCooldown(nowMs) {
			return true
		}
	}
	return false
}

func (s *SubPool) probeAll() {
	if len(s.slots) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, slot := range s.slots {
		wg.Add(1)
		go func(sl *subPoolSlot) {
			defer wg.Done()
			s.probeSlot(sl)
		}(slot)
	}
	wg.Wait()

	// If the active subscription is currently unhealthy or exceeded the failover threshold
	// while a standby subscription is healthy and fast, proactively switch.
	active := int(s.activeIdx.Load())
	if active < 0 || active >= len(s.slots) {
		active = 0
	}
	cur := s.slots[active]
	if !cur.healthy.Load() || cur.lastRTTMs.Load() > s.failoverTimeout.Milliseconds() {
		bestIdx := -1
		var bestRTT int64
		for i, sl := range s.slots {
			if !sl.healthy.Load() {
				continue
			}
			rtt := sl.lastRTTMs.Load()
			if bestIdx == -1 || rtt < bestRTT {
				bestIdx = i
				bestRTT = rtt
			}
		}
		if bestIdx != -1 && bestIdx != active {
			s.promote(bestIdx, time.Duration(bestRTT)*time.Millisecond, "warm probe failover")
		}
	}
}

func (s *SubPool) probeSlot(sl *subPoolSlot) {
	probeTimeout := max(s.failoverTimeout*2, 2*time.Second)
	for _, probeURL := range s.probeURLs {
		select {
		case <-s.closeCh:
			return
		case <-s.ctx.Done():
			return
		default:
		}
		pctx, cancel := context.WithTimeout(s.ctx, probeTimeout)
		req, err := http.NewRequestWithContext(pctx, http.MethodHead, probeURL, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", C.DefaultBrowserAgent)
		start := time.Now()
		resp, err := sl.client.Do(req)
		rtt := time.Since(start)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancel()
			if rtt <= s.failoverTimeout {
				sl.markHealthy(rtt)
			} else {
				// Responded, but slower than failover threshold: keep reachable with high RTT,
				// mark healthy only if no other fast option exists.
				sl.healthy.Store(true)
				sl.lastRTTMs.Store(rtt.Milliseconds())
				sl.lastProbeAt.Store(time.Now().UnixMilli())
			}
			return
		}
		cancel()
	}
	sl.markFailed(subPoolCooldownDuration)
}

func (s *SubPool) dialSlot(ctx context.Context, sl *subPoolSlot, network string, destination M.Socksaddr) (net.Conn, time.Duration, error) {
	dialCtx, cancel := context.WithTimeout(ctx, s.failoverTimeout)
	defer cancel()
	start := time.Now()
	conn, err := sl.outbound.DialContext(dialCtx, network, destination)
	return conn, time.Since(start), err
}

func (s *SubPool) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	candidates := s.candidates()
	var errs []error
	for _, sl := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		conn, rtt, err := s.dialSlot(ctx, sl, network, destination)
		if err == nil {
			s.promote(sl.index, rtt, "dial failover")
			return s.interruptGroup.NewConn(conn, interrupt.IsExternalConnectionFromContext(ctx)), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.logger.DebugContext(ctx, "sub-pool: dial failed on ", sl.tag, " (", rtt.Round(time.Millisecond), "): ", err)
		sl.markFailed(subPoolCooldownDuration)
		s.triggerReprobe()
		errs = append(errs, E.Cause(err, sl.tag))
	}
	return nil, E.Errors(errs...)
}

func (s *SubPool) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	candidates := s.candidates()
	var errs []error
	for _, sl := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dialCtx, cancel := context.WithTimeout(ctx, s.failoverTimeout)
		start := time.Now()
		conn, err := sl.outbound.ListenPacket(dialCtx, destination)
		rtt := time.Since(start)
		cancel()
		if err == nil {
			s.promote(sl.index, rtt, "udp failover")
			return s.interruptGroup.NewPacketConn(conn, interrupt.IsExternalConnectionFromContext(ctx)), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.logger.DebugContext(ctx, "sub-pool: udp listen failed on ", sl.tag, ": ", err)
		sl.markFailed(subPoolCooldownDuration)
		s.triggerReprobe()
		errs = append(errs, E.Cause(err, sl.tag))
	}
	return nil, E.Errors(errs...)
}

func (s *SubPool) NewConnection(ctx context.Context, conn net.Conn, metadata adapter.InboundContext, onClose N.CloseHandlerFunc) {
	if len(s.slots) == 1 && s.connection != nil {
		metadata.SetRealOutbound(s.slots[0].tag)
		s.connection.NewConnection(ctx, s.slots[0].outbound, conn, metadata, onClose)
		return
	}

	ctx = adapter.WithContext(ctx, &metadata)
	candidates := s.candidates()

	var (
		remoteConn net.Conn
		chosenIdx  int
		dialErrs   []error
	)
	for i, sl := range candidates {
		if ctx.Err() != nil {
			N.CloseOnHandshakeFailure(conn, onClose, ctx.Err())
			return
		}
		rc, rtt, err := s.dialSlot(ctx, sl, N.NetworkTCP, metadata.Destination)
		if err == nil {
			remoteConn = rc
			chosenIdx = i
			s.promote(sl.index, rtt, "tcp dial")
			break
		}
		if ctx.Err() != nil {
			N.CloseOnHandshakeFailure(conn, onClose, ctx.Err())
			return
		}
		s.logger.InfoContext(ctx, "sub-pool: dial timeout/error on ", sl.tag, " (", rtt.Round(time.Millisecond), "): ", err)
		sl.markFailed(subPoolCooldownDuration)
		s.triggerReprobe()
		dialErrs = append(dialErrs, E.Cause(err, sl.tag))
	}
	if remoteConn == nil {
		err := E.Cause(E.Errors(dialErrs...), "sub-pool: all subscriptions failed to dial ", metadata.Destination)
		N.CloseOnHandshakeFailure(conn, onClose, err)
		s.logger.ErrorContext(ctx, err)
		return
	}

	if err := N.ReportConnHandshakeSuccess(conn, remoteConn); err != nil {
		_ = remoteConn.Close()
		N.CloseOnHandshakeFailure(conn, onClose, E.Cause(err, "report handshake success"))
		return
	}

	// If there are backup candidates left and this is not a server-speaks-first protocol,
	// apply the 1-second first-response watchdog with transparent replay for TLS/HTTP handshakes.
	remaining := candidates[chosenIdx+1:]
	if len(remaining) > 0 && !sniff.Skip(&metadata) {
		firstReq, gotReq, reqErr := readInitialClientPayload(conn, subPoolFirstPayloadWait)
		if reqErr != nil {
			_ = remoteConn.Close()
			if onClose != nil {
				onClose(reqErr)
			}
			common.Close(conn)
			return
		}
		if gotReq && len(firstReq) > 0 {
			replayable := isReplayableInitialPayload(firstReq)
			firstResp, respRTT, err := exchangeFirstResponse(remoteConn, firstReq, s.failoverTimeout)
			if err == nil {
				s.promote(candidates[chosenIdx].index, respRTT, "first-byte ok")
				if _, werr := conn.Write(firstResp); werr != nil {
					_ = remoteConn.Close()
					if onClose != nil {
						onClose(werr)
					}
					common.Close(conn)
					return
				}
				s.pipeFullSpeed(ctx, conn, remoteConn, candidates[chosenIdx].tag, &metadata, onClose)
				return
			}

			// First subscription stalled (> failoverTimeout) or failed before sending a single byte.
			_ = remoteConn.Close()
			failedSlot := candidates[chosenIdx]
			s.logger.InfoContext(ctx, "sub-pool: no response within ", s.failoverTimeout, " from ", failedSlot.tag, ", failing over: ", err)
			failedSlot.markFailed(subPoolCooldownDuration)
			s.triggerReprobe()

			if !replayable {
				if onClose != nil {
					onClose(err)
				}
				common.Close(conn)
				return
			}

			// Transparently replay the initial TLS ClientHello / idempotent HTTP request on standby slots.
			var lastErr error = err
			for _, backup := range remaining {
				if ctx.Err() != nil {
					lastErr = ctx.Err()
					break
				}
				brc, _, derr := s.dialSlot(ctx, backup, N.NetworkTCP, metadata.Destination)
				if derr != nil {
					backup.markFailed(subPoolCooldownDuration)
					lastErr = E.Cause(derr, backup.tag)
					continue
				}
				bresp, brtt, rerr := exchangeFirstResponse(brc, firstReq, s.failoverTimeout)
				if rerr != nil {
					_ = brc.Close()
					backup.markFailed(subPoolCooldownDuration)
					lastErr = E.Cause(rerr, backup.tag)
					continue
				}
				s.promote(backup.index, brtt, "1s response failover")
				if _, werr := conn.Write(bresp); werr != nil {
					_ = brc.Close()
					if onClose != nil {
						onClose(werr)
					}
					common.Close(conn)
					return
				}
				s.pipeFullSpeed(ctx, conn, brc, backup.tag, &metadata, onClose)
				return
			}
			if onClose != nil {
				onClose(lastErr)
			}
			common.Close(conn)
			return
		}
	}

	s.pipeFullSpeed(ctx, conn, remoteConn, candidates[chosenIdx].tag, &metadata, onClose)
}

func (s *SubPool) pipeFullSpeed(ctx context.Context, clientConn net.Conn, remoteConn net.Conn, slotTag string, metadata *adapter.InboundContext, onClose N.CloseHandlerFunc) {
	metadata.SetRealOutbound(slotTag)
	remoteConn = s.interruptGroup.NewConn(remoteConn, interrupt.IsExternalConnectionFromContext(ctx))
	var done atomic.Bool
	go s.copyDirection(ctx, clientConn, remoteConn, &done, onClose)
	go s.copyDirection(ctx, remoteConn, clientConn, &done, onClose)
}

func (s *SubPool) copyDirection(ctx context.Context, source net.Conn, destination net.Conn, done *atomic.Bool, onClose N.CloseHandlerFunc) {
	_, err := bufio.CopyWithIncreateBuffer(destination, source, bufio.DefaultIncreaseBufferAfter, bufio.DefaultBatchSize)
	if err != nil {
		common.Close(source, destination)
	} else {
		destinationWriter, _ := N.UnwrapCountWriter(destination, nil)
		duplexDst, isDuplex := N.UnwrapWriter(destinationWriter).(N.WriteCloser)
		if isDuplex {
			if cerr := duplexDst.CloseWrite(); cerr != nil {
				common.Close(source, destination)
			}
		} else {
			_ = destination.Close()
		}
	}
	if done.Swap(true) {
		if onClose != nil {
			onClose(err)
		}
		common.Close(source, destination)
	}
}

// readInitialClientPayload reads the client's first packet if sent within wait; returns
// (nil, false, nil) on timeout (server-speaks-first protocols like SSH/SMTP).
func readInitialClientPayload(conn net.Conn, wait time.Duration) ([]byte, bool, error) {
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, subPoolMaxReplayBytes)
	n, err := conn.Read(buf)
	_ = conn.SetReadDeadline(time.Time{})
	if n > 0 {
		return buf[:n], true, nil
	}
	if err != nil {
		if E.IsTimeout(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return nil, false, nil
}

// isReplayableInitialPayload checks whether the first client packet is safe to replay on a
// standby subscription when the active subscription returned zero bytes (TLS ClientHello or
// idempotent HTTP request).
func isReplayableInitialPayload(p []byte) bool {
	if len(p) >= 3 && p[0] == 0x16 && p[1] == 0x03 {
		return true // TLS Handshake (ClientHello)
	}
	for _, prefix := range [][]byte{
		[]byte("GET "),
		[]byte("HEAD "),
		[]byte("OPTIONS "),
		[]byte("CONNECT "),
	} {
		if bytes.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// exchangeFirstResponse writes payload to remoteConn and waits at most timeout for the first
// response chunk. Uses both SetDeadline and an explicit timer-guarded goroutine so transports
// that ignore SetReadDeadline still abort cleanly at exact timeout.
func exchangeFirstResponse(remoteConn net.Conn, payload []byte, timeout time.Duration) ([]byte, time.Duration, error) {
	start := time.Now()
	deadline := start.Add(timeout)
	_ = remoteConn.SetWriteDeadline(deadline)
	if _, err := remoteConn.Write(payload); err != nil {
		return nil, time.Since(start), err
	}
	_ = remoteConn.SetWriteDeadline(time.Time{})

	type readResult struct {
		data []byte
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		_ = remoteConn.SetReadDeadline(deadline)
		buf := make([]byte, 16*1024)
		n, err := remoteConn.Read(buf)
		_ = remoteConn.SetReadDeadline(time.Time{})
		if n > 0 {
			ch <- readResult{data: buf[:n], err: nil}
			return
		}
		if err == nil {
			err = io.EOF
		}
		ch <- readResult{err: err}
	}()

	remaining := time.Until(deadline)
	if remaining < 50*time.Millisecond {
		remaining = 50 * time.Millisecond
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()

	select {
	case res := <-ch:
		return res.data, time.Since(start), res.err
	case <-timer.C:
		// Force-close to unblock any transport that ignored SetReadDeadline.
		_ = remoteConn.Close()
		return nil, time.Since(start), context.DeadlineExceeded
	}
}
