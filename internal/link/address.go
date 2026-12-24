package link

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// DefaultPort is the server's default port, used when an IP or local name is typed without one.
const DefaultPort = "8787"

// Address turns what a member typed as the server address into the URL zzz connects to. A full ws:// or wss://
// URL is used as typed (http:// and https:// become ws:// and wss://). Without a scheme, IP addresses, localhost and
// .local names get ws:// (port 8787 if none is given), and everything else gets wss://. The path defaults to /ws.
func Address(typed string) (string, error) {
	s := strings.TrimSpace(typed)
	if s == "" {
		return "", fmt.Errorf("no server address")
	}
	if !strings.Contains(s, "://") {
		host := s
		if i := strings.IndexAny(host, "/?"); i >= 0 {
			host = host[:i]
		}
		// A server reached by IP or local name rarely has a TLS certificate for it; a domain usually does.
		if h := hostOnly(host); local(h) || net.ParseIP(h) != nil {
			// No port typed: add the default one (an IPv6 address gets its brackets back from JoinHostPort).
			if _, _, err := net.SplitHostPort(host); err != nil {
				s = strings.Replace(s, host, net.JoinHostPort(strings.Trim(host, "[]"), DefaultPort), 1)
			}
			s = "ws://" + s
		} else {
			s = "wss://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("not a server address: %q", typed)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("not a server address: %q", typed)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws"
	}
	// A user:password@ typed in the address is dropped: the password travels only in hello, never in a URL that
	// may end up in a log.
	u.User = nil
	return u.String(), nil
}

// Insecure reports whether a URL sends the password unencrypted over a network the member doesn't control: ws://
// to an address that isn't loopback, private, link-local, Tailscale's or a .local name.
func Insecure(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "ws" {
		return false
	}
	return !local(u.Hostname())
}

// hostOnly is the host without its port or IPv6 brackets.
func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

// tailscale is the CGNAT range Tailscale gives its devices.
var _, tailscale, _ = net.ParseCIDR("100.64.0.0/10")

// local reports whether a host is on this PC or the member's own network (a LAN or Tailscale), where an
// unencrypted connection doesn't cross the internet.
func local(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || tailscale.Contains(ip))
}
