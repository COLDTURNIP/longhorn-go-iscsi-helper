package util

import (
	"strings"
	"testing"

	lhnet "github.com/longhorn/go-common-libs/net"
)

func TestGetIPToHostByFamilyUnspecified(t *testing.T) {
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

// TestGetIPToHostByFamilyExplicit checks that an explicit family uses the
// pod-network selection of go-common-libs and does not fall back to the host
// default IP discovery. The address selection itself is tested in
// go-common-libs.
func TestGetIPToHostByFamilyExplicit(t *testing.T) {
	tests := []struct {
		name     string
		family   lhnet.IPFamily
		podIP    string
		wantText string
	}{
		{name: "ipv4 without POD_IP", family: lhnet.IPFamilyIPv4, wantText: "without POD_IP"},
		{name: "ipv6 without POD_IP", family: lhnet.IPFamilyIPv6, wantText: "without POD_IP"},
		{name: "ipv4 with invalid POD_IP", family: lhnet.IPFamilyIPv4, podIP: "invalid", wantText: "invalid POD_IP"},
		{name: "invalid family", family: lhnet.IPFamily("bogus"), podIP: "192.0.2.10", wantText: "invalid explicit IP family"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(lhnet.EnvPodIP, tt.podIP)
			ip, err := GetIPToHostByFamily(tt.family)
			if ip != "" || err == nil || !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("IP/error = %q/%v, want error containing %q", ip, err, tt.wantText)
			}
		})
	}
}
