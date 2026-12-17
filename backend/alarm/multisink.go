// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package alarm

// MultiSink 把报警事件扇出到多个 NotifySink（例如 Webhook 通知器 + 流程报警触发）。
//
// 每个子 Sink 都必须遵守 NotifySink 的非阻塞契约；nil 成员跳过。
type MultiSink []NotifySink

// NewMultiSink 构造扇出 Sink。
func NewMultiSink(sinks ...NotifySink) NotifySink {
	return MultiSink(sinks)
}

// Notify 实现 NotifySink。
func (m MultiSink) Notify(ev Event) {
	for _, s := range m {
		if s != nil {
			s.Notify(ev)
		}
	}
}
