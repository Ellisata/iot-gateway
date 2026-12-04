// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package tree

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apache/iotdb-client-go/client"
	"github.com/apache/iotdb-client-go/common"
	"github.com/apache/iotdb-client-go/rpc"
	"github.com/apache/thrift/lib/go/thrift"
)

const (
	rpcTimeout         = 10 * time.Second
	sessionWaitTimeout = 5 * time.Second
)

var (
	errSessionPoolClosed  = errors.New("session pool is closed")
	errSessionWaitTimeout = errors.New("timed out waiting for an RPC session")
)

type rpcSession struct {
	transport   thrift.TTransport
	service     *rpc.IClientRPCServiceClient
	sessionID   int64
	statementID int64
	rpcTimeout  time.Duration
	broken      atomic.Bool
	closeOnce   sync.Once
}

func newRPCSession(cfg *iotdbConfig) (*rpcSession, error) {
	return newRPCSessionWithTimeouts(cfg, connectTimeout, rpcTimeout, rpcTimeout)
}

func newRPCSessionWithTimeouts(cfg *iotdbConfig, connectTimeout, socketTimeout, callTimeout time.Duration) (*rpcSession, error) {
	thriftConfig := &thrift.TConfiguration{
		ConnectTimeout: connectTimeout,
		SocketTimeout:  socketTimeout,
		MaxFrameSize:   thrift.DEFAULT_MAX_FRAME_SIZE,
		MaxMessageSize: thrift.DEFAULT_MAX_MESSAGE_SIZE,
	}
	socket := thrift.NewTSocketConf(net.JoinHostPort(cfg.Host, cfg.port()), thriftConfig)
	transport := thrift.NewTFramedTransportConf(socket, thriftConfig)
	if err := transport.Open(); err != nil {
		return nil, err
	}

	protocolFactory := thrift.NewTBinaryProtocolFactoryConf(thriftConfig)
	input := protocolFactory.GetProtocol(transport)
	output := protocolFactory.GetProtocol(transport)
	session := &rpcSession{
		transport:  transport,
		service:    rpc.NewIClientRPCServiceClient(thrift.NewTStandardClient(input, output)),
		rpcTimeout: callTimeout,
	}

	password := cfg.Password
	var response *rpc.TSOpenSessionResp
	err := session.call(func() error {
		var callErr error
		response, callErr = session.service.OpenSession(context.Background(), &rpc.TSOpenSessionReq{
			ClientProtocol: rpc.TSProtocolVersion_IOTDB_SERVICE_PROTOCOL_V3,
			ZoneId:         cfg.TimeZone,
			Username:       cfg.Username,
			Password:       &password,
		})
		return callErr
	})
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("open session: %w", err)
	}
	if response == nil {
		_ = session.Close()
		return nil, errors.New("open session returned an empty response")
	}
	session.sessionID = response.GetSessionId()
	err = session.call(func() error {
		var callErr error
		session.statementID, callErr = session.service.RequestStatementId(context.Background(), session.sessionID)
		return callErr
	})
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("request statement ID: %w", err)
	}
	return session, nil
}

func (s *rpcSession) ExecuteNonQueryStatement(statement string) error {
	fetchSize := int32(1024)
	var response *rpc.TSExecuteStatementResp
	err := s.call(func() error {
		var callErr error
		response, callErr = s.service.ExecuteStatementV2(context.Background(), &rpc.TSExecuteStatementReq{
			SessionId:   s.sessionID,
			Statement:   statement,
			StatementId: s.statementID,
			FetchSize:   &fetchSize,
		})
		return callErr
	})
	if err != nil {
		return err
	}
	if response == nil || response.Status == nil {
		return errors.New("statement response has no status")
	}
	return client.VerifySuccess(response.Status)
}

func (s *rpcSession) CreateMultiTimeseries(paths []string, fields []schemaField) error {
	if len(paths) != len(fields) {
		return errors.New("timeseries paths and schema fields do not match")
	}
	dataTypes := make([]int32, len(fields))
	encodings := make([]int32, len(fields))
	compressors := make([]int32, len(fields))
	for i, field := range fields {
		dataTypes[i] = int32(field.dataType)
		encodings[i] = int32(field.encoding)
		compressors[i] = int32(field.compressor)
	}

	var response *common.TSStatus
	err := s.call(func() error {
		var callErr error
		response, callErr = s.service.CreateMultiTimeseries(context.Background(), &rpc.TSCreateMultiTimeseriesReq{
			SessionId:   s.sessionID,
			Paths:       paths,
			DataTypes:   dataTypes,
			Encodings:   encodings,
			Compressors: compressors,
		})
		return callErr
	})
	if err != nil {
		return err
	}
	if response == nil {
		return errors.New("create timeseries returned an empty response")
	}
	if allCreateErrorsAreExistingTimeseries(response, paths) {
		return nil
	}
	return client.VerifySuccess(response)
}

