package util

import (
	"errors"
	"net"
	"strings"
	"testing"

	lhnet "github.com/longhorn/go-common-libs/net"
)

// fakeInterface is an interface for the fake interface lookups. An address
// with a prefix length, such as "192.0.2.10/24", becomes a *net.IPNet. An
// address without it becomes a *net.IPAddr.
type fakeInterface struct {
	name    string
	addrs   []string
	addrErr error
}

func fakeIface(name string, addrs ...string) fakeInterface {
	return fakeInterface{name: name, addrs: addrs}
}

// fakeInterfaceLookups returns the interface and address lookups for
// getIPToHostByFamily. The test fails if the storage interface addresses are
// read.
func fakeInterfaceLookups(t *testing.T, ifaces []fakeInterface) (func() ([]net.Interface, error), func(net.Interface) ([]net.Addr, error)) {
	t.Helper()
	byName := map[string]fakeInterface{}
	netIfaces := make([]net.Interface, 0, len(ifaces))
	for _, iface := range ifaces {
		byName[iface.name] = iface
		netIfaces = append(netIfaces, net.Interface{Name: iface.name})
	}
	interfaces := func() ([]net.Interface, error) { return netIfaces, nil }
	interfaceAddrs := func(iface net.Interface) ([]net.Addr, error) {
		if iface.Name == lhnet.StorageNetworkInterface {
			t.Fatal("storage interface addresses must never be read")
		}
		fake := byName[iface.Name]
		if fake.addrErr != nil {
			return nil, fake.addrErr
		}
		addrs := make([]net.Addr, 0, len(fake.addrs))
		for _, addr := range fake.addrs {
			if ip, ipNet, err := net.ParseCIDR(addr); err == nil {
				addrs = append(addrs, &net.IPNet{IP: ip, Mask: ipNet.Mask})
				continue
			}
			ip := net.ParseIP(addr)
			if ip == nil {
				t.Fatalf("invalid fake address %q", addr)
			}
			addrs = append(addrs, &net.IPAddr{IP: ip})
		}
		return addrs, nil
	}
	return interfaces, interfaceAddrs
}

