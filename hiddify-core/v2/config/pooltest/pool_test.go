package pooltest

import (
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

const testSingleProxyProfile = `{"outbounds":[{"type":"socks","tag":"proxy-1","server":"1.1.1.1","server_port":1080}]}`

func TestBuildSubscriptionPoolOutbounds(t *testing.T) {
	dir := t.TempDir()
	sub1 := filepath.Join(dir, "sub1.json")
	sub2 := filepath.Join(dir, "sub2.json")
	sub3 := filepath.Join(dir, "sub3.json")

	writeSub := func(path, tag, server string, port int) {
		t.Helper()
		body := `{"outbounds":[{"type":"socks","tag":"` + tag + `","server":"` + server + `","server_port":` + strconv.Itoa(port) + `}]}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSub(sub1, "eu-1", "1.1.1.1", 1080)
	writeSub(sub2, "us-1", "2.2.2.2", 1081)
	writeSub(sub3, "jp-1", "3.3.3.3", 1082)

	hopt := config.DefaultHiddifyOptions()
	hopt.SubscriptionPool = config.SubscriptionPoolOptions{
		Enabled:           true,
		ProfilePaths:      []string{sub1, sub2, sub3},
		ProfileNames:      []string{"Alpha", "Beta", "Gamma"},
		FailoverTimeoutMs: 1000,
		ProbeIntervalSec:  8,
	}

	opts, err := config.BuildConfig(libbox.BaseContext(nil), hopt, &config.ReadOptions{Path: sub1})
	if err != nil {
		t.Fatalf("BuildConfig with pool: %v", err)
	}

	var foundPool *option.SubPoolOutboundOptions
	var foundSelect *option.SelectorOutboundOptions
	for _, o := range opts.Outbounds {
		if o.Tag == config.OutboundSubPoolTag && o.Type == C.TypeSubPool {
			foundPool = o.Options.(*option.SubPoolOutboundOptions)
		}
		if o.Tag == config.OutboundSelectTag && o.Type == C.TypeSelector {
			foundSelect = o.Options.(*option.SelectorOutboundOptions)
		}
	}
	if foundPool == nil {
		t.Fatalf("missing %s outbound", config.OutboundSubPoolTag)
	}
	if len(foundPool.Outbounds) != 3 {
		t.Fatalf("expected 3 subscription slots, got %v", foundPool.Outbounds)
	}
	if time.Duration(foundPool.FailoverTimeout) != time.Second {
		t.Fatalf("expected 1s failover timeout, got %v", time.Duration(foundPool.FailoverTimeout))
	}
	if foundSelect == nil || foundSelect.Default != config.OutboundSubPoolTag {
		t.Fatalf("expected select default to be %s, got %+v", config.OutboundSubPoolTag, foundSelect)
	}
}

func TestDedicatedSocksServerInbound(t *testing.T) {
	ctx := libbox.BaseContext(nil)

	// No auth, custom LAN IP, open even in VPN (TUN) mode
	hopt := config.DefaultHiddifyOptions()
	hopt.EnableTun = true
	hopt.SocksServerEnabled = true
	hopt.SocksServerListen = "192.168.1.50"
	hopt.SocksServerPort = 10808
	opts, err := config.BuildConfig(ctx, hopt, &config.ReadOptions{Content: testSingleProxyProfile})
	if err != nil {
		t.Fatalf("BuildConfig socks no-auth: %v", err)
	}
	var socksOpt *option.SocksInboundOptions
	for _, inb := range opts.Inbounds {
		if inb.Type == C.TypeSOCKS {
			socksOpt = inb.Options.(*option.SocksInboundOptions)
		}
	}
	if socksOpt == nil {
		t.Fatal("dedicated socks inbound not opened in VPN mode")
	}
	if socksOpt.ListenPort != 10808 || len(socksOpt.Users) != 0 {
		t.Fatalf("unexpected socks inbound: %+v", socksOpt)
	}
	if netip.Addr(*socksOpt.Listen).String() != "192.168.1.50" {
		t.Fatalf("expected listen 192.168.1.50, got %s", netip.Addr(*socksOpt.Listen).String())
	}

	// Custom username & password + AllowLAN upgrades 127.0.0.1 to 0.0.0.0
	hopt2 := config.DefaultHiddifyOptions()
	hopt2.SocksServerEnabled = true
	hopt2.SocksServerListen = "127.0.0.1"
	hopt2.SocksServerPort = 10809
	hopt2.SocksServerAllowLAN = true
	hopt2.SocksServerUsername = "myuser"
	hopt2.SocksServerPassword = "mypass"
	opts2, err := config.BuildConfig(ctx, hopt2, &config.ReadOptions{Content: testSingleProxyProfile})
	if err != nil {
		t.Fatalf("BuildConfig socks auth+lan: %v", err)
	}
	var socksOpt2 *option.SocksInboundOptions
	for _, inb := range opts2.Inbounds {
		if inb.Type == C.TypeSOCKS {
			socksOpt2 = inb.Options.(*option.SocksInboundOptions)
		}
	}
	if socksOpt2 == nil || len(socksOpt2.Users) != 1 || socksOpt2.Users[0].Username != "myuser" || socksOpt2.Users[0].Password != "mypass" {
		t.Fatalf("unexpected socks auth inbound: %+v", socksOpt2)
	}
	if netip.Addr(*socksOpt2.Listen).String() != "0.0.0.0" {
		t.Fatalf("expected AllowLAN to bind 0.0.0.0, got %s", netip.Addr(*socksOpt2.Listen).String())
	}
}

func TestDedicatedHttpServerInbound(t *testing.T) {
	ctx := libbox.BaseContext(nil)

	// No auth, custom LAN IP, open alongside SOCKS5 in VPN (TUN) mode
	hopt := config.DefaultHiddifyOptions()
	hopt.EnableTun = true
	hopt.SocksServerEnabled = true
	hopt.SocksServerPort = 10808
	hopt.HttpServerEnabled = true
	hopt.HttpServerListen = "192.168.1.50"
	hopt.HttpServerPort = 10809
	opts, err := config.BuildConfig(ctx, hopt, &config.ReadOptions{Content: testSingleProxyProfile})
	if err != nil {
		t.Fatalf("BuildConfig http no-auth: %v", err)
	}
	var httpOpt *option.HTTPInboundOptions
	var socksFound bool
	for _, inb := range opts.Inbounds {
		if inb.Type == C.TypeHTTP {
			httpOpt = inb.Options.(*option.HTTPInboundOptions)
		}
		if inb.Type == C.TypeSOCKS {
			socksFound = true
		}
	}
	if !socksFound {
		t.Fatal("expected SOCKS5 inbound alongside HTTP inbound")
	}
	if httpOpt == nil {
		t.Fatal("dedicated http inbound not opened in VPN mode")
	}
	if httpOpt.ListenPort != 10809 || len(httpOpt.Users) != 0 {
		t.Fatalf("unexpected http inbound: %+v", httpOpt)
	}
	if netip.Addr(*httpOpt.Listen).String() != "192.168.1.50" {
		t.Fatalf("expected listen 192.168.1.50, got %s", netip.Addr(*httpOpt.Listen).String())
	}

	// Custom username & password + AllowLAN upgrades 127.0.0.1 to 0.0.0.0
	hopt2 := config.DefaultHiddifyOptions()
	hopt2.HttpServerEnabled = true
	hopt2.HttpServerListen = "127.0.0.1"
	hopt2.HttpServerPort = 18080
	hopt2.HttpServerAllowLAN = true
	hopt2.HttpServerUsername = "httpuser"
	hopt2.HttpServerPassword = "httppass"
	opts2, err := config.BuildConfig(ctx, hopt2, &config.ReadOptions{Content: testSingleProxyProfile})
	if err != nil {
		t.Fatalf("BuildConfig http auth+lan: %v", err)
	}
	var httpOpt2 *option.HTTPInboundOptions
	for _, inb := range opts2.Inbounds {
		if inb.Type == C.TypeHTTP {
			httpOpt2 = inb.Options.(*option.HTTPInboundOptions)
		}
	}
	if httpOpt2 == nil || len(httpOpt2.Users) != 1 || httpOpt2.Users[0].Username != "httpuser" || httpOpt2.Users[0].Password != "httppass" {
		t.Fatalf("unexpected http auth inbound: %+v", httpOpt2)
	}
	if netip.Addr(*httpOpt2.Listen).String() != "0.0.0.0" {
		t.Fatalf("expected AllowLAN to bind 0.0.0.0, got %s", netip.Addr(*httpOpt2.Listen).String())
	}
}