func (s *rpcSession) InsertRecords(deviceIDs []string, measurements [][]string, dataTypes [][]client.TSDataType, values [][]any, timestamps []int64) error {
	if len(deviceIDs) != len(measurements) || len(deviceIDs) != len(dataTypes) ||
		len(deviceIDs) != len(values) || len(deviceIDs) != len(timestamps) {
		return errors.New("insert record dimensions do not match")
	}
	encoded := make([][]byte, len(deviceIDs))
	for i := range deviceIDs {
		row, err := encodeRowValues(dataTypes[i], values[i], measurements[i])
		if err != nil {
			return fmt.Errorf("encode row %d: %w", i, err)
		}
		encoded[i] = row
	}

	aligned := false
	var response *common.TSStatus
	err := s.call(func() error {
		var callErr error
		response, callErr = s.service.InsertRecords(context.Background(), &rpc.TSInsertRecordsReq{
			SessionId:        s.sessionID,
			PrefixPaths:      deviceIDs,
			MeasurementsList: measurements,
			ValuesList:       encoded,
			Timestamps:       timestamps,
			IsAligned:        &aligned,
		})
		return callErr
	})
	if err != nil {
		return err
	}
	if response == nil {
		return errors.New("insert records returned an empty response")
	}
	return client.VerifySuccess(response)
}

func (s *rpcSession) call(call func() error) error {
	timeout := s.rpcTimeout
	if timeout <= 0 {
		timeout = rpcTimeout
	}
	result := make(chan error, 1)
	go func() {
		result <- call()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-result:
		if err != nil {
			s.broken.Store(true)
		}
		return err
	case <-timer.C:
		s.broken.Store(true)
		_ = s.Close()
		<-result
		return fmt.Errorf("RPC exceeded %s", timeout)
	}
}

func allCreateErrorsAreExistingTimeseries(status *common.TSStatus, paths []string) bool {
	if status == nil || status.Code != client.MultipleError || len(status.SubStatus) == 0 {
		return false
	}

	allowed := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		allowed[path] = struct{}{}
	}
	duplicates := make(map[string]struct{})
	for _, subStatus := range status.SubStatus {
		if subStatus == nil {
			return false
		}
		if subStatus.Code == client.SuccessStatus || subStatus.Code == client.RedirectionRecommend {
			continue
		}
		if subStatus.Code != client.TimeseriesAlreadyExist {
			return false
		}
		path, ok := existingTimeseriesPath(subStatus.GetMessage(), allowed)
		if !ok {
			return false
		}
		if _, duplicate := duplicates[path]; duplicate {
			return false
		}
		duplicates[path] = struct{}{}
	}
	return len(duplicates) > 0
}

func existingTimeseriesPath(message string, allowed map[string]struct{}) (string, bool) {
	message = strings.TrimSpace(message)
	for path := range allowed {
		if message == fmt.Sprintf("Path [%s] already exist", path) || message == fmt.Sprintf("Path [%s] already exists", path) {
			return path, true
		}
	}
	return "", false
}