func TestIPFamilyDecisionTable(t *testing.T) {
	const (
		podIPv4 = "192.0.2.10"
		podIPv6 = "2001:db8::10"
	)
	// Every interface except the storage interface also has a loopback or
	// link-local address, which is never usable.
	var (
		other     = fakeIface("other0", "198.51.100.20/24", "2001:db8:2::20/64")
		storage   = fakeIface("lhnet1", "198.51.100.10/24", "2001:db8:1::10/64")
		podOnlyV4 = fakeIface("pod0", "127.0.0.1/8", "fe80::1", "192.0.2.10/24")
		podOnlyV6 = fakeIface("pod0", "127.0.0.1/8", "fe80::1", "2001:db8::10/64")
		podDualV4 = fakeIface("pod0", "127.0.0.1/8", "fe80::1", "192.0.2.10/24", "2001:db8::10")
		podDualV6 = fakeIface("pod0", "127.0.0.1/8", "fe80::1", "2001:db8::10/64", "192.0.2.10")
		otherErr  = fakeInterface{name: "other0", addrErr: errors.New("address enumeration failed")}
	)
	const (
		noIPv4 = "no usable ipv4 address on POD_IP interface pod0"
		noIPv6 = "no usable ipv6 address on POD_IP interface pod0"
	)
	tests := []struct {
		name     string
		family   lhnet.IPFamily
		podIP    string
		ifaces   []fakeInterface
		wantIP   string
		wantText string
	}{
		{name: "ipv4/pod ipv4/single-stack", family: lhnet.IPFamilyIPv4, podIP: podIPv4, ifaces: []fakeInterface{other, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/single-stack/storage", family: lhnet.IPFamilyIPv4, podIP: podIPv4, ifaces: []fakeInterface{storage, other, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/dual-stack", family: lhnet.IPFamilyIPv4, podIP: podIPv4, ifaces: []fakeInterface{other, podDualV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/dual-stack/storage", family: lhnet.IPFamilyIPv4, podIP: podIPv4, ifaces: []fakeInterface{storage, other, podDualV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv6/single-stack", family: lhnet.IPFamilyIPv4, podIP: podIPv6, ifaces: []fakeInterface{other, podOnlyV6}, wantText: noIPv4},
		{name: "ipv4/pod ipv6/single-stack/storage", family: lhnet.IPFamilyIPv4, podIP: podIPv6, ifaces: []fakeInterface{storage, other, podOnlyV6}, wantText: noIPv4},
		{name: "ipv4/pod ipv6/dual-stack", family: lhnet.IPFamilyIPv4, podIP: podIPv6, ifaces: []fakeInterface{other, podDualV6}, wantIP: podIPv4},
		{name: "ipv4/pod ipv6/dual-stack/storage", family: lhnet.IPFamilyIPv4, podIP: podIPv6, ifaces: []fakeInterface{storage, other, podDualV6}, wantIP: podIPv4},
		{name: "ipv6/pod ipv4/single-stack", family: lhnet.IPFamilyIPv6, podIP: podIPv4, ifaces: []fakeInterface{other, podOnlyV4}, wantText: noIPv6},
		{name: "ipv6/pod ipv4/single-stack/storage", family: lhnet.IPFamilyIPv6, podIP: podIPv4, ifaces: []fakeInterface{storage, other, podOnlyV4}, wantText: noIPv6},
		{name: "ipv6/pod ipv4/dual-stack", family: lhnet.IPFamilyIPv6, podIP: podIPv4, ifaces: []fakeInterface{other, podDualV4}, wantIP: podIPv6},
		{name: "ipv6/pod ipv4/dual-stack/storage", family: lhnet.IPFamilyIPv6, podIP: podIPv4, ifaces: []fakeInterface{storage, other, podDualV4}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/single-stack", family: lhnet.IPFamilyIPv6, podIP: podIPv6, ifaces: []fakeInterface{other, podOnlyV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/single-stack/storage", family: lhnet.IPFamilyIPv6, podIP: podIPv6, ifaces: []fakeInterface{storage, other, podOnlyV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/dual-stack", family: lhnet.IPFamilyIPv6, podIP: podIPv6, ifaces: []fakeInterface{other, podDualV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/dual-stack/storage", family: lhnet.IPFamilyIPv6, podIP: podIPv6, ifaces: []fakeInterface{storage, other, podDualV6}, wantIP: podIPv6},
		{name: "ipv4/address error on other interface is skipped", family: lhnet.IPFamilyIPv4, podIP: podIPv4, ifaces: []fakeInterface{otherErr, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv6/address error on other interface is skipped", family: lhnet.IPFamilyIPv6, podIP: podIPv4, ifaces: []fakeInterface{storage, otherErr, podDualV4}, wantIP: podIPv6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			interfaces, interfaceAddrs := fakeInterfaceLookups(t, tt.ifaces)
			ip, err := getIPToHostByFamily(tt.family, tt.podIP, interfaces, interfaceAddrs)
			if tt.wantText == "" {
				if err != nil || ip != tt.wantIP {
					t.Fatalf("IP/error = %q/%v, want pod-network %q", ip, err, tt.wantIP)
				}
				return
			}
			if ip != "" || err == nil || !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("IP/error = %q/%v, want error containing %q despite other and storage addresses", ip, err, tt.wantText)
			}
		})
	}
}

func TestIPFamilyErrors(t *testing.T) {
	interfaceErr := errors.New("interface enumeration failed")
	addressErr := errors.New("address enumeration failed")
	tests := []struct {
		name         string
		family       lhnet.IPFamily
		podIP        string
		ifaces       []net.Interface
		interfaceErr error
		addressErr   error
		wantErr      error
		wantText     string
	}{
		{name: "empty POD_IP with storage", family: lhnet.IPFamilyIPv4, ifaces: []net.Interface{{Name: "lhnet1"}}, wantText: "without POD_IP"},
		{name: "empty POD_IP IPv6", family: lhnet.IPFamilyIPv6, wantText: "without POD_IP"},
		{name: "invalid POD_IP", family: lhnet.IPFamilyIPv4, podIP: "invalid", wantText: "invalid POD_IP"},
		{name: "unusable POD_IP", family: lhnet.IPFamilyIPv6, podIP: "fe80::1", wantText: "invalid POD_IP"},
		{name: "invalid family", family: lhnet.IPFamily("bogus"), podIP: "192.0.2.10", wantText: "invalid explicit IP family"},
		{name: "interface error", family: lhnet.IPFamilyIPv4, podIP: "192.0.2.10", interfaceErr: interfaceErr, wantErr: interfaceErr},
		{name: "address error on the only interface", family: lhnet.IPFamilyIPv6, podIP: "2001:db8::10", ifaces: []net.Interface{{Name: "pod0"}}, addressErr: addressErr, wantText: "cannot find pod-network interface"},
		{name: "POD_IP interface absent", family: lhnet.IPFamilyIPv4, podIP: "192.0.2.10", ifaces: []net.Interface{{Name: "other0"}}, wantText: "cannot find pod-network interface"},
		{name: "POD_IP on storage is not pod context", family: lhnet.IPFamilyIPv4, podIP: "192.0.2.10", ifaces: []net.Interface{{Name: "lhnet1"}}, wantText: "cannot find pod-network interface"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ip, err := getIPToHostByFamily(tt.family, tt.podIP, func() ([]net.Interface, error) {
				if tt.podIP == "" || tt.wantText == "invalid POD_IP" || tt.wantText == "invalid explicit IP family" {
					t.Fatal("invalid or missing metadata must fail before interface enumeration")
				}
				return tt.ifaces, tt.interfaceErr
			}, func(iface net.Interface) ([]net.Addr, error) {
				if iface.Name == "lhnet1" {
					t.Fatal("storage interface must never be consulted")
				}
				return []net.Addr{&net.IPNet{IP: net.ParseIP("198.51.100.20")}}, tt.addressErr
			})
			if ip != "" || err == nil || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) || !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("IP/error = %q/%v, want %v containing %q", ip, err, tt.wantErr, tt.wantText)
			}
		})
	}
}

