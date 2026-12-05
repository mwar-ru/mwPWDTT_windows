//go:build windows

package backend

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pwdtt/internal/splittunnel/vpn"
)

const (
	ZapretProxyPortMin = 45000
	ZapretProxyPortMax = 45999

	ipProtoIP     = 0
	ipProtoIPV6   = 41
	ipUnicastIf   = 31
	ipv6UnicastIf = 31
)

var (
	physCacheMu      sync.Mutex
	physCachedAt     time.Time
	physCachedInfo   *vpn.InterfaceInfo
	zapretPortCursor uint32
)

// detectPhysicalInterface returns the active physical network adapter (ignoring
// virtual TUN adapters such as mihomo Meta or Wintun), cached briefly.
func detectPhysicalInterface() *vpn.InterfaceInfo {
	physCacheMu.Lock()
	defer physCacheMu.Unlock()

	if physCachedInfo != nil && time.Since(physCachedAt) < 3*time.Second {
		cp := *physCachedInfo
		return &cp
	}

	topo, err := vpn.NewWindowsInspector(wgIface).Inspect()
	if err != nil || topo.Physical == nil || isFakeIPAddr(topo.Physical.IPv4) {
		return physCachedInfo
	}
	cp := *topo.Physical
	physCachedInfo = &cp
	physCachedAt = time.Now()
	return &cp
}

// DetectPhysicalIfIndex returns the Windows interface index of the active physical NIC (0 if unknown).
func DetectPhysicalIfIndex() uint32 {
	if info := detectPhysicalInterface(); info != nil {
		return info.IfIndex
	}
	return 0
}

// DetectPhysicalIPv4 returns the IPv4 address of the active physical NIC ("" if unknown).
func DetectPhysicalIPv4() string {
	if info := detectPhysicalInterface(); info != nil && info.IPv4.IsValid() && !isFakeIPAddr(info.IPv4) {
		return info.IPv4.String()
	}
	return ""
}

func nextZapretProxyPort() int {
	span := uint32(ZapretProxyPortMax - ZapretProxyPortMin + 1)
	idx := atomic.AddUint32(&zapretPortCursor, 1)
	return ZapretProxyPortMin + int(idx%span)
}

func bindRawConnToIfIndex(network string, ifIndex uint32) func(string, string, syscall.RawConn) error {
	if ifIndex == 0 {
		return nil
	}
	return func(netw, _ string, c syscall.RawConn) error {
		var sockErr error
		_ = c.Control(func(fd uintptr) {
			handle := windows.Handle(fd)
			if netw == "tcp6" || netw == "udp6" {
				val := uint32(ifIndex)
				sockErr = windows.Setsockopt(
					handle,
					ipProtoIPV6,
					ipv6UnicastIf,
					(*byte)(unsafe.Pointer(&val)),
					int32(unsafe.Sizeof(val)),
				)
				return
			}
			// Winsock IP_UNICAST_IF expects the interface index in network byte order (big-endian).
			var netOrder [4]byte
			binary.BigEndian.PutUint32(netOrder[:], ifIndex)
			sockErr = windows.Setsockopt(
				handle,
				ipProtoIP,
				ipUnicastIf,
				&netOrder[0],
				4,
			)
		})
		return sockErr
	}
}

