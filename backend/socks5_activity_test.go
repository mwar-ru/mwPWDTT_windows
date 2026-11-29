package backend

import (
	"net"
	"testing"
	"time"
)

func TestSocks5ClientActivityCallback(t *testing.T) {
	srv, err := startSocks5Server("127.0.0.1:0", directDialer{})
	if err != nil {
		t.Fatalf("startSocks5Server: %v", err)
	}
	defer srv.Close()
	srv.setIdleGrace(60 * time.Millisecond)

	events := make(chan bool, 8)
	srv.SetOnClientActive(func(active bool) {
		events <- active
	})

	select {
	case v := <-events:
		if v {
			t.Fatalf("expected initial active=false, got true")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for initial callback")
	}

	probe, err := net.DialTimeout("tcp", srv.Addr(), time.Second)
	if err != nil {
		t.Fatalf("dial probe: %v", err)
	}
	_, _ = probe.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	_ = probe.Close()
	select {
	case v := <-events:
		t.Fatalf("non-SOCKS5 probe unexpectedly emitted %v", v)
	case <-time.After(80 * time.Millisecond):
	}

	c, err := net.DialTimeout("tcp", srv.Addr(), time.Second)
	if err != nil {
		t.Fatalf("dial socks5: %v", err)
	}
	if _, err := c.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		t.Fatalf("write greeting: %v", err)
	}
	resp := make([]byte, 2)
	if _, err := c.Read(resp); err != nil {
		t.Fatalf("read greeting resp: %v", err)
	}

	select {
	case v := <-events:
		if !v {
			t.Fatalf("expected active=true on SOCKS5 client connect, got false")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for active=true")
	}

	_ = c.Close()
	select {
	case v := <-events:
		if v {
			t.Fatalf("expected active=false after idle grace, got true")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for active=false")
	}
}
