// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package tree

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apache/iotdb-client-go/client"
	"gorm.io/gorm"

	"iot-gateway/logger"
	"iot-gateway/model/po"
	"iot-gateway/push"
)

func init() {
	push.RegisterType(push.ChannelTypeMeta{
		Type:  "iotdb-tree",
		Label: "Apache IoTDB Tree",
	}, func(db *gorm.DB, ch *po.PushChannel) (push.Channel, error) {
		return newIoTDBChannel(db, ch)
	})
}

const (
	reconnectInterval = 5 * time.Second
	connectTimeout    = 5 * time.Second
)

type iotdbChannel struct {
	id          string
	name        string
	channelType string
	cfg         *iotdbConfig
	sig         string

	ob        *push.Outbox
	recent    *push.RecentRing
	rowsCount atomic.Uint64
	connected atomic.Bool

	poolMu sync.RWMutex
	pool   *rpcSessionPool

	schemaMu    sync.Mutex
	schemaLocks map[string]*sync.Mutex
	schemas     map[string]struct{}

	done    chan struct{}
	mu      sync.Mutex
	running bool
}

func (ch *iotdbChannel) ChannelID() string            { return ch.id }
func (ch *iotdbChannel) ConfigSig() string            { return ch.sig }
func (ch *iotdbChannel) Connected() bool              { return ch.connected.Load() }
func (ch *iotdbChannel) IsTimeSeries() bool           { return true }
func (ch *iotdbChannel) Enqueue(batch push.PushBatch) { ch.ob.Enqueue(batch) }

func newIoTDBChannel(db *gorm.DB, stored *po.PushChannel) (*iotdbChannel, error) {
	cfg, err := parseConfig(stored.ConfigJSON)
	if err != nil {
		return nil, err
	}
	typ := stored.Type
	if typ == "" {
		typ = "iotdb-tree"
	}
	ch := &iotdbChannel{
		id:          stored.ID,
		name:        stored.Name,
		channelType: typ,
		cfg:         cfg,
		sig:         stored.ID + "|" + stored.Name + "|" + stored.ConfigJSON,
		recent:      push.NewRecentRing(push.RecentPushRingSize),
		schemaLocks: make(map[string]*sync.Mutex),
		schemas:     make(map[string]struct{}),
	}
	ch.ob = push.NewOutbox(push.OutboxConfig{
		Tag:          "iotdb",
		ID:           stored.ID,
		Name:         stored.Name,
		DB:           db,
		SpoolEnabled: cfg.spoolEnabled(),
		SpoolCap:     cfg.spoolBatchCap(),
		Conn:         ch,
	})
	return ch, nil
}

func (ch *iotdbChannel) TestConnectivity() error {
	session, err := newRPCSession(ch.cfg)
	if err != nil {
		return fmt.Errorf("iotdb: connect failed: %w", err)
	}
	defer session.Close()
	if err := ch.ensureDatabase(session); err != nil {
		return fmt.Errorf("iotdb: ensure database failed: %w", err)
	}
	return nil
}

func (ch *iotdbChannel) sessionConfig() *client.Config {
	return &client.Config{
		Host:            ch.cfg.Host,
		Port:            ch.cfg.port(),
		UserName:        ch.cfg.Username,
		Password:        ch.cfg.Password,
		FetchSize:       1024,
		TimeZone:        ch.cfg.TimeZone,
		ConnectRetryMax: 1,
	}
}

func (ch *iotdbChannel) Start() {
	ch.mu.Lock()
	if ch.running {
		ch.mu.Unlock()
		return
	}
	ch.running = true
	ch.done = make(chan struct{})
	ch.mu.Unlock()
	ch.ob.Start()
	go ch.run()
}

func (ch *iotdbChannel) Stop() {
	ch.mu.Lock()
	if !ch.running {
		ch.mu.Unlock()
		return
	}
	ch.running = false
	ch.mu.Unlock()

	ch.ob.Close()
	ch.poolMu.Lock()
	pool := ch.pool
	ch.pool = nil
	ch.poolMu.Unlock()
	if pool != nil {
		pool.Close()
	}
	<-ch.done
	ch.ob.Wait()
	ch.connected.Store(false)
}

