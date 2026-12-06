// Package netif finds the device's local network IP addresses.
// It uses a small interface so we can swap in an Android-safe lookup later
// and test it easily without real network hardware.
package netif

import (
	"net"
	"sort"
)

// AddressLister returns the raw network addresses on this machine.
// Using an interface lets tests pass fake addresses without touching the OS.
type AddressLister interface {
	InterfaceAddrs() ([]net.Addr, error)
}

// OSAddressLister is the real implementation that asks the operating system.
type OSAddressLister struct{}

// InterfaceAddrs asks the OS for all IP addresses on this device.
func (OSAddressLister) InterfaceAddrs() ([]net.Addr, error) {
	return net.InterfaceAddrs()
}

// LocalIPs returns sorted, non-loopback IPv4 (and link-local-free IPv6) strings.
// If lister is nil, it uses the real OSAddressLister.
func LocalIPs(lister AddressLister) ([]string, error) {
	if lister == nil {
		lister = OSAddressLister{}
	}
	addrs, err := lister.InterfaceAddrs()
	if err != nil {
		return nil, err
	}

	var ips []string
	seen := make(map[string]struct{})
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		ip := ipNet.IP
		// Skip loopback (127.0.0.1, ::1) and link-local (169.254.x.x, fe80::)
		// because other devices on the Wi-Fi cannot reach them.
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
			continue
		}
		// Prefer IPv4 first, and only include global/ULA IPv6.
		if v4 := ip.To4(); v4 != nil {
			s := v4.String()
			if _, exists := seen[s]; !exists {
				seen[s] = struct{}{}
				ips = append(ips, s)
			}
			continue
		}
		if ip.To16() != nil {
			s := ip.String()
			if _, exists := seen[s]; !exists {
				seen[s] = struct{}{}
				ips = append(ips, s)
			}
		}
	}

	sort.Strings(ips)
	return ips, nil
}
