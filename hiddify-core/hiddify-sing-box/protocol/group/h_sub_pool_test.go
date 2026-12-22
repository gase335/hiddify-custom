package group

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/interrupt"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type fakePoolOutbound struct {
	outbound.Adapter
	dialFn func(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error)
}

func (f *fakePoolOutbound) DialContext(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
	return f.dialFn(ctx, network, dest)
}

func (f *fakePoolOutbound) ListenPacket(ctx context.Context, dest M.Socksaddr) (net.PacketConn, error) {
	return nil, errors.New("unsupported")
}

func newTestSubPool(t *testing.T, timeout time.Duration, members []*fakePoolOutbound) *SubPool {
	t.Helper()
	tags := make([]string, len(members))
	for i, m := range members {
		tags[i] = m.Tag()
	}
	p := &SubPool{
		Adapter:         outbound.NewAdapter("sub-pool", "pool-auto", []string{N.NetworkTCP, N.NetworkUDP}, tags),
		ctx:             context.Background(),
		logger:          log.NewNOPFactory().Logger(),
		tags:            tags,
		failoverTimeout: timeout,
		probeInterval:   time.Hour,
		interruptGroup:  interrupt.NewGroup(),
		reprobeCh:       make(chan struct{}, 1),
		closeCh:         make(chan struct{}),
	}
	for i, m := range members {
		sl := &subPoolSlot{index: i, tag: m.Tag(), outbound: m}
		sl.healthy.Store(true)
		sl.lastRTTMs.Store(int64(i+1) * 20)
		p.slots = append(p.slots, sl)
	}
	p.activeIdx.Store(0)
	return p
}

func TestSubPoolDialFailover(t *testing.T) {
	slow := &fakePoolOutbound{
		Adapter: outbound.NewAdapter("direct", "sub-1", []string{N.NetworkTCP}, nil),
		dialFn: func(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	fast := &fakePoolOutbound{
		Adapter: outbound.NewAdapter("direct", "sub-2", []string{N.NetworkTCP}, nil),
		dialFn: func(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
			c1, c2 := net.Pipe()
			_ = c2.Close()
			return c1, nil
		},
	}

	pool := newTestSubPool(t, 120*time.Millisecond, []*fakePoolOutbound{slow, fast})
	defer pool.Close()

	start := time.Now()
	conn, err := pool.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr("example.com:443"))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("expected failover to succeed, got %v", err)
	}
	_ = conn.Close()
	if pool.Now() != "sub-2" {
		t.Fatalf("expected active subscription to become sub-2, got %s", pool.Now())
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("failover took too long: %v", elapsed)
	}
}

func TestSubPoolFirstResponseReplayFailover(t *testing.T) {
	// Sub 1 accepts TCP immediately (like a 0-RTT VLESS proxy) then hangs without sending any response byte.
	stalled := &fakePoolOutbound{
		Adapter: outbound.NewAdapter("direct", "sub-1", []string{N.NetworkTCP}, nil),
		dialFn: func(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			go func() {
				buf := make([]byte, 256)
				_, _ = serverSide.Read(buf) // consumes ClientHello then hangs silently
				time.Sleep(5 * time.Second)
				_ = serverSide.Close()
			}()
			return clientSide, nil
		},
	}
	// Sub 2 responds cleanly to the replayed TLS ClientHello.
	live := &fakePoolOutbound{
		Adapter: outbound.NewAdapter("direct", "sub-2", []string{N.NetworkTCP}, nil),
		dialFn: func(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
			clientSide, serverSide := net.Pipe()
			go func() {
				defer serverSide.Close()
				buf := make([]byte, 256)
				n, err := serverSide.Read(buf)
				if err != nil || n == 0 {
					return
				}
				_, _ = serverSide.Write([]byte("SERVER_HELLO_OK"))
				_, _ = io.Copy(serverSide, serverSide)
			}()
			return clientSide, nil
		},
	}

	pool := newTestSubPool(t, 150*time.Millisecond, []*fakePoolOutbound{stalled, live})
	defer pool.Close()

	appConn, poolSide := net.Pipe()
	defer appConn.Close()

	done := make(chan struct{})
	go pool.NewConnection(context.Background(), poolSide, adapter.InboundContext{
		Destination: M.ParseSocksaddr("example.com:443"),
	}, func(error) {
		close(done)
	})

	// Send a TLS ClientHello (0x16 0x03 ...)
	tlsHello := []byte{0x16, 0x03, 0x01, 0x00, 0x05, 'h', 'e', 'l', 'l', 'o'}
	if _, err := appConn.Write(tlsHello); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	resp := make([]byte, 64)
	_ = appConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := appConn.Read(resp)
	if err != nil {
		t.Fatalf("expected replayed response from sub-2, got err=%v", err)
	}
	if !bytes.Equal(resp[:n], []byte("SERVER_HELLO_OK")) {
		t.Fatalf("unexpected response %q", string(resp[:n]))
	}
	if pool.Now() != "sub-2" {
		t.Fatalf("expected active subscription to become sub-2, got %s", pool.Now())
	}
	_ = appConn.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
}

func TestSubPoolOptionsDefaults(t *testing.T) {
	opts := option.SubPoolOutboundOptions{
		Outbounds:       []string{"a", "b"},
		FailoverTimeout: badoption.Duration(time.Second),
	}
	if time.Duration(opts.FailoverTimeout) != time.Second {
		t.Fatalf("unexpected timeout")
	}
}
