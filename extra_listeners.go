package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/mostlygeek/llama-swap/internal/modelmanager"
)

// extraListeners serves the extraListen addresses. They come and go with config
// reloads while the -listen address stays open, so an address that is wrong or
// taken never leaves llama-swap unreachable.
type extraListeners struct {
	handler http.Handler
	cert    *tls.Certificate // nil without TLS
	// closeTimeout bounds how long a removed address finishes its requests.
	closeTimeout time.Duration
	warnf        func(format string, args ...any)

	mu      sync.Mutex
	wanted  []string
	servers map[string]*extraServer
	failed  map[string]string
	closing sync.WaitGroup
}

type extraServer struct {
	*http.Server
	listener net.Listener
}

// Apply opens the addresses that are missing and closes the ones left out.
func (e *extraListeners) Apply(addrs []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.wanted = slices.Clone(addrs)
	for addr, srv := range e.servers {
		if !slices.Contains(addrs, addr) {
			delete(e.servers, addr)
			srv.listener.Close() // now, because a new address may use the same port
			e.closing.Go(func() { e.close(srv) })
		}
	}
	e.failed = map[string]string{}
	for _, addr := range addrs {
		if e.servers[addr] != nil {
			continue
		}
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			e.failed[addr] = err.Error()
			e.warnf("extraListen: %v", err)
			continue
		}
		if e.servers == nil {
			e.servers = map[string]*extraServer{}
		}
		srv := &extraServer{&http.Server{Addr: addr, Handler: e.handler}, listener}
		e.servers[addr] = srv
		go e.serve(srv)
	}
}

func (e *extraListeners) serve(srv *extraServer) {
	err := serveHTTP(srv.Server, srv.listener, e.cert)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.servers[srv.Addr] != srv {
		return // closed on purpose
	}
	delete(e.servers, srv.Addr)
	e.failed[srv.Addr] = err.Error()
	e.warnf("extraListen %s: %v", srv.Addr, err)
}

func (e *extraListeners) close(srv *extraServer) {
	ctx, cancel := context.WithTimeout(context.Background(), e.closeTimeout)
	defer cancel()
	if srv.Shutdown(ctx) != nil {
		srv.Close()
	}
}

// Shutdown closes every address and waits for the requests they are serving.
func (e *extraListeners) Shutdown(ctx context.Context) {
	e.mu.Lock()
	servers := e.servers
	e.servers, e.wanted = nil, nil
	e.mu.Unlock()
	for _, srv := range servers {
		e.closing.Go(func() {
			if srv.Shutdown(ctx) != nil {
				srv.Close()
			}
		})
	}
	done := make(chan struct{})
	go func() { e.closing.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Status lists the configured addresses in order and why one is not open.
func (e *extraListeners) Status() []modelmanager.ListenStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]modelmanager.ListenStatus, 0, len(e.wanted))
	for _, addr := range e.wanted {
		out = append(out, modelmanager.ListenStatus{Address: addr, Open: e.servers[addr] != nil, Error: e.failed[addr]})
	}
	return out
}
