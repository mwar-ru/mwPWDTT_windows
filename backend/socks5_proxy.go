package backend

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type tunnelDialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
	LookupContextHost(ctx context.Context, host string) ([]string, error)
}

type directDialer struct{}

func (directDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return dialDirectPhysical(ctx, network, address)
}

func (directDialer) LookupContextHost(ctx context.Context, host string) ([]string, error) {
	return lookupHostPhysical(ctx, host)
}

type socks5Server struct {
	listenAddr string
	ln         net.Listener

	dialerMu sync.RWMutex
	dialer   tunnelDialer

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	closersMu sync.Mutex
	closed    bool
	closers   map[io.Closer]struct{}

	activityMu       sync.Mutex
	activeClients    int
	clientActive     bool
	idleTimer        *time.Timer
	idleGrace        time.Duration
	onClientActiveFn func(bool)
}

func startSocks5Server(listenAddr string, dialer tunnelDialer) (*socks5Server, error) {
	if dialer == nil {
		dialer = directDialer{}
	}
	ln, err := net.Listen("tcp4", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen socks5 %s: %w", listenAddr, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &socks5Server{
		listenAddr: listenAddr,
		ln:         ln,
		dialer:     dialer,
		ctx:        ctx,
		cancel:     cancel,
		closers:    make(map[io.Closer]struct{}),
		idleGrace:  8 * time.Second,
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

func (s *socks5Server) Addr() string { return s.ln.Addr().String() }

func (s *socks5Server) SetOnClientActive(fn func(bool)) {
	s.activityMu.Lock()
	s.onClientActiveFn = fn
	active := s.clientActive
	s.activityMu.Unlock()
	if fn != nil {
		fn(active)
	}
}

func (s *socks5Server) setIdleGrace(d time.Duration) {
	s.activityMu.Lock()
	s.idleGrace = d
	s.activityMu.Unlock()
}

func (s *socks5Server) noteClientConnected() {
	s.activityMu.Lock()
	s.activeClients++
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	changed := !s.clientActive
	s.clientActive = true
	fn := s.onClientActiveFn
	s.activityMu.Unlock()

	if changed && fn != nil {
		fn(true)
	}
}

func (s *socks5Server) noteClientDisconnected() {
	s.activityMu.Lock()
	if s.activeClients > 0 {
		s.activeClients--
	}
	if s.activeClients > 0 {
		s.activityMu.Unlock()
		return
	}
	grace := s.idleGrace
	if grace <= 0 {
		changed := s.clientActive
		s.clientActive = false
		fn := s.onClientActiveFn
		s.activityMu.Unlock()
		if changed && fn != nil {
			fn(false)
		}
		return
	}
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	s.idleTimer = time.AfterFunc(grace, func() {
		s.activityMu.Lock()
		if s.activeClients > 0 || !s.clientActive {
			s.idleTimer = nil
			s.activityMu.Unlock()
			return
		}
		s.clientActive = false
		s.idleTimer = nil
		fn := s.onClientActiveFn
		s.activityMu.Unlock()
		if fn != nil {
			fn(false)
		}
	})
	s.activityMu.Unlock()
}

func (s *socks5Server) resetClientActivity() {
	s.activityMu.Lock()
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.activeClients = 0
	changed := s.clientActive
	s.clientActive = false
	fn := s.onClientActiveFn
	s.activityMu.Unlock()

	if changed && fn != nil {
		fn(false)
	}
}

func (s *socks5Server) getDialer() tunnelDialer {
	s.dialerMu.RLock()
	d := s.dialer
	s.dialerMu.RUnlock()
	if d == nil {
		return directDialer{}
	}
	return d
}

// SetDialer hot-swaps the upstream dialer (e.g. direct <-> WireGuard netstack)
// without closing the SOCKS5 listener, optionally dropping active sockets so
// clients immediately reconnect over the new route.
func (s *socks5Server) SetDialer(d tunnelDialer, dropActive bool) {
	if d == nil {
		d = directDialer{}
	}
	s.dialerMu.Lock()
	s.dialer = d
	s.dialerMu.Unlock()

	if dropActive {
		s.closeActiveConns(false)
	}
}

func (s *socks5Server) trackCloser(c io.Closer) bool {
	s.closersMu.Lock()
	if s.closed {
		s.closersMu.Unlock()
		_ = c.Close()
		return false
	}
	s.closers[c] = struct{}{}
	s.closersMu.Unlock()
	return true
}

func (s *socks5Server) untrackCloser(c io.Closer) {
	s.closersMu.Lock()
	delete(s.closers, c)
	s.closersMu.Unlock()
}

func (s *socks5Server) closeActiveConns(markClosed bool) {
	s.closersMu.Lock()
	if markClosed {
		s.closed = true
	}
	active := make([]io.Closer, 0, len(s.closers))
	for c := range s.closers {
		active = append(active, c)
	}
	s.closers = make(map[io.Closer]struct{})
	s.closersMu.Unlock()

	for _, c := range active {
		_ = c.Close()
	}
}

func (s *socks5Server) Close() error {
	s.cancel()
	err := s.ln.Close()
	s.closeActiveConns(true)
	s.resetClientActivity()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	return err
}

func (s *socks5Server) acceptLoop() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		if !s.trackCloser(c) {
			continue
		}
		s.wg.Add(1)
		go func(conn net.Conn) {
			defer s.wg.Done()
			defer func() {
				s.untrackCloser(conn)
				_ = conn.Close()
			}()
			s.handleConn(conn)
		}(c)
	}
}

