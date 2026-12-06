package netif

import (
	"net"
	"testing"
)

type fakeLister struct {
	addrs []net.Addr
}

func (f fakeLister) InterfaceAddrs() ([]net.Addr, error) {
	return f.addrs, nil
}

func mustCIDR(s string) net.Addr {
	ip, ipNet, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	ipNet.IP = ip
	return ipNet
}

func TestLocalIPsFiltersLoopbackAndLinkLocal(t *testing.T) {
	lister := fakeLister{
		addrs: []net.Addr{
			mustCIDR("127.0.0.1/8"),
			mustCIDR("169.254.10.5/16"),
			mustCIDR("192.168.1.42/24"),
			mustCIDR("192.168.1.42/24"), // duplicate should be removed
			mustCIDR("fe80::1/64"),
			mustCIDR("fd00::5/64"),
		},
	}

	got, err := LocalIPs(lister)
	if err != nil {
		t.Fatalf("LocalIPs failed: %v", err)
	}
	if len(got) != 2 || got[0] != "192.168.1.42" || got[1] != "fd00::5" {
		t.Fatalf("unexpected IPs: %v", got)
	}
}
