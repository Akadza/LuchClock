package httpapi

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/ota"
)

// LANAccess binds the authenticated dashboard to a private IPv4 address
// and an explicit RFC1918 client allowlist. Authentication is a separate layer.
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

func (a LANAccess) allowedHost(host string) bool {
	return host == a.Address() || (a.addr.Port() == 80 && host == a.addr.Addr().String())
}

// AdminHandler exposes reads and authenticated writes on the same HTTP origin.
// The simulator is never routed here; forwarded addresses and hosts are ignored.
func (a LANAccess) AdminHandler(registry *devices.Registry, manager *adminauth.Manager, updates ...*ota.Store) http.Handler {
	h := handlerForRegistry(registry, false, sameOriginDashboard, "admin")
	return a.restrict(adminDashboard(h, manager, updates...))
}

func (a LANAccess) restrict(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		peer, err := netip.ParseAddrPort(req.RemoteAddr)
		if err != nil || !a.allowedPeer(peer.Addr()) {
			http.Error(w, "LAN access denied", http.StatusForbidden)
			return
		}
		if !a.allowedHost(req.Host) || req.TLS != nil {
			http.Error(w, "unexpected host or protocol", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, req)
	})
}