func (s *socks5Server) handleConn(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))

	first := make([]byte, 1)
	if _, err := io.ReadFull(c, first); err != nil {
		return
	}
	if first[0] != 0x05 {
		if isHTTPMethodFirstByte(first[0]) {
			s.handleHTTPProxyConn(c, first[0])
		}
		return
	}

	nMethodsBuf := make([]byte, 1)
	if _, err := io.ReadFull(c, nMethodsBuf); err != nil {
		return
	}
	s.noteClientConnected()
	defer s.noteClientDisconnected()

	methods := make([]byte, nMethodsBuf[0])
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	noAuth := false
	for _, m := range methods {
		if m == 0x00 {
			noAuth = true
			break
		}
	}
	if !noAuth {
		_, _ = c.Write([]byte{0x05, 0xFF})
		return
	}
	if _, err := c.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil || req[0] != 0x05 {
		return
	}
	host, port, err := readSocksAddr(c, req[3])
	if err != nil {
		sendSocksReply(c, 0x08, net.IPv4zero, 0)
		return
	}
	_ = c.SetDeadline(time.Time{})

	switch req[1] {
	case 0x01:
		s.handleTCPConnect(c, host, port)
	case 0x03:
		s.handleUDPAssociate(c)
	default:
		sendSocksReply(c, 0x07, net.IPv4zero, 0)
	}
}

func isHTTPMethodFirstByte(b byte) bool {
	switch b {
	case 'C', 'G', 'P', 'H', 'O', 'D', 'T', 'c', 'g', 'p', 'h', 'o', 'd', 't':
		return true
	default:
		return false
	}
}

