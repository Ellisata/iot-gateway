// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadVersionFileTrimsCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "drivers.version")
	if err := os.WriteFile(path, []byte("v0.1.0\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readVersionFile(path)
	if err != nil {
		t.Fatalf("readVersionFile: %v", err)
	}
	if got != "v0.1.0" {
		t.Errorf("readVersionFile = %q, want v0.1.0（CRLF 必须被 trim）", got)
	}
}

func TestReadVersionFileEmptyPath(t *testing.T) {
	got, err := readVersionFile("")
	if err != nil {
		t.Fatalf("空路径不应报错: %v", err)
	}
	if got != "" {
		t.Errorf("空路径应返回空串，got %q", got)
	}
}

func TestListPlugins(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("iot-driver-modbus", "modbus")
	write("iot-driver-s7.exe", "s7")
	write("README.txt", "ignored")
	if err := os.Mkdir(filepath.Join(dir, "iot-driver-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	plugins, err := listPlugins(dir, "v0.1.0")
	if err != nil {
		t.Fatalf("listPlugins: %v", err)
	}
	if len(plugins) != 2 {
		t.Fatalf("len(plugins) = %d, want 2（只认 iot-driver-* 普通文件）", len(plugins))
	}
	if plugins[0].Name != "iot-driver-modbus" || plugins[1].Name != "iot-driver-s7" {
		t.Errorf("插件名应去掉 .exe 并按名排序，got %q, %q", plugins[0].Name, plugins[1].Name)
	}
	if plugins[0].Version != "v0.1.0" {
		t.Errorf("Version = %q, want v0.1.0", plugins[0].Version)
	}

	sum := sha256.Sum256([]byte("modbus"))
	if plugins[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("SHA256 = %q, want %q", plugins[0].SHA256, hex.EncodeToString(sum[:]))
	}
}

func TestListPluginsEmptyDir(t *testing.T) {
	plugins, err := listPlugins("", "v0.1.0")
	if err != nil {
		t.Fatalf("空目录参数不应报错: %v", err)
	}
	if plugins == nil || len(plugins) != 0 {
		t.Errorf("空目录应返回空切片而不是 nil，got %#v", plugins)
	}
}

// writeCompat 写一份两行的 compatibility.json，最新一行为 v0.8.7 / SDK v0.6.0 / API 5。
func writeCompat(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "compatibility.json")
	data := `{
  "frameMagic": "IGP2",
  "releases": [
    {"gateway":"v0.8.6","drivers":"v0.6.1","sdk":"v0.6.0","apiVersion":5,"plugins":10,"protocols":16,"notes":"旧版"},
    {"gateway":"v0.8.7","drivers":"v0.6.2","sdk":"v0.6.0","apiVersion":5,"plugins":11,"protocols":17,"notes":"新版"}
  ]
}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func matchingManifest() Manifest {
	return Manifest{
		Gateway:    "v0.8.7",
		SDK:        "v0.6.0",
		APIVersion: 5,
		FrameMagic: "IGP2",
		Drivers:    "v0.6.2",
	}
}

func TestCheckCompatAcceptsLatestRow(t *testing.T) {
	if err := checkCompat(writeCompat(t), matchingManifest()); err != nil {
		t.Fatalf("与最新一行一致却被拒: %v", err)
	}
}

func TestCheckCompatUsesLatestRow(t *testing.T) {
	m := matchingManifest()
	m.Gateway = "v0.8.6" // 与第一行一致，但不是最新一行
	err := checkCompat(writeCompat(t), m)
	if err == nil || !strings.Contains(err.Error(), "gateway") {
		t.Fatalf("应只认最新一行，实际 %v", err)
	}
}

func TestCheckCompatRejectsMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Manifest)
		want   string
	}{
		{"网关版本", func(m *Manifest) { m.Gateway = "v0.8.8" }, "gateway"},
		{"驱动版本", func(m *Manifest) { m.Drivers = "v0.7.0" }, "drivers"},
		{"SDK 版本", func(m *Manifest) { m.SDK = "v0.7.1" }, "sdk"},
		{"APIVersion", func(m *Manifest) { m.APIVersion = 6 }, "apiVersion"},
		{"帧魔数", func(m *Manifest) { m.FrameMagic = "IGP3" }, "frameMagic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := matchingManifest()
			tt.mutate(&m)
			err := checkCompat(writeCompat(t), m)
			if err == nil {
				t.Fatal("期望报错，实际通过")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("错误信息 %q 不含 %q", err, tt.want)
			}
			if !strings.Contains(err.Error(), "compatdoc") {
				t.Errorf("错误信息应提示如何补矩阵行: %v", err)
			}
		})
	}
}

func TestCheckCompatHintsGOWORK(t *testing.T) {
	m := matchingManifest()
	m.SDK = "(devel)"
	err := checkCompat(writeCompat(t), m)
	if err == nil || !strings.Contains(err.Error(), "GOWORK=off") {
		t.Fatalf("工作区构建应提示 GOWORK=off，实际 %v", err)
	}
}
