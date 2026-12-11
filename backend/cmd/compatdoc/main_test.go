// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package main

import (
	"strings"
	"testing"

	"iot-gateway/internal/compat"
)

func validCompat() *compat.Compatibility {
	return &compat.Compatibility{
		FrameMagic: "IGP2",
		Releases: []compat.Release{
			{Gateway: "v0.8.6", Drivers: "v0.6.1", SDK: "v0.6.0", APIVersion: 5, Plugins: 10, Protocols: 16, Notes: "旧版"},
			{Gateway: "v0.8.7", Drivers: "v0.6.2", SDK: "v0.6.0", APIVersion: 5, Plugins: 11, Protocols: 17, Notes: "新版"},
		},
	}
}

func TestCheckExpectedGateway(t *testing.T) {
	c := validCompat()
	if err := checkExpectedGateway(c, ""); err != nil {
		t.Fatalf("空期望值应跳过检查: %v", err)
	}
	if err := checkExpectedGateway(c, "v0.8.7"); err != nil {
		t.Fatalf("与最新一行一致却被拒: %v", err)
	}
	err := checkExpectedGateway(c, "v0.8.8")
	if err == nil || !strings.Contains(err.Error(), "最新一行是 v0.8.7") {
		t.Fatalf("期望指出最新行与本次发行的差异，实际 %v", err)
	}
}

func TestRenderMatrix(t *testing.T) {
	got := renderMatrix(validCompat())
	for _, want := range []string{
		beginMarker,
		endMarker,
		tableHeader,
		"| v0.8.6 | v0.6.1 | v0.6.0 | 5 | 10 / 16 | 旧版 |",
		"| v0.8.7 | v0.6.2 | v0.6.0 | 5 | 11 / 17 | 新版 |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("渲染结果缺少 %q:\n%s", want, got)
		}
	}
}

func TestReplaceMatrixBootstrapsMarkers(t *testing.T) {
	doc := "# 兼容性\n\n" + tableHeader + "\n|---|---|---|---|---|---|\n" +
		"| v0.8.6 | v0.6.1 | v0.6.0 | 5 | 10 / 16 | 旧版 |\n\n维护规则：\n"
	got, err := replaceMatrix([]byte(doc), renderMatrix(validCompat()))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, want := range []string{beginMarker, endMarker, "| v0.8.7 | v0.6.2 | v0.6.0 | 5 | 11 / 17 | 新版 |", "维护规则："} {
		if !strings.Contains(s, want) {
			t.Errorf("生成结果缺少 %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "| v0.8.6 | v0.6.1 | v0.6.0 | 5 | 10 / 16 | 旧版 |\n|---|---") {
		t.Errorf("旧分隔行未被替换:\n%s", s)
	}
}

func TestReplaceMatrixRewritesMarkedSection(t *testing.T) {
	doc := "前\n\n" + beginMarker + "\n旧表格\n" + endMarker + "\n\n后\n"
	got, err := replaceMatrix([]byte(doc), renderMatrix(validCompat()))
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if strings.Contains(s, "旧表格") {
		t.Fatalf("旧内容未替换:\n%s", s)
	}
	if !strings.HasPrefix(s, "前\n\n"+beginMarker) || !strings.HasSuffix(s, endMarker+"\n\n后\n") {
		t.Fatalf("标记外内容被破坏:\n%s", s)
	}
	if !strings.Contains(s, "| v0.8.6 |") || !strings.Contains(s, "| v0.8.7 |") {
		t.Fatalf("新表格缺失:\n%s", s)
	}
}

func TestReplaceMatrixPreservesCRLF(t *testing.T) {
	doc := strings.ReplaceAll("# 兼容性\n\n"+tableHeader+"\n|---|---|---|---|---|---|\n| old |\n", "\n", "\r\n")
	got, err := replaceMatrix([]byte(doc), renderMatrix(validCompat()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "\n") && strings.Contains(strings.ReplaceAll(string(got), "\r\n", ""), "\n") {
		t.Fatalf("混入了裸 LF")
	}
	if !strings.Contains(string(got), "v0.8.7") {
		t.Fatalf("表格未生成")
	}
}

func TestReplaceMatrixErrorsWithoutHeader(t *testing.T) {
	_, err := replaceMatrix([]byte("没有表格"), renderMatrix(validCompat()))
	if err == nil || !strings.Contains(err.Error(), "矩阵表头") {
		t.Fatalf("期望表头缺失错误，实际 %v", err)
	}
}