func (s *socks5Server) handleHTTPProxyConn(c net.Conn, firstByte byte) {
	buf := make([]byte, 16384)
	buf[0] = firstByte
	n := 1
	headerEnd := -1
	for n < len(buf) {
		rn, err := c.Read(buf[n:])
		if rn > 0 {
			n += rn
			if idx := bytes.Index(buf[:n], []byte("\r\n\r\n")); idx >= 0 {
				headerEnd = idx + 4
				break
			}
		}
		if err != nil {
			return
		}
	}
	if headerEnd < 0 {
		return
	}
	_ = c.SetDeadline(time.Time{})

	rawHeader := string(buf[:headerEnd])
	restPayload := buf[headerEnd:n]

	lines := strings.Split(rawHeader, "\r\n")
	if len(lines) == 0 {
		return
	}
	parts := strings.Fields(lines[0])
	if len(parts) < 2 {
		return
	}
	method := strings.ToUpper(parts[0])
	targetURI := parts[1]
	protoVer := "HTTP/1.1"
	if len(parts) >= 3 {
		protoVer = parts[2]
	}

	if method == "CONNECT" {
		s.noteClientConnected()
		defer s.noteClientDisconnected()

		host, portStr, err := net.SplitHostPort(targetURI)
		if err != nil {
			host = targetURI
			portStr = "443"
		}
		portNum, err := strconv.Atoi(portStr)
		if err != nil || portNum <= 0 || portNum > 65535 {
			portNum = 443
		}

		d := s.getDialer()
		dialCtx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
		defer cancel()

		up, err := d.DialContext(dialCtx, "tcp", net.JoinHostPort(host, strconv.Itoa(portNum)))
		if err != nil {
			_, _ = c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
			return
		}
		if !s.trackCloser(up) {
			return
		}
		defer func() {
			s.untrackCloser(up)
			_ = up.Close()
		}()

		if _, err := c.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
			return
		}
		if len(restPayload) > 0 {
			if _, err := up.Write(restPayload); err != nil {
				return
			}
		}

		done := make(chan struct{}, 2)
		go func() {
			_, _ = io.Copy(up, c)
			done <- struct{}{}
		}()
		go func() {
			_, _ = io.Copy(c, up)
			done <- struct{}{}
		}()
		select {
		case <-done:
		case <-s.ctx.Done():
		}
		return
	}

	// Plain HTTP proxy request (e.g. GET http://host/path HTTP/1.1)
	hostHeader := extractHTTPHostHeader(buf[:headerEnd])
	host := hostHeader
	portStr := "80"
	relPath := targetURI

	if strings.HasPrefix(strings.ToLower(targetURI), "http://") {
		withoutScheme := targetURI[7:]
		slashIdx := strings.IndexByte(withoutScheme, '/')
		var hostPort string
		if slashIdx >= 0 {
			hostPort = withoutScheme[:slashIdx]
			relPath = withoutScheme[slashIdx:]
		} else {
			hostPort = withoutScheme
			relPath = "/"
		}
		if h, p, err := net.SplitHostPort(hostPort); err == nil {
			host = h
			portStr = p
		} else if hostPort != "" {
			host = hostPort
		}
	}
	if host == "" {
		return
	}
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		portStr = p
	}

	s.noteClientConnected()
	defer s.noteClientDisconnected()

	d := s.getDialer()
	dialCtx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()

	up, err := d.DialContext(dialCtx, "tcp", net.JoinHostPort(host, portStr))
	if err != nil {
		_, _ = c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	if !s.trackCloser(up) {
		return
	}
	defer func() {
		s.untrackCloser(up)
		_ = up.Close()
	}()

	var rebuilt strings.Builder
	rebuilt.WriteString(parts[0] + " " + relPath + " " + protoVer + "\r\n")
	for _, line := range lines[1:] {
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "proxy-connection:") {
			continue
		}
		rebuilt.WriteString(line + "\r\n")
	}
	rebuilt.WriteString("\r\n")

	if _, err := up.Write([]byte(rebuilt.String())); err != nil {
		return
	}
	if len(restPayload) > 0 {
		if _, err := up.Write(restPayload); err != nil {
			return
		}
	}

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(up, c)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(c, up)
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-s.ctx.Done():
	}
}

func (s *socks5Server) handleTCPConnect(c net.Conn, host string, port uint16) {
	d := s.getDialer()
	var initialPayload []byte

	// If mihomo forwarded a raw unmapped Fake-IP (198.18.0.0/15), accept the SOCKS5
	// connect first and peek TLS ClientHello SNI or HTTP Host header to recover the domain.
	if isFakeIPString(host) {
		sendSocksReply(c, 0x00, net.IPv4(127, 0, 0, 1), 0)
		peekBuf := make([]byte, 4096)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, rerr := c.Read(peekBuf)
		_ = c.SetReadDeadline(time.Time{})
		if rerr != nil || n == 0 {
			return
		}
		initialPayload = peekBuf[:n]
		sniffed := sniffDomainFromPayload(initialPayload)
		if sniffed == "" {
			return
		}
		host = sniffed
	}

	dialCtx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()

	target := net.JoinHostPort(host, strconv.Itoa(int(port)))
	up, err := d.DialContext(dialCtx, "tcp", target)
	if err != nil {
		if len(initialPayload) == 0 {
			sendSocksReply(c, 0x05, net.IPv4zero, 0)
		}
		return
	}
	if !s.trackCloser(up) {
		return
	}
	defer func() {
		s.untrackCloser(up)
		_ = up.Close()
	}()

	if len(initialPayload) == 0 {
		sendSocksReply(c, 0x00, net.IPv4(127, 0, 0, 1), 0)
	} else {
		if _, werr := up.Write(initialPayload); werr != nil {
			return
		}
	}

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(up, c)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(c, up)
		done <- struct{}{}
	}()
	select {
	case <-done:
	case <-s.ctx.Done():
	}
}

// sniffDomainFromPayload extracts the server name from a TLS ClientHello (SNI extension)
// or an HTTP Host header when mihomo sends a raw Fake-IP (198.18.0.0/15).
func sniffDomainFromPayload(data []byte) string {
	if sni := extractTLSClientHelloSNI(data); sni != "" {
		return sni
	}
	return extractHTTPHostHeader(data)
}

