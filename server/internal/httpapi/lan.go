package httpapi

import (
	"fmt"
	"net/http"
	"net/netip"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

// LANAccess explicitly enables a temporary HTTP dashboard on one private IPv4
// address and one RFC1918 subnet. This is a network boundary, not user authentication.
type LANAccess struct {
	addr   netip.AddrPort
	subnet netip.Prefix
}

func ParseLANAccess(address, cidr string) (LANAccess, error) {
	addr, err := netip.ParseAddrPort(address)
	if err != nil || !addr.Addr().Is4() || !addr.Addr().IsPrivate() || addr.Port() == 0 {
		return LANAccess{}, fmt.Errorf("LAN address must be a private IPv4 address with a nonzero port")
	}
	subnet, err := netip.ParsePrefix(cidr)
	if err != nil || !subnet.Addr().Is4() || subnet.Masked() != subnet || !subnet.Contains(addr.Addr()) {
		return LANAccess{}, fmt.Errorf("LAN CIDR must be a canonical IPv4 subnet containing the LAN address")
	}
	private := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	}
	for _, p := range private {
		if p.Bits() <= subnet.Bits() && p.Contains(subnet.Addr()) {
			return LANAccess{addr: addr, subnet: subnet}, nil
		}
	}
	return LANAccess{}, fmt.Errorf("LAN CIDR must be entirely within RFC1918 private space")
}

func (a LANAccess) Address() string { return a.addr.String() }

func (a LANAccess) allowedHost(host string) bool {
	return host == a.Address() || (a.addr.Port() == 80 && host == a.addr.Addr().String())
}

// The LAN router has no simulator ingestion route. Never trust a forwarded
// address or host header in this direct HTTP deployment.
func (a LANAccess) Handler(registry *devices.Registry) http.Handler {
	h := handlerForRegistry(registry, false, sameOriginDashboard)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peer, err := netip.ParseAddrPort(req.RemoteAddr)
		if err != nil || !a.subnet.Contains(peer.Addr().Unmap()) {
			http.Error(w, "LAN access denied", http.StatusForbidden)
			return
		}
		if !a.allowedHost(req.Host) {
			http.Error(w, "unexpected host", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, req)
	})
}
