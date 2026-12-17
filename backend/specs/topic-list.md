# 表单条目列表查询（topic-list）

> 与 [device-scan.md](device-scan.md)（局域网设备扫描发现）和
> [point-discovery.md](point-discovery.md)（设备点位范围扫描）是**并列的第三项能力**。
> 它不是扫描任务：无会话、无部分结果，目标是一份**尚未保存**的表单连接配置。
>
> 本文档是契约：`listTopics` 方法、`Meta.Protocols[].TopicList` 声明与预算模型是
> 网关与协议插件之间的约定。字段真源在
> [`sdk/driver/topicList.go`](../../../iot-gateway-sdk/driver/topicList.go)（SDK 仓
> `driver/topicList.go`）、SDK `driversdk/rpc.go` 与
> [../pluginhost/topiclist.go](../pluginhost/topiclist.go)，改动契约时同步。

## 1. 这个功能是什么

设备配置表单里，用户填了 rosbridge 地址后点「从设备读取 topic 列表」，插件按表单当前
`protocolJson` 连接设备并调用 `/rosapi/topics`，返回设备上当前存在的全部 topic
（名+类型）。前端确认后用它**覆盖**「订阅 topic 列表」文本框（文本框非空时先弹确认）。

它既不是 `Discovery`（扫网段），也不是 `PointDiscovery`（扫已存在设备的点位）：

| | device-scan | point-discovery | topic-list（本篇） |
|---|---|---|---|
| 目标 | 网段里的主机 | 一台已存在的设备 | **尚未保存的表单配置** |
| 会话 | 无 | 复用设备采集会话 | **无** |
| 结果 | 一批 `DiscoveredDevice` | 点位清单 + 计数/标志 | 条目清单（`Name`/`Type`） |
| 失败语义 | "没扫到"不是错误 | 可带部分结果返回 | **一律报错**（用户主动点了按钮） |
| 开关 | `deviceScan.enabled` | `deviceScan.enabled` | `deviceScan.enabled`（复用，不开新开关） |

## 2. 插件契约

- `Meta.Protocols[].TopicList`（`*driver.TopicListSpec`）：`nil` = 不支持。字段
  `Title` 必填、`MaxBudgetMs` ∈ `[500, 30000]`。可选字段，**不递增 `APIVersion`**。
  串口协议**允许**声明（与 `Discovery` 相反，理由同 `PointDiscovery`：输入是协议自己的
  连接配置，不依赖 host/port）。
- `driversdk.Capabilities.TopicListers`：协议名 → `ListTopicsFunc`。声明了 `TopicList`
  必须有对应 lister，否则 Serve 启动失败。
- 线协议方法 `listTopics`（JSON-only 冷路径，无会话）：
  - `ListTopicsParams{Protocol, ProtocolJSON, BudgetMs}`
  - `ListTopicsReply = driver.TopicListResult{Topics []driver.TopicInfo{Name, Type}, ElapsedMs}`
- lister 契约：
  1. 必须在 `req.Budget` 内返回（预算 = min(声明值, 网关请求值)）。
  2. **只读连接相关字段**，不得要求 `protocolJson` 能通过完整的设备配置解析 ——
     表单里的 `topics` 可能为空/写坏。读不到连接字段时返回明确错误。
  3. 空列表是成功（返回非 nil 空切片），
  4. 建连失败、元数据服务失败、超时都返回 error，由网关原文展示给用户。
  5. 不得分配会话、不得持有跨调用资源。
  6. `Type` 允许为空（rosapi 的 types 数组可能缺失/错位）。

ROS 2 实现（`ros2drv/topiclist.go`）：只解析 `url`，`dialClient` →
`callService("/rosapi/topics")`；与设备扫描预填共用 `topicInfos` 的校验/去重/
`normalizeMessageType` 规则（`topicLines` 由它生成，两条路径不会漂移）。

## 3. 网关侧

- `pluginhost.Manager`：`TopicListSpecs()` 每次现算自 `m.plugins`（**不建缓存表**，
  与另两项能力同一个热升级坑）；`ListTopics(ctx, protocol, protocolJSON)` 经
  `pluginLink.acquire` 发 `listTopics` RPC。不支持返回 `ErrTopicListUnsupported`。
  超时 = `min(MaxBudgetMs, pointScanGatewayBudgetCapMs=7000) + pointScanRPCGrace=2s`
  = 最坏 9s < `main.go` 的 10s 关机宽限（与点扫共用同一组钳制常量）。
- 服务层（`DeviceScanService`，`deviceTopicListService.go`）：
  - `TopicCapability(protocolName)`：200 + `{enabled, supported, protocol, spec?}`，
    不支持不是错误。
  - `ListTopics(*dto.ListTopicsDTO)`：开关关闭 → 40021；协议名为空或
    `protocolJson` 不是 JSON 对象 → 40026（**不校验 `topics` 字段**）；无能力 →
    40028；插件错误 → 40026 并带插件原文；超时 → 40026 说明超时。结果逐字段投影成
    `TopicListVO`，空列表序列化为 `[]`。
- 路由：`GET /deviceScan/topicCapability`、`POST /deviceScan/listTopics`。不新增
  `/openApi` 路由；`/agentApi` 镜像随领域路由自动挂载，因此在 `agentApiSurface.go`
  登记（能力查询 `read`、列 topic `probe` —— 同步阻塞约 7s，与 `testDeviceConnection`
  同一信任边界：按客户端提供的尚未保存配置拨号，受 `agentApi.enabled` 总开关约束）。
- 错误码：`40028` 该协议不支持读取 topic 列表。

## 4. 前端

- 设备配置卡头部「从设备读取 topic 列表」按钮：能力查询 `supported` 才显示；
  `supported && !enabled` 时禁用并提示。
- 点击：只校验表单 `url` 非空（不调整表单 `validate()`），提交
  `{protocolName, protocolJson: collectProtocolConfig()}`。
- 返回空列表 → 警告且不改表单；失败 → 拦截器提示且不改表单；原 `topics` 非空 →
  确认框后**覆盖**写入 `topic|type` 逐行文本（`type` 为空只写 `name`）；请求期间切换
  协议则丢弃结果。

## 5. 兼容性

`TopicList` 是可选 Meta 字段 + 新线协议方法，纯增量，**不递增 `APIVersion`**（照
v0.8.0 Actions 的先例）：

| 网关 | 插件 | 行为 |
|---|---|---|
| 旧 | 新 | 旧网关不调 `listTopics`，插件照常工作 |
| 新 | 旧 | 插件未声明 `TopicList` → 按钮隐藏（`supported=false`） |
| 新 | 新 | 正常 |