func extractTLSClientHelloSNI(b []byte) string {
	// TLS record header: ContentType(0x16 Handshake), Version(2), Length(2)
	if len(b) < 43 || b[0] != 0x16 {
		return ""
	}
	recLen := int(binary.BigEndian.Uint16(b[3:5]))
	if len(b) < 5+recLen {
		recLen = len(b) - 5
	}
	p := b[5 : 5+recLen]
	// HandshakeType(0x01 ClientHello), Length(3), Version(2), Random(32)
	if len(p) < 38 || p[0] != 0x01 {
		return ""
	}
	pos := 38
	if pos >= len(p) {
		return ""
	}
	sessIDLen := int(p[pos])
	pos += 1 + sessIDLen
	if pos+2 > len(p) {
		return ""
	}
	cipherLen := int(binary.BigEndian.Uint16(p[pos : pos+2]))
	pos += 2 + cipherLen
	if pos+1 > len(p) {
		return ""
	}
	compLen := int(p[pos])
	pos += 1 + compLen
	if pos+2 > len(p) {
		return ""
	}
	extTotalLen := int(binary.BigEndian.Uint16(p[pos : pos+2]))
	pos += 2
	end := pos + extTotalLen
	if end > len(p) {
		end = len(p)
	}
	for pos+4 <= end {
		extType := binary.BigEndian.Uint16(p[pos : pos+2])
		extLen := int(binary.BigEndian.Uint16(p[pos+2 : pos+4]))
		pos += 4
		if pos+extLen > end {
			break
		}
		if extType == 0x0000 && extLen >= 5 {
			listLen := int(binary.BigEndian.Uint16(p[pos : pos+2]))
			q := pos + 2
			listEnd := q + listLen
			if listEnd > pos+extLen {
				listEnd = pos + extLen
			}
			for q+3 <= listEnd {
				nameType := p[q]
				nameLen := int(binary.BigEndian.Uint16(p[q+1 : q+3]))
				q += 3
				if q+nameLen > listEnd {
					break
				}
				if nameType == 0x00 && nameLen > 0 {
					return strings.TrimSpace(string(p[q : q+nameLen]))
				}
				q += nameLen
			}
		}
		pos += extLen
	}
	return ""
}

func extractHTTPHostHeader(b []byte) string {
	idx := bytes.Index(b, []byte("\r\n"))
	if idx <= 0 {
		return ""
	}
	lines := strings.Split(string(b), "\r\n")
	for _, line := range lines[1:] {
		if line == "" {
			break
		}
		if len(line) > 5 && strings.EqualFold(line[:5], "Host:") {
			h := strings.TrimSpace(line[5:])
			if hostOnly, _, err := net.SplitHostPort(h); err == nil {
				return hostOnly
			}
			return h
		}
	}
	return ""
}

func (s *socks5Server) handleUDPAssociate(tcpConn net.Conn) {
	udpLn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		sendSocksReply(tcpConn, 0x01, net.IPv4zero, 0)
		return
	}
	if !s.trackCloser(udpLn) {
		return
	}
	defer func() {
		s.untrackCloser(udpLn)
		_ = udpLn.Close()
	}()

	localAddr := udpLn.LocalAddr().(*net.UDPAddr)
	sendSocksReply(tcpConn, 0x00, net.IPv4(127, 0, 0, 1), uint16(localAddr.Port))

	assocCtx, assocCancel := context.WithCancel(s.ctx)
	defer assocCancel()

	go func() {
		<-assocCtx.Done()
		_ = udpLn.Close()
		_ = tcpConn.Close()
	}()

	go func() {
		buf := make([]byte, 16)
		for {
			if _, rerr := tcpConn.Read(buf); rerr != nil {
				assocCancel()
				return
			}
		}
	}()

	var (
		mu         sync.Mutex
		upstreams  = make(map[string]net.Conn)
		clientAddr *net.UDPAddr
	)
	defer func() {
		mu.Lock()
		for _, u := range upstreams {
			s.untrackCloser(u)
			_ = u.Close()
		}
		mu.Unlock()
	}()

	buf := make([]byte, 65535)
	for {
		n, cAddr, rerr := udpLn.ReadFromUDP(buf)
		if rerr != nil {
			return
		}
		mu.Lock()
		clientAddr = cAddr
		mu.Unlock()

		host, port, payload, perr := parseSocksUDPDatagram(buf[:n])
		if perr != nil || len(payload) == 0 {
			continue
		}

		dstKey := net.JoinHostPort(host, strconv.Itoa(int(port)))
		mu.Lock()
		up, ok := upstreams[dstKey]
		mu.Unlock()

		if !ok {
			d := s.getDialer()
			dialHost := host
			if net.ParseIP(host) == nil {
				rCtx, rCancel := context.WithTimeout(assocCtx, 5*time.Second)
				ips, lerr := d.LookupContextHost(rCtx, host)
				rCancel()
				if lerr != nil || len(ips) == 0 {
					continue
				}
				dialHost = ips[0]
			}
			dCtx, dCancel := context.WithTimeout(assocCtx, 8*time.Second)
			newUp, derr := d.DialContext(dCtx, "udp", net.JoinHostPort(dialHost, strconv.Itoa(int(port))))
			dCancel()
			if derr != nil {
				continue
			}
			if !s.trackCloser(newUp) {
				continue
			}

			mu.Lock()
			if existing, exists := upstreams[dstKey]; exists {
				s.untrackCloser(newUp)
				_ = newUp.Close()
				up = existing
			} else {
				upstreams[dstKey] = newUp
				up = newUp
				go func(key, h string, p uint16, conn net.Conn) {
					defer func() {
						s.untrackCloser(conn)
						_ = conn.Close()
						mu.Lock()
						delete(upstreams, key)
						mu.Unlock()
					}()
					rbuf := make([]byte, 65535)
					for {
						_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
						rn, err := conn.Read(rbuf)
						if err != nil {
							return
						}
						pkt, err := buildSocksUDPDatagram(h, p, rbuf[:rn])
						if err != nil {
							return
						}
						mu.Lock()
						ca := clientAddr
						mu.Unlock()
						if ca != nil {
							_, _ = udpLn.WriteToUDP(pkt, ca)
						}
					}
				}(dstKey, host, port, up)
			}
			mu.Unlock()
		}

		_, _ = up.Write(payload)
	}
}

