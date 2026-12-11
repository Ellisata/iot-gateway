// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSDKRequireSingleLine(t *testing.T) {
	got, err := sdkRequire([]byte("module x\n\ngo 1.26\n\nrequire github.com/Ellisata/iot-gateway-sdk v0.7.1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "v0.7.1" {
		t.Fatalf("got %q, want v0.7.1", got)
	}
}

func TestSDKRequireBlock(t *testing.T) {
	got, err := sdkRequire([]byte(`module x

go 1.26

require (
	github.com/foo/bar v1.2.3 // indirect
	github.com/Ellisata/iot-gateway-sdk v0.7.1
	github.com/google/uuid v1.6.0 // indirect
)
`))
	if err != nil {
		t.Fatal(err)
	}
	if got != "v0.7.1" {
		t.Fatalf("got %q, want v0.7.1", got)
	}
}

func TestSDKRequireIgnoresCommentsAndReplace(t *testing.T) {
	gomod := `module x

// require github.com/Ellisata/iot-gateway-sdk v9.9.9

replace github.com/Ellisata/iot-gateway-sdk => ../iot-gateway-sdk

require github.com/Ellisata/iot-gateway-sdk v0.6.0
`
	got, err := sdkRequire([]byte(gomod))
	if err != nil {
		t.Fatal(err)
	}
	if got != "v0.6.0" {
		t.Fatalf("注释与 replace 不应参与，got %q", got)
	}
}

func TestSDKRequireMissing(t *testing.T) {
	_, err := sdkRequire([]byte("module x\n\nrequire github.com/foo/bar v1.0.0\n"))
	if err == nil || !strings.Contains(err.Error(), sdkModulePath) {
		t.Fatalf("缺少 SDK require 应报错，实际 %v", err)
	}
}

func writeGoMod(t *testing.T, root, rel, sdkVersion string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "module example\n\ngo 1.26\n\nrequire " + sdkModulePath + " " + sdkVersion + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckSDKPinsConsistent(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "backend/go.mod", "v0.7.1")
	writeGoMod(t, root, "tsdb/go.mod", "v0.7.1")
	if err := CheckSDKPins(root); err != nil {
		t.Fatalf("版本一致却被拒: %v", err)
	}
}

func TestCheckSDKPinsMismatch(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "backend/go.mod", "v0.7.1")
	writeGoMod(t, root, "tsdb/go.mod", "v0.6.0")
	err := CheckSDKPins(root)
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("版本不一致应报错，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "v0.7.1") || !strings.Contains(err.Error(), "v0.6.0") {
		t.Fatalf("错误信息应带上两个版本，实际 %v", err)
	}
}

func TestCheckSDKPinsMissingFile(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "backend/go.mod", "v0.7.1")
	err := CheckSDKPins(root)
	if err == nil || !strings.Contains(err.Error(), "tsdb/go.mod") {
		t.Fatalf("缺少模块文件应报错，实际 %v", err)
	}
}
