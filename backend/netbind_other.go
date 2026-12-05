//go:build !windows

package backend

import (
	"context"
	"net"
	"net/netip"
)

const (
	ZapretProxyPortMin = 45000
	ZapretProxyPortMax = 45999
)

func DetectPhysicalIfIndex() uint32 {
	return 0
}

func DetectPhysicalIPv4() string {
	return ""
}

func dialDirectPhysical(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func lookupHostPhysical(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

func isFakeIPString(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.Is4() {
		return false
	}
	b := addr.As4()
	return b[0] == 198 && (b[1] == 18 || b[1] == 19)
}
