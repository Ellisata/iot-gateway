// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

// Command compatdoc 从仓库根的 compatibility.json 生成
// docs/version-compatibility.md 里的发行配对矩阵，并在默认模式下校验两者一致。
//
// compatibility.json 是配对矩阵的唯一真源：发行时只追加一行，文档表格由本工具
// 渲染，CI 跑默认模式就能卡住「JSON 改了、表格没跟上」的漂移。表格两侧的
// BEGIN/END 标记由本工具维护；首次运行时若没有标记，会按表头自动补上。
// 同一遍检查还会拒绝「backend 与 tsdb 的 go.mod pin 了不同 SDK 版本」的内部漂移。
//
// 用法（在 backend 目录下执行）：
//
//	go run ./cmd/compatdoc -root ..           # 校验 JSON 合法且文档表格一致
//	go run ./cmd/compatdoc -root .. -write    # 重新生成文档表格
//
// 发行脚本额外传 -expect-gateway v0.9.0：在编译任何东西之前先确认
// compatibility.json 最新一行就是本次要发的版本。
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"iot-gateway/internal/compat"
)

const (
	compatFile = "compatibility.json"
	docFile    = "docs/version-compatibility.md"

	beginMarker = "<!-- BEGIN compat-matrix -->"
	endMarker   = "<!-- END compat-matrix -->"

	// tableHeader 与文档里的表头逐字一致；没有标记时靠它定位旧表格。
	tableHeader = "| 网关版本 | `drivers.version` | 依赖 SDK | `APIVersion` | 插件 / 协议 | 说明 |"
)

func main() {
	root := flag.String("root", ".", "仓库根目录（含 compatibility.json 与 docs/）")
	write := flag.Bool("write", false, "重新生成文档表格；默认只校验")
	expectGateway := flag.String("expect-gateway", "", "若提供，要求矩阵最新一行等于该网关版本（发行脚本用）")
	flag.Parse()

	compatPath := filepath.Join(*root, compatFile)
	docPath := filepath.Join(*root, docFile)

	c, err := compat.Load(compatPath)
	if err != nil {
		fatalf("%v", err)
	}
	if err := compat.Validate(c); err != nil {
		fatalf("%s 校验失败: %v", compatPath, err)
	}
	if err := compat.CheckSDKPins(*root); err != nil {
		fatalf("%v", err)
	}
	if err := checkExpectedGateway(c, *expectGateway); err != nil {
		fatalf("%v", err)
	}

	doc, err := os.ReadFile(docPath)
	if err != nil {
		fatalf("读取 %s 失败: %v", docPath, err)
	}
	updated, err := replaceMatrix(doc, renderMatrix(c))
	if err != nil {
		fatalf("更新矩阵失败: %v", err)
	}

	if *write {
		if bytes.Equal(doc, updated) {
			fmt.Printf("矩阵已是最新（%d 个发行版本）\n", len(c.Releases))
			return
		}
		if err := os.WriteFile(docPath, updated, 0o644); err != nil {
			fatalf("写入 %s 失败: %v", docPath, err)
		}
		fmt.Printf("已重新生成 %s（%d 个发行版本）\n", docPath, len(c.Releases))
		return
	}

	if !bytes.Equal(doc, updated) {
		fatalf("文档矩阵与 %s 不一致。请运行：\n  (cd backend && go run ./cmd/compatdoc -root %s -write)", compatFile, *root)
	}
	fmt.Printf("OK: %d 个发行版本，文档矩阵与 %s 一致\n", len(c.Releases), compatFile)
}

// checkExpectedGateway 让发行脚本在编译前就能确认「要发的版本 == 矩阵最新一行」。
// want 为空表示不检查（本地只跑文档校验时）。
func checkExpectedGateway(c *compat.Compatibility, want string) error {
	if want == "" {
		return nil
	}
	if got := c.Latest().Gateway; got != want {
		return fmt.Errorf("compatibility.json 最新一行是 %s，本次发行是 %s；先追加该版本一行并重新生成文档：\n  (cd backend && go run ./cmd/compatdoc -root .. -write)", got, want)
	}
	return nil
}

// renderMatrix 渲染标记包围的表格块，行尾用 \n，由 replaceMatrix 统一换行。
func renderMatrix(c *compat.Compatibility) string {
	var b strings.Builder
	b.WriteString(beginMarker + "\n")
	b.WriteString("<!-- 由 backend/cmd/compatdoc 从 compatibility.json 生成，请勿手改。 -->\n")
	b.WriteString(tableHeader + "\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for _, r := range c.Releases {
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d / %d | %s |\n",
			r.Gateway, r.Drivers, r.SDK, r.APIVersion, r.Plugins, r.Protocols, r.Notes)
	}
	b.WriteString(endMarker)
	return b.String()
}

// replaceMatrix 用渲染结果替换文档中的矩阵块：
//   - 有 BEGIN/END 标记时替换标记之间的内容（含标记）；
//   - 没有标记时按表头定位连续表格行，替换后自动补上标记。
//
// 文档可能是 CRLF 检出（Windows），统一按原换行风格写回。
func replaceMatrix(doc []byte, rendered string) ([]byte, error) {
	hadCRLF := bytes.Contains(doc, []byte("\r\n"))
	text := strings.ReplaceAll(string(doc), "\r\n", "\n")

	if i := strings.Index(text, beginMarker); i >= 0 {
		j := strings.Index(text[i:], endMarker)
		if j < 0 {
			return nil, fmt.Errorf("找到 %s 但缺少 %s", beginMarker, endMarker)
		}
		j = i + j + len(endMarker)
		text = text[:i] + rendered + text[j:]
	} else {
		lines := strings.Split(text, "\n")
		start := -1
		for k, line := range lines {
			if line == tableHeader {
				start = k
				break
			}
		}
		if start < 0 {
			return nil, fmt.Errorf("文档中既没有 %s，也找不到矩阵表头 %q", beginMarker, tableHeader)
		}
		end := start
		for end < len(lines) && strings.HasPrefix(lines[end], "|") {
			end++
		}
		var out []string
		out = append(out, lines[:start]...)
		out = append(out, strings.Split(rendered, "\n")...)
		out = append(out, lines[end:]...)
		text = strings.Join(out, "\n")
	}

	if hadCRLF {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return []byte(text), nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "compatdoc: "+format+"\n", args...)
	os.Exit(1)
}
