// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package pluginhost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ==================== 条目列表能力发现（describe → Manager → listTopics） ====================
//
// 与 discovery_test.go / pointdiscovery_test.go 同构，盯的是同一类事情：能力声明
// 能不能穿过进程边界、热升级后是不是现算、端到端参数是否无损。差别在于 listTopics
// **无会话**，因此没有串口语义，但预算仍与点扫共用同一组同步 HTTP 钳制。

// startTopicListFixture 起一个声明了条目列表能力的夹具插件。
func startTopicListFixture(t *testing.T, variant string) (*Manager, string) {
	t.Helper()
	m, _, dir := newTestManager(t, &fakeReloader{})
	setFixtureEnv(t, m, envFixtureVariant+"="+variant)
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForDriverRegistered(t, fixtureProtocol)
	return m, dir
}

// TestTopicListSpecsFollowPluginMeta 能力声明必须能穿过进程边界被网关读到。
func TestTopicListSpecsFollowPluginMeta(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist")

	specs := m.TopicListSpecs()
	if len(specs) != 1 {
		t.Fatalf("应有 1 个可读列表的协议，实际 %d 个: %+v", len(specs), specs)
	}
	s := specs[0]
	if s.Protocol != fixtureProtocol {
		t.Errorf("协议 = %q，期望 %q", s.Protocol, fixtureProtocol)
	}
	if s.Spec.Title != "夹具读列表" {
		t.Errorf("Title = %q", s.Spec.Title)
	}
	if s.Spec.Description == "" {
		t.Error("Description 不应为空")
	}
	if s.Spec.MaxBudgetMs != 2000 {
		t.Errorf("MaxBudgetMs = %d，期望 2000", s.Spec.MaxBudgetMs)
	}

	// 能力表是**并列**的：声明了 TopicList 不等于声明了扫描能力。
	if got := m.DiscoverySpecs(); len(got) != 0 {
		t.Errorf("该变体没声明 Discovery，列表应为空，实际 %+v", got)
	}
	if got := m.PointDiscoverySpecs(); len(got) != 0 {
		t.Errorf("该变体没声明 PointDiscovery，列表应为空，实际 %+v", got)
	}
}

// TestTopicListSpecsEmptyWhenNotDeclared 没声明的插件产出空列表。
func TestTopicListSpecsEmptyWhenNotDeclared(t *testing.T) {
	m, _, _ := newTestManager(t, &fakeReloader{})
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForDriverRegistered(t, fixtureProtocol)

	if specs := m.TopicListSpecs(); len(specs) != 0 {
		t.Fatalf("基线夹具没声明 TopicList，列表应为空，实际 %+v", specs)
	}
}

// TestTopicListSpecsClearedAfterUnload 插件文件被移除后能力必须跟着消失。
func TestTopicListSpecsClearedAfterUnload(t *testing.T) {
	m, dir := startTopicListFixture(t, "topiclist")
	if len(m.TopicListSpecs()) != 1 {
		t.Fatal("前置条件不成立")
	}

	matches, _ := filepath.Glob(filepath.Join(dir, "iot-driver-*"))
	if len(matches) != 1 {
		t.Fatalf("期望 1 个插件文件，实际 %d", len(matches))
	}
	m.mu.Lock()
	for _, lp := range m.plugins {
		lp.link.retireCurrent()
	}
	m.mu.Unlock()
	if err := os.Remove(matches[0]); err != nil {
		t.Fatalf("删除插件文件: %v", err)
	}
	m.Reload()
	waitFor(t, 5*time.Second, "能力声明被清理", func() bool {
		return len(m.TopicListSpecs()) == 0
	})
}

// TestTopicListSpecsRefreshAfterHotUpgrade 不建缓存表这条取舍的回归。
func TestTopicListSpecsRefreshAfterHotUpgrade(t *testing.T) {
	m, dir := startTopicListFixture(t, "topiclist")

	before := m.TopicListSpecs()
	if len(before) != 1 || before[0].Spec.Title != "夹具读列表" {
		t.Fatalf("前置条件不成立: %+v", before)
	}

	setFixtureEnv(t, m, envFixtureVariant+"=topiclist2")
	replacePluginBinary(t, fixturePluginPath(t, dir))
	m.Reload()

	waitFor(t, 10*time.Second, "列表规格随热升级刷新", func() bool {
		specs := m.TopicListSpecs()
		return len(specs) == 1 && specs[0].Spec.Title == "夹具读列表 v2"
	})

	after := m.TopicListSpecs()
	if after[0].Spec.MaxBudgetMs != 9000 {
		t.Fatalf("升级后的规格 = %+v，期望预算 9000", after[0].Spec)
	}
}

