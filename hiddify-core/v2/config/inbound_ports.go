package config

import (
	"net/netip"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing/common/auth"

	"github.com/hiddify/hiddify-core/v2/hutils"
)

// ProxyUser is the user name of the mixed port; its password is the proxy secret.
const ProxyUser = "hiddify"

// transparentPortsOpen says whether tproxy, redirect and direct open: they serve no app in VPN
// mode, and take no password, so there only while the VPN is shared (a Linux gateway).
func transparentPortsOpen(hopt *HiddifyOptions) bool {
	return !hopt.EnableTun || hopt.AllowConnectionFromLAN
}

// portEnabled says whether a port opens: set, and its switch on, or unset and on by default.
func portEnabled(enabled *bool, port uint16, byDefault bool) bool {
	if enabled == nil {
		return port > 0 && byDefault
	}
	return port > 0 && *enabled
}

// localPortOpen says whether this device's own proxy port (the mixed port, on loopback) opens: in
// proxy and system proxy mode; in VPN mode, where every app already goes through the TUN, only when
// the user asked for it.
func localPortOpen(hopt *HiddifyOptions) bool {
	return portEnabled(hopt.EnableMixedPort, hopt.MixedPort, true) && (!hopt.EnableTun || hopt.LocalProxyInVpn)
}

// localUsers are the users the local port asks for: none unless the user asked for auth, as
// browsers can not send a SOCKS5 password; and none as the system proxy, which can not pass one.
func localUsers(hopt *HiddifyOptions) []auth.User {
	if !hopt.LocalProxyAuth || hopt.SetSystemProxy {
		return nil
	}
	return proxyUsers(hopt.ProxyUsername, hopt.ProxySecret)
}

// secretUsers is kept for compatibility; defaults username to ProxyUser when secret is non-empty.
func secretUsers(secret string) []auth.User {
	return proxyUsers("", secret)
}

// proxyUsers returns the credential for mixed/LAN ports: nil when both username and password are
// empty; defaults username to ProxyUser ("hiddify") when only a password is set.
func proxyUsers(username, secret string) []auth.User {
	username = strings.TrimSpace(username)
	secret = strings.TrimSpace(secret)
	if username == "" && secret == "" {
		return nil
	}
	if username == "" {
		username = ProxyUser
	}
	return []auth.User{{Username: username, Password: secret}}
}

// customProxyUsers returns the exact custom credential for a dedicated proxy server (SOCKS5/HTTP),
// or nil when both username and password are empty (no authentication).
func customProxyUsers(username, password string) []auth.User {
	username = strings.TrimSpace(username)
	password = strings.TrimSpace(password)
	if username == "" && password == "" {
		return nil
	}
	return []auth.User{{Username: username, Password: password}}
}

// resolveServerListenAddr parses a custom listen IP, defaulting to 127.0.0.1 and upgrading loopback
// to 0.0.0.0 when allowLAN is enabled.
func resolveServerListenAddr(raw string, allowLAN bool) netip.Addr {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "127.0.0.1"
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		addr = netip.MustParseAddr("127.0.0.1")
	}
	if allowLAN && addr.IsLoopback() {
		addr = netip.MustParseAddr("0.0.0.0")
	}
	return addr
}

// socksServerListeners builds the dedicated SOCKS5 server listener(s) when enabled.
// Runs in all service modes (VPN, System Proxy, Proxy). Default listen IP is 127.0.0.1;
// when SocksServerAllowLAN is enabled and listen IP is loopback/empty, binds 0.0.0.0 so all
// devices on the local network can connect.
func socksServerListeners(hopt *HiddifyOptions, ipv6 bool) []proxyListener {
	if !hopt.SocksServerEnabled || hopt.SocksServerPort == 0 {
		return nil
	}
	addr := resolveServerListenAddr(hopt.SocksServerListen, hopt.SocksServerAllowLAN)
	return []proxyListener{{
		tag:   InboundSocksTag + addr.String(),
		addr:  addr,
		port:  hopt.SocksServerPort,
		users: customProxyUsers(hopt.SocksServerUsername, hopt.SocksServerPassword),
	}}
}

// httpServerListeners builds the dedicated HTTP/HTTPS proxy server listener(s) when enabled.
// Runs in all service modes (VPN, System Proxy, Proxy). Default listen IP is 127.0.0.1;
// when HttpServerAllowLAN is enabled and listen IP is loopback/empty, binds 0.0.0.0 so all
// devices on the local network can connect.
func httpServerListeners(hopt *HiddifyOptions, ipv6 bool) []proxyListener {
	if !hopt.HttpServerEnabled || hopt.HttpServerPort == 0 {
		return nil
	}
	addr := resolveServerListenAddr(hopt.HttpServerListen, hopt.HttpServerAllowLAN)
	return []proxyListener{{
		tag:   InboundHttpTag + addr.String(),
		addr:  addr,
		port:  hopt.HttpServerPort,
		users: customProxyUsers(hopt.HttpServerUsername, hopt.HttpServerPassword),
	}}
}

// proxyListener is one address and port a mixed inbound listens on, with the users it asks for.
type proxyListener struct {
	tag   string
	addr  netip.Addr
	port  uint16
	users []auth.User
	// systemProxy: this listener is the one the system proxy points at
	systemProxy bool
}

// proxyListeners are the mixed inbounds: this device's local port on loopback (localPortOpen), and
// while the VPN is shared, the LAN sharing port on every address, always asking for the secret
// (open only if the user removed it). The two are apart, so the local port can stay without a
// password; on the same port, the shared one takes both, asking for the secret.
//
// Only the IPv4 loopback listener sets the system proxy: each listener that does so overwrites the
// setting as it starts, and the ::1 one, starting last, left Windows pointed at http://[::1]:port,
// which Telegram and other apps that read the system proxy can not use (5.5.1).
func proxyListeners(hopt *HiddifyOptions, ipv6 bool) []proxyListener {
	shared := hopt.AllowConnectionFromLAN && hopt.LanSharingPort > 0
	var listeners []proxyListener
	if localPortOpen(hopt) && !(shared && hopt.LanSharingPort == hopt.MixedPort) {
		loopback := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
		if ipv6 {
			loopback = append(loopback, netip.MustParseAddr("::1"))
		}
		for _, addr := range loopback {
			listeners = append(listeners, proxyListener{
				tag:         InboundMixedTag + addr.String(),
				addr:        addr,
				port:        hopt.MixedPort,
				users:       localUsers(hopt),
				systemProxy: hopt.SetSystemProxy && addr.Is4(),
			})
		}
	}
	if shared {
		every := netip.MustParseAddr("0.0.0.0")
		if ipv6 {
			every = netip.MustParseAddr("::")
		}
		listeners = append(listeners, proxyListener{
			tag:         InboundLanSharingTag + every.String(),
			addr:        every,
			port:        hopt.LanSharingPort,
			users:       proxyUsers(hopt.ProxyUsername, hopt.ProxySecret),
			systemProxy: hopt.SetSystemProxy && hopt.LanSharingPort == hopt.MixedPort && localPortOpen(hopt),
		})
	}
	return listeners
}

// tproxyAvailable: tproxy needs Linux's transparent sockets, which only root may open.
func tproxyAvailable() bool {
	return C.IsLinux && !C.IsAndroid && hutils.IsAdmin()
}

// redirectAvailable: redirect reads the original address from Linux netfilter or the macOS pf.
func redirectAvailable() bool {
	return (C.IsLinux || C.IsDarwin) && !C.IsAndroid && !C.IsIos
}