func TestIPFamilyPrimaryAddress(t *testing.T) {
	podIP := "2001:0db8:0:0:0:0:0:0010"
	ip, err := getIPToHostByFamily(lhnet.IPFamilyIPv6, podIP, func() ([]net.Interface, error) {
		return []net.Interface{{Name: "pod0"}}, nil
	}, func(net.Interface) ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8::20")}, &net.IPAddr{IP: net.ParseIP(podIP)}}, nil
	})
	want := net.ParseIP(podIP).String()
	if err != nil || ip != want {
		t.Fatalf("IP/error = %q/%v, want canonical primary %q rather than another same-family address", ip, err, want)
	}
}

func TestIPFamilyUnspecified(t *testing.T) {
	for _, podIP := range []string{"192.0.2.10", "2001:0db8::10", "invalid", ""} {
		t.Run("POD_IP="+podIP, func(t *testing.T) {
			t.Setenv(lhnet.EnvPodIP, podIP)
			want, wantErr := GetIPToHost()
			ip, err := GetIPToHostByFamily(lhnet.IPFamilyUnspecified)
			if ip != want || (err == nil) != (wantErr == nil) || (err != nil && err.Error() != wantErr.Error()) {
				t.Fatalf("unspecified = %q/%v, GetIPToHost = %q/%v", ip, err, want, wantErr)
			}
		})
	}
}
