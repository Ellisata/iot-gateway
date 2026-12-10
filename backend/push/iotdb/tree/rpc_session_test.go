// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package tree

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/client"
	"github.com/apache/iotdb-client-go/common"
	"github.com/apache/thrift/lib/go/thrift"
)

func TestRPCSessionCallTimesOutWithoutResponse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	accepted := make(chan net.Conn, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		accepted <- connection
	}()

	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := parseConfig(fmt.Sprintf(`{"host":%q,"port":%q,"timeZone":"UTC"}`, host, port))
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	peerClosed := make(chan error, 1)
	started := time.Now()
	go func() {
		_, openErr := newRPCSessionWithTimeouts(cfg, time.Second, 5*time.Second, 75*time.Millisecond)
		result <- openErr
	}()

	var connection net.Conn
	select {
	case connection = <-accepted:
	case <-time.After(time.Second):
		t.Fatal("connection was not accepted")
	}
	defer connection.Close()
	go func() {
		var frameHeader [4]byte
		if _, readErr := io.ReadFull(connection, frameHeader[:]); readErr != nil {
			peerClosed <- readErr
			return
		}
		frame := make([]byte, binary.BigEndian.Uint32(frameHeader[:]))
		if _, readErr := io.ReadFull(connection, frame); readErr != nil {
			peerClosed <- readErr
			return
		}
		var nextByte [1]byte
		_, readErr := connection.Read(nextByte[:])
		peerClosed <- readErr
	}()

	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "RPC exceeded") {
			t.Fatalf("session open error = %v, want RPC timeout", err)
		}
		if time.Since(started) > time.Second {
			t.Fatalf("RPC timeout took %s", time.Since(started))
		}
	case <-time.After(time.Second):
		t.Fatal("session open did not stop after the RPC timeout")
	}
	select {
	case err := <-peerClosed:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("peer read error after RPC timeout = %v, want EOF", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RPC timeout did not close the real Thrift connection")
	}
}

func TestRPCSessionPoolCloseInterruptsActiveRequest(t *testing.T) {
	transport := &blockingTransport{
		closed:  make(chan struct{}),
		started: make(chan struct{}),
	}
	session := &rpcSession{transport: transport, rpcTimeout: time.Minute}
	pool := newRPCSessionPool(&iotdbConfig{}, 1)
	pool.open = func() (*rpcSession, error) { return session, nil }

	activeSession, err := pool.GetSession()
	if err != nil {
		t.Fatal(err)
	}
	requestDone := make(chan error, 1)
	go func() {
		requestDone <- activeSession.call(func() error {
			_, readErr := transport.Read(make([]byte, 1))
			return readErr
		})
	}()
	select {
	case <-transport.started:
	case <-time.After(time.Second):
		t.Fatal("request did not start reading")
	}

	waiterDone := make(chan error, 1)
	go func() {
		_, sessionErr := pool.GetSession()
		waiterDone <- sessionErr
	}()
	pool.Close()

	select {
	case err := <-requestDone:
		if err == nil {
			t.Fatal("closed request returned without an error")
		}
	case <-time.After(time.Second):
		t.Fatal("closing the pool did not interrupt the active request")
	}
	select {
	case err := <-waiterDone:
		if !errors.Is(err, errSessionPoolClosed) {
			t.Fatalf("waiting session error = %v, want closed-pool error", err)
		}
	case <-time.After(time.Second):
		t.Fatal("closing the pool did not wake a waiter")
	}
	pool.PutBack(activeSession)
	if len(pool.activeSlots) != 0 {
		t.Fatal("returning the interrupted session did not release its pool slot")
	}
}

func TestCreateTimeseriesDuplicateHandlingIsPrecise(t *testing.T) {
	path := "root.gateway.device.point.value_int"
	existingMessage := fmt.Sprintf("Path [%s] already exist", path)
	conflictMessage := fmt.Sprintf("Path [%s] already exist", path+".child")
	cases := []struct {
		name   string
		status *common.TSStatus
		want   bool
	}{
		{
			name: "existing exact path",
			status: &common.TSStatus{Code: client.MultipleError, SubStatus: []*common.TSStatus{
				{Code: client.TimeseriesAlreadyExist, Message: &existingMessage},
			}},
			want: true,
		},
		{
			name: "path prefix conflict",
			status: &common.TSStatus{Code: client.MultipleError, SubStatus: []*common.TSStatus{
				{Code: client.PathAlreadyExist, Message: &conflictMessage},
			}},
		},
		{
			name: "different timeseries path",
			status: &common.TSStatus{Code: client.MultipleError, SubStatus: []*common.TSStatus{
				{Code: client.TimeseriesAlreadyExist, Message: &conflictMessage},
			}},
		},
		{
			name:   "single status is not a batch result",
			status: &common.TSStatus{Code: client.TimeseriesAlreadyExist, Message: &existingMessage},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := allCreateErrorsAreExistingTimeseries(test.status, []string{path}); got != test.want {
				t.Fatalf("duplicate handling = %v, want %v", got, test.want)
			}
		})
	}
}

func TestRequiresReconnectOnlyForTransportAndMissingSchema(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "transport error", err: net.ErrClosed, want: true},
		{name: "database missing", err: &client.ExecutionError{Code: client.DatabaseNotExist}, want: true},
		{name: "series missing", err: &client.ExecutionError{Code: client.PathNotExist}, want: true},
		{name: "schema prefix conflict", err: &client.ExecutionError{Code: client.PathAlreadyExist}, want: false},
		{name: "permission error", err: &client.ExecutionError{Code: client.SemanticError}, want: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := requiresReconnect(test.err); got != test.want {
				t.Fatalf("reconnect = %v, want %v", got, test.want)
			}
		})
	}
}

type blockingTransport struct {
	closed    chan struct{}
	started   chan struct{}
	closeOnce sync.Once
	startOnce sync.Once
}

func (t *blockingTransport) Open() error { return nil }

func (t *blockingTransport) IsOpen() bool {
	select {
	case <-t.closed:
		return false
	default:
		return true
	}
}

func (t *blockingTransport) Close() error {
	t.closeOnce.Do(func() { close(t.closed) })
	return nil
}

func (t *blockingTransport) Read([]byte) (int, error) {
	t.startOnce.Do(func() { close(t.started) })
	<-t.closed
	return 0, net.ErrClosed
}

func (t *blockingTransport) Write(value []byte) (int, error) { return len(value), nil }

func (t *blockingTransport) Flush(context.Context) error { return nil }

func (t *blockingTransport) RemainingBytes() uint64 { return 0 }

var _ thrift.TTransport = (*blockingTransport)(nil)
