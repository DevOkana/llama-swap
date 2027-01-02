package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

func newExtraListeners(t *testing.T, handler http.HandlerFunc) *extraListeners {
	e := &extraListeners{handler: handler, closeTimeout: 5 * time.Second, warnf: t.Logf}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		e.Shutdown(ctx)
	})
	return e
}

func TestExtraListeners_AddAndRemoveWithoutDroppingRequests(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	e := newExtraListeners(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			<-finish
		}
		io.WriteString(w, "ok")
	})
	a, b := freeAddr(t), freeAddr(t)
	e.Apply([]string{a})
	slow := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + a + "/slow")
		if err != nil {
			slow <- err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		slow <- string(body)
	}()
	<-started

	e.Apply([]string{b})
	_, err := net.Dial("tcp", a)
	require.Error(t, err, "the removed address takes no new connections")
	resp, err := http.Get("http://" + b)
	require.NoError(t, err)
	resp.Body.Close()
	close(finish)
	assert.Equal(t, "ok", <-slow)
}

func TestExtraListeners_TakenAddressIsReportedAndRetried(t *testing.T) {
	e := newExtraListeners(t, func(w http.ResponseWriter, r *http.Request) {})
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	good, bad := freeAddr(t), taken.Addr().String()

	e.Apply([]string{bad, good})
	status := e.Status()
	require.Len(t, status, 2)
	assert.False(t, status[0].Open)
	assert.NotEmpty(t, status[0].Error)
	assert.True(t, status[1].Open)

	require.NoError(t, taken.Close())
	e.Apply([]string{bad, good})
	assert.True(t, e.Status()[0].Open)
	assert.Empty(t, e.Status()[0].Error)
}

func TestExtraListeners_SamePortOnAnotherHost(t *testing.T) {
	e := newExtraListeners(t, func(w http.ResponseWriter, r *http.Request) {})
	_, port, _ := net.SplitHostPort(freeAddr(t))
	for _, addr := range []string{":" + port, "127.0.0.1:" + port, ":" + port} {
		e.Apply([]string{addr})
		assert.True(t, e.Status()[0].Open, "%s: %s", addr, e.Status()[0].Error)
	}
}
