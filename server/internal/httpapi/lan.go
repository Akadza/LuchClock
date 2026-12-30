package httpapi

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/Akadza/LuchClock/server/internal/adminauth"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

// LANAccess explicitly enables a temporary HTTP dashboard on one private IPv4
// address and an explicit RFC1918 client allowlist. This is a network boundary,
// not user authentication.
type LANAccess struct {
	addr    netip.AddrPort
	subnets []netip.Prefix
}

func ParseLANAccess(address, cidr string) (LANAccess, error) {
	addr, err := netip.ParseAddrPort(address)
	if err != nil || !addr.Addr().Is4() || !addr.Addr().IsPrivate() || addr.Port() == 0 {
		return LANAccess{}, fmt.Errorf("LAN address must be a private IPv4 address with a nonzero port")
	}
	private := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	}
	var subnets []netip.Prefix
	for _, item := range strings.Split(cidr, ",") {
		item = strings.TrimSpace(item)
		subnet, err := netip.ParsePrefix(item)
		if err != nil || !subnet.Addr().Is4() || subnet.Masked() != subnet {
			return LANAccess{}, fmt.Errorf("invalid canonical IPv4 client CIDR %q", item)
		}
		allowed := false
		for _, p := range private {
			if p.Bits() <= subnet.Bits() && p.Contains(subnet.Addr()) {
				allowed = true
				break
			}
		}
		if !allowed {
			return LANAccess{}, fmt.Errorf("client CIDR %q must be entirely within RFC1918 private space", item)
		}
		subnets = append(subnets, subnet)
	}
	return LANAccess{addr: addr, subnets: subnets}, nil
}

func (a LANAccess) Address() string { return a.addr.String() }

func (a LANAccess) allowedPeer(peer netip.Addr) bool {
	for _, subnet := range a.subnets {
		if subnet.Contains(peer.Unmap()) {
			return true
		}
	}
	return false
}

func (a LANAccess) allowedHost(host string, secure bool) bool {
	port := uint16(80)
	if secure { port = 443 }
	return host == a.Address() || (a.addr.Port() == port && host == a.addr.Addr().String())
}

func (a LANAccess) IP() netip.Addr { return a.addr.Addr() }

// URL returns a canonical externally visible origin, explicitly formed from
// the configured address, never from untrusted headers.
func (a LANAccess) URL(secure bool) string {
	if secure {
		if a.addr.Port() == 443 { return "https://"+a.IP().String() }
		return "https://"+a.Address()
	}
	if a.addr.Port() == 80 { return "http://"+a.IP().String() }
	return "http://"+a.Address()
}

// The LAN router has no simulator ingestion route. Never trust a forwarded
// address or host header in this direct HTTP deployment.
func (a LANAccess) Handler(registry *devices.Registry) http.Handler {
	return a.restrict(handlerForRegistry(registry, false, sameOriginDashboard, ""), false)
}

func (a LANAccess) SecureHandler(registry *devices.Registry, manager *adminauth.Manager) http.Handler {
	h := handlerForRegistry(registry, false, sameOriginDashboard, "admin")
	return a.restrict(adminDashboard(h, manager), true)
}

// ViewerHandler uses the same registry but never exposes an authenticated
// session, a login form, the simulator, or any mutation on cleartext HTTP.
func (a LANAccess) ViewerHandler(registry *devices.Registry, crlPath string) http.Handler {
	h := handlerForRegistry(registry, false, func(*http.Request) bool { return false }, "readonly")
	return a.restrict(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			http.Error(w, "administration requires HTTPS", http.StatusForbidden)
			return
		}
		if req.URL.Path == CRLEndpoint {
			serveCRL(w, req, crlPath)
			return
		}
		h.ServeHTTP(w, req)
	}), false)
}

func (a LANAccess) restrict(h http.Handler, secure bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peer, err := netip.ParseAddrPort(req.RemoteAddr)
		if err != nil || !a.allowedPeer(peer.Addr()) {
			http.Error(w, "LAN access denied", http.StatusForbidden)
			return
		}
		if !a.allowedHost(req.Host, secure) || (req.TLS != nil) != secure {
			http.Error(w, "unexpected host or protocol", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, req)
	})
}
