package network

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"strings"
	"sync"
	"time"
)

// PprofServer serves net/http/pprof exclusively on a validated loopback address.
type PprofServer struct {
	listener net.Listener
	server   *http.Server
	wg       sync.WaitGroup
}

// ValidateLoopbackAddr checks that addr is a host:port whose host is localhost or a loopback IP.
func ValidateLoopbackAddr(addr string) error {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return fmt.Errorf("pprof address is empty")
	}
	host, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return fmt.Errorf("invalid pprof address %q: %w", addr, err)
	}
	if strings.TrimSpace(port) == "" {
		return fmt.Errorf("invalid pprof address %q: missing port", addr)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("refusing non-loopback pprof address %q: empty host binds all interfaces", addr)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing non-loopback pprof address %q", addr)
	}
	return nil
}

// StartLoopbackPprof starts an isolated pprof HTTP server when addr is non-empty.
// Non-loopback addresses are rejected without binding a socket.
func StartLoopbackPprof(addr string) (*PprofServer, error) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return nil, nil
	}
	if err := ValidateLoopbackAddr(trimmed); err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", trimmed)
	if err != nil {
		return nil, fmt.Errorf("listen pprof on %s: %w", trimmed, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	srv := &http.Server{
		Addr:              l.Addr().String(),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ps := &PprofServer{listener: l, server: srv}
	ps.wg.Add(1)
	go func() {
		defer ps.wg.Done()
		if err := srv.Serve(l); err != nil && err != http.ErrServerClosed {
			log.Printf("[PPROF] Server error: %v", err)
		}
	}()
	return ps, nil
}

// Addr returns the bound listener address.
func (p *PprofServer) Addr() net.Addr {
	if p == nil || p.listener == nil {
		return nil
	}
	return p.listener.Addr()
}

// Stop gracefully shuts down the pprof HTTP server.
func (p *PprofServer) Stop(ctx context.Context) error {
	if p == nil || p.server == nil {
		return nil
	}
	err := p.server.Shutdown(ctx)
	p.wg.Wait()
	return err
}