func readSocksAddr(r io.Reader, atyp byte) (string, uint16, error) {
	var host string
	switch atyp {
	case 0x01:
		b := make([]byte, 4)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", 0, err
		}
		host = net.IP(b).String()
	case 0x03:
		lb := make([]byte, 1)
		if _, err := io.ReadFull(r, lb); err != nil {
			return "", 0, err
		}
		b := make([]byte, lb[0])
		if _, err := io.ReadFull(r, b); err != nil {
			return "", 0, err
		}
		host = string(b)
	case 0x04:
		b := make([]byte, 16)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", 0, err
		}
		host = net.IP(b).String()
	default:
		return "", 0, errors.New("unsupported atyp")
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(r, pb); err != nil {
		return "", 0, err
	}
	return host, binary.BigEndian.Uint16(pb), nil
}

func sendSocksReply(w io.Writer, rep byte, ip net.IP, port uint16) {
	ip4 := ip.To4()
	if ip4 == nil {
		ip4 = net.IPv4zero
	}
	_, _ = w.Write([]byte{0x05, rep, 0x00, 0x01, ip4[0], ip4[1], ip4[2], ip4[3], byte(port >> 8), byte(port)})
}

func parseSocksUDPDatagram(pkt []byte) (string, uint16, []byte, error) {
	if len(pkt) < 7 || pkt[0] != 0x00 || pkt[1] != 0x00 || pkt[2] != 0x00 {
		return "", 0, nil, errors.New("invalid socks5 udp header")
	}
	pos := 4
	var host string
	switch pkt[3] {
	case 0x01:
		if len(pkt) < pos+6 {
			return "", 0, nil, errors.New("short ipv4")
		}
		host = net.IP(pkt[pos : pos+4]).String()
		pos += 4
	case 0x03:
		if len(pkt) < pos+1 {
			return "", 0, nil, errors.New("short domain len")
		}
		dlen := int(pkt[pos])
		pos++
		if len(pkt) < pos+dlen+2 {
			return "", 0, nil, errors.New("short domain")
		}
		host = string(pkt[pos : pos+dlen])
		pos += dlen
	case 0x04:
		if len(pkt) < pos+18 {
			return "", 0, nil, errors.New("short ipv6")
		}
		host = net.IP(pkt[pos : pos+16]).String()
		pos += 16
	default:
		return "", 0, nil, errors.New("unsupported atyp")
	}
	port := binary.BigEndian.Uint16(pkt[pos : pos+2])
	return host, port, pkt[pos+2:], nil
}

func buildSocksUDPDatagram(host string, port uint16, payload []byte) ([]byte, error) {
	out := []byte{0x00, 0x00, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			out = append(out, 0x01)
			out = append(out, ip4...)
		} else {
			out = append(out, 0x04)
			out = append(out, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return nil, errors.New("domain too long")
		}
		out = append(out, 0x03, byte(len(host)))
		out = append(out, []byte(host)...)
	}
	out = append(out, byte(port>>8), byte(port))
	out = append(out, payload...)
	return out, nil
}