// TestListTopicsEndToEnd 端到端：网关 → 帧 RPC → 插件进程内的 lister。
func TestListTopicsEndToEnd(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const protoJSON = `{"url":"ws://10.0.0.9:9090"}`
	res, err := m.ListTopics(ctx, fixtureProtocol, protoJSON)
	if err != nil {
		t.Fatalf("ListTopics: %v", err)
	}
	if len(res.Topics) != 2 {
		t.Fatalf("应返回 2 条入口，实际 %d 条: %+v", len(res.Topics), res.Topics)
	}
	if res.Topics[0].Name != "/fixture-"+fixtureProtocol {
		t.Errorf("第一条 Name = %q", res.Topics[0].Name)
	}
	// ProtocolJSON 原样无损过线。
	if res.Topics[0].Type != protoJSON {
		t.Errorf("protocolJson 过线后变成 %q，期望 %q", res.Topics[0].Type, protoJSON)
	}
	// 插件声明 2000ms，小于网关钳制上限 7000ms，因此预算应为 2000。
	if res.Topics[1].Type != "2000" {
		t.Errorf("预算过线后为 %q，期望 2000", res.Topics[1].Type)
	}
	if res.ElapsedMs != 7 {
		t.Errorf("ElapsedMs = %d，期望 7", res.ElapsedMs)
	}
}

// TestListTopicsBudgetClampedToGatewayCap 声明预算超过网关上限时按 7000ms 钳制。
func TestListTopicsBudgetClampedToGatewayCap(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist2")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := m.ListTopics(ctx, fixtureProtocol, `{"url":"ws://x"}`)
	if err != nil {
		t.Fatalf("ListTopics: %v", err)
	}
	if len(res.Topics) < 2 || res.Topics[1].Type != "7000" {
		t.Fatalf("声明 9000ms 应被钳到 7000ms，实际 %+v", res.Topics)
	}
}

// TestListTopicsUnsupportedProtocol 不支持的协议返回 ErrTopicListUnsupported。
func TestListTopicsUnsupportedProtocol(t *testing.T) {
	m, _, _ := newTestManager(t, &fakeReloader{})
	if err := m.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForDriverRegistered(t, fixtureProtocol)

	_, err := m.ListTopics(context.Background(), fixtureProtocol, `{}`)
	if !errors.Is(err, ErrTopicListUnsupported) {
		t.Fatalf("错误 = %v，期望 ErrTopicListUnsupported", err)
	}
}

// TestListTopicsPluginErrorPropagated lister 的错误必须原样传回。
func TestListTopicsPluginErrorPropagated(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist")

	_, err := m.ListTopics(context.Background(), fixtureProtocol, `{"error":true}`)
	if err == nil || !strings.Contains(err.Error(), "fixture list topics error") {
		t.Fatalf("lister 错误应透传，实际 %v", err)
	}
}

// TestListTopicsEmptyResult 空列表是正常成功，且切片非 nil。
func TestListTopicsEmptyResult(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist")

	res, err := m.ListTopics(context.Background(), fixtureProtocol, `{"empty":true}`)
	if err != nil {
		t.Fatalf("空列表不应报错: %v", err)
	}
	if res.Topics == nil || len(res.Topics) != 0 {
		t.Fatalf("Topics = %#v，期望非 nil 空切片", res.Topics)
	}
}

// TestListTopicsHonoursContextCancel 调用方 ctx 取消时立即返回。
func TestListTopicsHonoursContextCancel(t *testing.T) {
	m, _ := startTopicListFixture(t, "topiclist")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.ListTopics(ctx, fixtureProtocol, `{}`); err == nil {
		t.Fatal("已取消的 ctx 应返回错误")
	}
}