func (ch *iotdbChannel) run() {
	defer close(ch.done)
	writer := &push.AggregateWriter{
		New:      func() push.Aggregator { return newInsertBuilder(ch.cfg.safeDatabase, ch.cfg.location) },
		Write:    ch.write,
		MaxRows:  ch.cfg.batchRows(),
		Interval: ch.cfg.batchInterval(),
		Observe:  ch.observeWrite,
	}
	var workers sync.WaitGroup
	for i := 0; i < ch.cfg.batchWorkers(); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			writer.Run(ch.ob)
		}()
	}
	if ch.ob.SpoolEnabled() {
		drainer := &push.GroupedDrainer{
			Tag:     "iotdb",
			Spool:   ch.ob.Spool(),
			New:     func() push.Aggregator { return newInsertBuilder(ch.cfg.safeDatabase, ch.cfg.location) },
			Write:   ch.write,
			MaxRows: ch.cfg.batchRows(),
			Observe: ch.observeWrite,
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			ch.ob.DrainLoop(drainer.Drain, push.DrainPolicy{Poison: true, Narrow: true})
		}()
	}
	workers.Add(1)
	go func() {
		defer workers.Done()
		ch.ob.ReconnectLoop(reconnectInterval, ch.tryConnect)
	}()
	workers.Wait()
}

func (ch *iotdbChannel) tryConnect() {
	session, err := newRPCSession(ch.cfg)
	if err != nil {
		ch.setConnectionError(fmt.Errorf("connect failed: %w", err))
		return
	}
	defer session.Close()
	if err := ch.ensureDatabase(session); err != nil {
		ch.setConnectionError(fmt.Errorf("ensure database failed: %w", err))
		return
	}

	ch.mu.Lock()
	defer ch.mu.Unlock()
	if !ch.running {
		return
	}
	ch.schemaMu.Lock()
	ch.schemas = make(map[string]struct{})
	ch.schemaMu.Unlock()

	ch.poolMu.Lock()
	if ch.pool == nil {
		poolSize := ch.cfg.batchWorkers()
		if ch.cfg.spoolEnabled() {
			poolSize++
		}
		ch.pool = newRPCSessionPool(ch.cfg, poolSize)
	}
	ch.poolMu.Unlock()
	ch.connected.Store(true)
	ch.ob.SetLastErr("")
	ch.ob.Notify()
}

func (ch *iotdbChannel) ensureDatabase(session *rpcSession) error {
	err := session.ExecuteNonQueryStatement("CREATE DATABASE " + ch.cfg.safeDatabase)
	if err == nil {
		return nil
	}
	var failure *client.ExecutionError
	if errors.As(err, &failure) && failure.Code == client.DatabaseAlreadyExists {
		return nil
	}
	return err
}

func (ch *iotdbChannel) write(payload string) bool {
	if payload == "" {
		return true
	}
	if !ch.connected.Load() {
		return false
	}
	var rows []iotdbRow
	if err := json.Unmarshal([]byte(payload), &rows); err != nil {
		ch.setWriteError(fmt.Errorf("decode write batch: %w", err), false)
		return false
	}
	if len(rows) == 0 {
		return true
	}

	ch.poolMu.RLock()
	pool := ch.pool
	ch.poolMu.RUnlock()
	if pool == nil {
		return false
	}
	session, err := pool.GetSession()
	if err != nil {
		ch.setWriteError(fmt.Errorf("get session: %w", err), true)
		return false
	}
	defer pool.PutBack(session)

	for _, row := range rows {
		if err := ch.ensurePointSchema(session, row.Path); err != nil {
			ch.setWriteError(fmt.Errorf("ensure schema for %s: %w", row.Path, err), requiresReconnect(err))
			return false
		}
	}
	devices, measurements, dataTypes, values, timestamps := splitInsertRows(rows)
	if err := session.InsertRecords(devices, measurements, dataTypes, values, timestamps); err != nil {
		ch.setWriteError(fmt.Errorf("insert records: %w", err), requiresReconnect(err))
		return false
	}
	ch.ob.MarkPublished(1)
	return true
}