func dialDirectPhysical(ctx context.Context, network, address string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	}

	// Resolve domain names via the physical interface so we never hit mihomo's Fake-IP DNS (198.18.0.2:53).
	if net.ParseIP(host) == nil {
		ips, lerr := lookupHostPhysical(ctx, host)
		if lerr == nil && len(ips) > 0 {
			if ip := net.ParseIP(ips[0]); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
				var d net.Dialer
				return d.DialContext(ctx, network, net.JoinHostPort(ips[0], portStr))
			}
			address = net.JoinHostPort(ips[0], portStr)
		}
	}

	phys := detectPhysicalInterface()
	if phys == nil || phys.IfIndex == 0 || !phys.IPv4.IsValid() {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	}

	localIP := net.IP(phys.IPv4.AsSlice())
	ctrl := bindRawConnToIfIndex(network, phys.IfIndex)
	isUDP := network == "udp" || network == "udp4" || network == "udp6"
	dialNet := network
	if dialNet == "tcp" {
		dialNet = "tcp4"
	} else if dialNet == "udp" {
		dialNet = "udp4"
	}

	// Try allocating a source port from the dedicated Zapret proxy port pool (45000..45999)
	// so winws.exe in proxy mode can filter exclusively on 45000..45999.
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		port := nextZapretProxyPort()
		d := net.Dialer{Control: ctrl}
		if isUDP {
			d.LocalAddr = &net.UDPAddr{IP: localIP, Port: port}
		} else {
			d.LocalAddr = &net.TCPAddr{IP: localIP, Port: port}
		}
		conn, derr := d.DialContext(ctx, dialNet, address)
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	// Fallback: still bind to physical NIC (IP_UNICAST_IF + physical IP), let OS pick port.
	d := net.Dialer{Control: ctrl}
	if isUDP {
		d.LocalAddr = &net.UDPAddr{IP: localIP, Port: 0}
	} else {
		d.LocalAddr = &net.TCPAddr{IP: localIP, Port: 0}
	}
	conn, derr := d.DialContext(ctx, dialNet, address)
	if derr == nil {
		return conn, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, derr
}

func isFakeIPAddr(ip netip.Addr) bool {
	if !ip.Is4() {
		return false
	}
	b := ip.As4()
	// 198.18.0.0/15 (198.18.0.0 - 198.19.255.255) is used by Clash/mihomo for Fake-IP.
	return b[0] == 198 && (b[1] == 18 || b[1] == 19)
}

func isFakeIPString(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return isFakeIPAddr(addr.Unmap())
}

func filterNonFakeIPs(ips []string) []string {
	var v4, v6 []string
	for _, s := range ips {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if isFakeIPAddr(addr) || addr.IsLoopback() {
			continue
		}
		if addr.Is4() {
			v4 = append(v4, addr.String())
		} else {
			v6 = append(v6, addr.String())
		}
	}
	// Prefer IPv4 so outbound sockets bind cleanly to the physical IPv4 interface.
	return append(v4, v6...)
}

func lookupHostPhysical(ctx context.Context, host string) ([]string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}, nil
	}

	phys := detectPhysicalInterface()
	if phys == nil || phys.IfIndex == 0 || !phys.IPv4.IsValid() {
		return net.DefaultResolver.LookupHost(ctx, host)
	}

	localIP := net.IP(phys.IPv4.AsSlice())
	ctrl := bindRawConnToIfIndex("udp4", phys.IfIndex)

	var dnsServers []string
	seen := make(map[string]bool)
	addDNS := func(ipStr string) {
		if !seen[ipStr] {
			seen[ipStr] = true
			dnsServers = append(dnsServers, net.JoinHostPort(ipStr, "53"))
		}
	}

	for _, d := range phys.DNSServers {
		d = d.Unmap()
		if d.Is4() && !d.IsLoopback() && !isFakeIPAddr(d) {
			addDNS(d.String())
		}
	}
	addDNS("1.1.1.1")
	addDNS("8.8.8.8")
	addDNS("77.88.8.8")

	var lastErr error
	for _, srv := range dnsServers {
		dnsTarget := srv
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(dCtx context.Context, network, _ string) (net.Conn, error) {
				dialNet := "udp4"
				if network == "tcp" || network == "tcp4" || network == "tcp6" {
					dialNet = "tcp4"
				}
				d := net.Dialer{
					Control: ctrl,
				}
				if dialNet == "tcp4" {
					d.LocalAddr = &net.TCPAddr{IP: localIP, Port: 0}
				} else {
					d.LocalAddr = &net.UDPAddr{IP: localIP, Port: 0}
				}
				return d.DialContext(dCtx, dialNet, dnsTarget)
			},
		}
		qCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		ips, err := r.LookupHost(qCtx, host)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		clean := filterNonFakeIPs(ips)
		if len(clean) > 0 {
			return clean, nil
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return net.DefaultResolver.LookupHost(ctx, host)
}