func encodeRowValues(dataTypes []client.TSDataType, values []any, measurements []string) ([]byte, error) {
	if len(dataTypes) != len(values) || len(dataTypes) != len(measurements) {
		return nil, errors.New("measurement, type, and value counts do not match")
	}
	var encoded bytes.Buffer
	for i, dataType := range dataTypes {
		if err := encoded.WriteByte(byte(dataType)); err != nil {
			return nil, err
		}
		value := values[i]
		var err error
		switch dataType {
		case client.BOOLEAN:
			boolean, ok := value.(bool)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects bool, got %T", measurements[i], value)
			}
			if boolean {
				encoded.WriteByte(1)
			} else {
				encoded.WriteByte(0)
			}
		case client.INT32:
			integer, ok := value.(int32)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects int32, got %T", measurements[i], value)
			}
			err = binary.Write(&encoded, binary.BigEndian, integer)
		case client.INT64, client.TIMESTAMP:
			integer, ok := value.(int64)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects int64, got %T", measurements[i], value)
			}
			err = binary.Write(&encoded, binary.BigEndian, integer)
		case client.FLOAT:
			floating, ok := value.(float32)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects float32, got %T", measurements[i], value)
			}
			err = binary.Write(&encoded, binary.BigEndian, floating)
		case client.DOUBLE:
			floating, ok := value.(float64)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects float64, got %T", measurements[i], value)
			}
			err = binary.Write(&encoded, binary.BigEndian, floating)
		case client.TEXT, client.STRING:
			text, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("measurement %s expects string, got %T", measurements[i], value)
			}
			if len(text) > int(^uint32(0)>>1) {
				return nil, fmt.Errorf("measurement %s exceeds the maximum text length", measurements[i])
			}
			if err := binary.Write(&encoded, binary.BigEndian, int32(len(text))); err != nil {
				return nil, err
			}
			_, err = encoded.WriteString(text)
		default:
			return nil, fmt.Errorf("measurement %s has unsupported data type %d", measurements[i], dataType)
		}
		if err != nil {
			return nil, err
		}
	}
	return encoded.Bytes(), nil
}

func (s *rpcSession) Close() error {
	var err error
	s.closeOnce.Do(func() {
		err = s.transport.Close()
	})
	return err
}

func requiresReconnect(err error) bool {
	if err == nil {
		return false
	}
	var executionError *client.ExecutionError
	if errors.As(err, &executionError) {
		return executionError.Code == client.DatabaseNotExist || executionError.Code == client.PathNotExist
	}
	var batchError *client.BatchError
	if errors.As(err, &batchError) {
		for _, status := range batchError.GetStatuses() {
			if status != nil && (status.Code == client.DatabaseNotExist || status.Code == client.PathNotExist) {
				return true
			}
		}
		return false
	}
	return true
}

type rpcSessionPool struct {
	idle        chan *rpcSession
	activeSlots chan struct{}
	done        chan struct{}
	open        func() (*rpcSession, error)

	mu        sync.Mutex
	closed    bool
	sessions  map[*rpcSession]struct{}
	closeOnce sync.Once
}

func newRPCSessionPool(cfg *iotdbConfig, size int) *rpcSessionPool {
	if size < 1 {
		size = 1
	}
	return &rpcSessionPool{
		idle:        make(chan *rpcSession, size),
		activeSlots: make(chan struct{}, size),
		done:        make(chan struct{}),
		open:        func() (*rpcSession, error) { return newRPCSession(cfg) },
		sessions:    make(map[*rpcSession]struct{}),
	}
}

func (p *rpcSessionPool) GetSession() (*rpcSession, error) {
	timer := time.NewTimer(sessionWaitTimeout)
	defer timer.Stop()
	select {
	case p.activeSlots <- struct{}{}:
	case <-p.done:
		return nil, errSessionPoolClosed
	case <-timer.C:
		return nil, errSessionWaitTimeout
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		<-p.activeSlots
		return nil, errSessionPoolClosed
	}
	select {
	case session := <-p.idle:
		p.mu.Unlock()
		return session, nil
	default:
		p.mu.Unlock()
	}

	session, err := p.open()
	if err != nil {
		<-p.activeSlots
		return nil, err
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = session.Close()
		<-p.activeSlots
		return nil, errSessionPoolClosed
	}
	p.sessions[session] = struct{}{}
	p.mu.Unlock()
	return session, nil
}

func (p *rpcSessionPool) PutBack(session *rpcSession) {
	p.mu.Lock()
	if p.closed || session.broken.Load() {
		delete(p.sessions, session)
		p.mu.Unlock()
		_ = session.Close()
	} else {
		p.idle <- session
		p.mu.Unlock()
	}
	<-p.activeSlots
}

func (p *rpcSessionPool) Close() {
	p.closeOnce.Do(func() {
		close(p.done)
		p.mu.Lock()
		p.closed = true
		sessions := make([]*rpcSession, 0, len(p.sessions))
		for session := range p.sessions {
			sessions = append(sessions, session)
		}
		p.sessions = make(map[*rpcSession]struct{})
		p.mu.Unlock()
		for _, session := range sessions {
			_ = session.Close()
		}
	})
}