type schemaField struct {
	name       string
	dataType   client.TSDataType
	encoding   client.TSEncoding
	compressor client.TSCompressionType
}

var pointSchema = []schemaField{
	{name: "value_bool", dataType: client.BOOLEAN, encoding: client.RLE, compressor: client.SNAPPY},
	{name: "value_int", dataType: client.INT64, encoding: client.TS_2DIFF, compressor: client.SNAPPY},
	{name: "value_float", dataType: client.DOUBLE, encoding: client.GORILLA, compressor: client.SNAPPY},
	{name: "value_str", dataType: client.TEXT, encoding: client.PLAIN, compressor: client.SNAPPY},
	{name: "value_kind", dataType: client.TEXT, encoding: client.PLAIN, compressor: client.SNAPPY},
	{name: "quality", dataType: client.INT32, encoding: client.RLE, compressor: client.SNAPPY},
	{name: "protocol", dataType: client.TEXT, encoding: client.PLAIN, compressor: client.SNAPPY},
	{name: "thing_model_code", dataType: client.TEXT, encoding: client.PLAIN, compressor: client.SNAPPY},
	{name: "property_code", dataType: client.TEXT, encoding: client.PLAIN, compressor: client.SNAPPY},
}

func (ch *iotdbChannel) ensurePointSchema(session *rpcSession, path string) error {
	ch.schemaMu.Lock()
	lock := ch.schemaLocks[path]
	if lock == nil {
		lock = &sync.Mutex{}
		ch.schemaLocks[path] = lock
	}
	ch.schemaMu.Unlock()

	lock.Lock()
	defer lock.Unlock()
	ch.schemaMu.Lock()
	if _, exists := ch.schemas[path]; exists {
		ch.schemaMu.Unlock()
		return nil
	}
	ch.schemaMu.Unlock()

	paths := make([]string, len(pointSchema))
	for i, field := range pointSchema {
		paths[i] = path + "." + field.name
	}
	if err := session.CreateMultiTimeseries(paths, pointSchema); err != nil {
		return err
	}
	ch.schemaMu.Lock()
	ch.schemas[path] = struct{}{}
	ch.schemaMu.Unlock()
	return nil
}

func (ch *iotdbChannel) setConnectionError(err error) {
	errMsg := "iotdb: " + err.Error()
	logger.Error("%s", errMsg)
	ch.ob.SetLastErr(errMsg)
	ch.connected.Store(false)
}

func (ch *iotdbChannel) setWriteError(err error, connectionFailure bool) {
	errMsg := "iotdb: " + err.Error()
	logger.Error("%s", errMsg)
	ch.ob.SetLastErr(errMsg)
	if connectionFailure {
		ch.connected.Store(false)
	}
}

func (ch *iotdbChannel) Snapshot() push.ChannelStatusVO {
	vo := push.ChannelStatusVO{
		Type:   ch.channelType,
		Broker: ch.cfg.endpoint(),
		Topic:  ch.cfg.safeDatabase,
	}
	ch.ob.FillStatus(&vo)
	vo.RowsCount = ch.rowsCount.Load()
	return vo
}

func (ch *iotdbChannel) observeWrite(observation push.WriteObservation) {
	if ch.recent == nil {
		return
	}
	errMsg := ""
	if observation.OK {
		ch.rowsCount.Add(uint64(observation.Rows))
	} else {
		errMsg = ch.ob.LastErr()
		if errMsg == "" {
			errMsg = "write failed"
		}
	}
	ch.recent.AddString(push.RecentPushMessage{
		At:         time.Now(),
		Target:     ch.cfg.safeDatabase,
		Records:    observation.Rows,
		DurationMs: observation.Duration.Milliseconds(),
		Error:      errMsg,
		FromDrain:  observation.FromDrain,
	}, observation.Payload)
}

func (ch *iotdbChannel) RecentMessages(limit int) []push.RecentPushMessage {
	if ch.recent == nil {
		return []push.RecentPushMessage{}
	}
	return ch.recent.Snapshot(limit)
}
