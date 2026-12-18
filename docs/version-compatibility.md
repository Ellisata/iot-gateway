# 网关与插件版本兼容性

> 适用于三个仓库：网关主程序 [`iot-gateway-premium`](../README.md)、官方驱动
> [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers)、驱动 SDK
> [`iot-gateway-sdk`](https://github.com/Ellisata/iot-gateway-sdk)。最后更新：2026-12-18。

## 1. 结论

网关与插件之间**只有一个硬性兼容判据**：`driversdk.APIVersion`。握手时两者必须严格相等，
不相等就拒绝加载插件 —— 不存在“版本接近就先跑起来”的路径。

- **网关发行版本、驱动发行版本、SDK 的 semver 都不参与运行时判定**。它们只用于发行配对、
  日志诊断和问题定位。
- **官方发行包按「网关版本 + `drivers.version`」成对构建、成对测试**。生产环境按
  [第 3 节](#3-官方发行配对矩阵)的矩阵配对。
- **同一 `APIVersion` 内**，插件二进制可以单独替换（热升级）；**`APIVersion` 进位后**，
  全部插件必须重新编译，不存在混跑。

一句话记忆：**看 APIVersion 决定能不能加载，看发行矩阵决定官方支不支持这个组合。**

## 2. 版本从哪来

| 版本 | 真源 | 当前值 | 参与兼容判定 |
|---|---|---|---|
| 网关发行版本 | git tag；构建脚本以 `-X main.version` 注入，写入 `iot_gateway.firmware_version` 并随局域网发现广播 | `v1.0.0` | 否 |
| 官方驱动发行版本 | 仓库根的 `drivers.version`；构建时经 `-X main.version` 写入每个插件的 `Meta.Version` | `v0.8.0` | 否 |
| 驱动 SDK 版本 | 网关 `backend/go.mod`、驱动仓库 `go.mod` | `v0.9.0` | 否 |
| 线协议版本 | `driversdk.APIVersion`（[SDK 源码](https://github.com/Ellisata/iot-gateway-sdk/blob/main/driversdk/meta.go)） | `6` | **是，必须相等** |
| 帧魔数 | `pluginwire.FrameMagic`（[SDK 源码](https://github.com/Ellisata/iot-gateway-sdk/blob/main/pluginwire/wire.go)） | `IGP2` | 是，流层第二道保护 |

网关版本的解析优先级（实现见 [configFile.ResolveGatewayVersion](../backend/configFile/configFile.go)）：

```
IOT_GATEWAY_VERSION > 构建注入版本（非 dev）> default.yaml 的 gateway.version > "dev"
```

发行二进制以构建注入值为准；`default.yaml` 里的 `gateway.version` 只服务于未注入版本的
本地构建（`go run`、普通 `go build`）。

## 3. 官方发行配对矩阵

每一行对应一次网关发行。**这一节回答“官方支持哪个组合”，不是“技术上能不能加载”。**

<!-- BEGIN compat-matrix -->
<!-- 由 backend/cmd/compatdoc 从 compatibility.json 生成，请勿手改。 -->
| 网关版本 | `drivers.version` | 依赖 SDK | `APIVersion` | 插件 / 协议 | 说明 |
|---|---|---|---|---|---|
| v0.2.0 | v0.1.0 | v0.1.0 | 4 | 9 / 15 | 发行版 |
| v0.3.0 | v0.1.0 | v0.1.0 | 4 | 9 / 15 | SDK 与官方驱动拆仓、`/agentApi` 运行开关 |
| v0.4.0 | v0.2.0 | v0.2.0 | 4 | 9 / 15 | 驱动动态表单与扫描元数据支持中英切换 |
| v0.5.0 | v0.3.0 | v0.3.0 | 4 | 9 / 15 | 在线控制下发、物模型绑定、分批续扫 |
| v0.6.0 | v0.3.0 | v0.3.0 | 4 | 9 / 15 | 采集组与分组推送、稳定编码与主题模板、物模型导入、推送监控 |
| v0.7.0 | v0.3.0 | v0.3.0 | 4 | 9 / 15 | 事件触发采集规则（DNF 条件、按设备隔离执行、实时监控）、OPC UA 通道监控（当前离线发行版） |
| v0.8.0 | v0.4.0 | v0.4.0 | 4 | 9 / 15 | 设备扫描 TCP 可达性预筛（`DiscoverySpec.Transport`，可选字段）、扫描并发默认 8→32 / 上限 32→128、扫描剩余批次自动续扫 |
| v0.8.1 | v0.4.0 | v0.4.0 | 4 | 9 / 15 | Kafka 推送通道、开放接口报警明细 / 订阅设备点位同步 / 物模型批量 upsert 与删除、按协议生成设备导入模板与扫描结果导出、采集组与设备/点位被引用时拒绝删除 |
| v0.8.2 | v0.4.0 | v0.4.0 | 4 | 9 / 15 | 点位级工程量变换、开放接口配置同步 / 推送通道连通性测试与运行状态 / 实时快照 / 控制能力 / 连接测试 / 设备扫描 / 插件二进制下发、实时写值区分原始值与工程值 |
| v0.8.3 | v0.4.1 | v0.4.0 | 4 | 10 / 16 | 本机数据备份与恢复、物模型绑定管理、协议插件卸载、FANUC.CIP 驱动（含扫描与块读）与 OPC UA 控制下发、数据目录独占锁 |
| v0.8.4 | v0.5.0 | v0.5.0 | 4 | 10 / 16 | 同一物理串口跨设备共享总线锁、跨协议插件共用物理口（串口代理，纯增量、`APIVersion` 保持 4 不进位） |
| v0.8.5 | v0.5.0 | v0.5.0 | 4 | 10 / 16 | 物模型属性独立页与属性级控制、Apache IoTDB 2.x 推送通道、时序入库组件独立为 `tsdb` 模块、物模型不再绑定设备与推送按模型拆帧 |
| v0.8.6 | v0.6.1 | v0.6.0 | 5 | 10 / 16 | 点位级字节序布局（Modbus 与欧姆龙 FINS）、属性与点位严格 1:1、模型标识/属性标识符可改名、物模型复制与主从工作台；`APIVersion` 4 → 5，全部插件必须重编 |
| v0.8.7 | v0.6.2 | v0.6.0 | 5 | 11 / 17 | IEC 60870-5-104 驱动（设备扫描 / 点位扫描 / 控制下发）、设备扫描结果去掉「连接配置」列 |
| v0.9.0 | v0.7.0 | v0.7.1 | 6 | 12 / 18 | ROS 2 驱动（事件推送 / 源端时间戳 / 设备与点位扫描 / 控制服务）、驱动事件推送与源端时间戳、过期质量子码 `QualityBadStale`；`APIVersion` 5 → 6，全部插件必须重编 |
| v1.0.0 | v0.8.0 | v0.9.0 | 6 | 12 / 18 | 机器人任务管理与任务调度引擎（流程编排 / 定时调度 / 报警触发 / DAG 画布）、ROS 2 设备表单读取 topic 列表（`TopicList` / `listTopics`）、ROS 2 Action 驱动支持；`APIVersion` 保持 6，v0.9.0 插件无需重编 |
<!-- END compat-matrix -->

维护规则：

1. 真源是仓库根的 `compatibility.json`：每发一个网关版本在 `releases` 末尾追加一项，
   不要改历史行。上表由 `backend/cmd/compatdoc` 生成，**禁止手改**；CI 会校验表格与
   JSON 一致（`go run ./cmd/compatdoc -root ..`）。
2. `drivers.version` 取仓库根同名文件；SDK 版本取该次构建时 `backend/go.mod` 里的
   `github.com/Ellisata/iot-gateway-sdk` 版本 —— **按实际构建取值，不按 tag 日期推断**。
3. `APIVersion` 取 `driversdk.APIVersion`；它是判定兼容性的唯一数字，必须与行内其它值对得上。
4. 追加 JSON 后运行 `(cd backend && go run ./cmd/compatdoc -root .. -write)` 重新生成表格，
   与 JSON 改动放进同一个提交。
5. `release.sh` / `release.bat` 在建包前先校验文档与 JSON 一致、且最新一行就是本次发行版本，随后每个平台的
   `MANIFEST.json` 生成器再校验本次构建的 gateway / drivers / sdk / APIVersion 等于
   JSON **最新一行**，不等即中止打包。发行构建固定 `GOWORK=off`：否则本地 `go.work`
   会把未发布的 SDK 源码链进二进制，而 MANIFEST 却写着已发布版本。
6. 同一遍 `compatdoc` 检查还要求 `backend/go.mod` 与 `tsdb/go.mod` pin 同一个 SDK 版本；
   新增内部 Go 模块时把它的 `go.mod` 加进 `internal/compat` 的 `internalModules` 清单。

## 4. 插件兼容区间

这一节回答“我手里的插件能装到哪些网关上”，面向第三方驱动作者与自编插件。

| 构建所用 SDK | `APIVersion` | 可加载于 | 不可加载于 |
|---|---|---|---|
| v0.1.x – v0.5.x | 4 | 任意 `APIVersion = 4` 的网关（当前即 v0.3.0 – v0.8.5） | `APIVersion ≠ 4` 的网关 |
| v0.6.x | 5 | 任意 `APIVersion = 5` 的网关（当前即 v0.8.6 – v0.8.7） | `APIVersion ≠ 5` 的网关 |
| v0.7.x – v0.9.x | 6 | 任意 `APIVersion = 6` 的网关（当前即 v0.9.0 起，含 v1.0.0） | `APIVersion ≠ 6` 的网关 |

补充：

- 官方驱动 v0.1.0 / v0.2.0 / v0.3.0 / v0.4.0 / v0.4.1 / v0.5.0 分别用 SDK
  v0.1.0 / v0.2.0 / v0.3.0 / v0.4.0 / v0.4.0 / v0.5.0 构建，`APIVersion` 均为 4，
  因此都落在第一行。
- 官方驱动 v0.6.0 / v0.6.1 / v0.6.2 用 SDK v0.6.0 构建，`APIVersion` 为 5，落在第二行。
  进位是因为点位级字节序布局要过线，而 `ReadParams` 是位置式二进制载荷：旧插件会把
  新增字段当成尾随字节并在 `Done()` 处报错，所以跨 5 不存在混跑，全部插件必须重编。
- 官方驱动 v0.7.0 用 SDK v0.7.1 构建，`APIVersion` 为 6，落在第三行；随包新增
  ROS 2 驱动（`ROS2.Bridge`、`iot-driver-ros2`），插件数 11 → 12、协议数 17 → 18。
- 官方驱动 v0.8.0 用 SDK v0.9.0 构建，`APIVersion` 保持 6，同样落在第三行；为 ROS 2
  驱动新增 `listTopics`（表单读取 topic 列表，经可选能力 `Meta.Protocols[].TopicList`
  声明）与 Action 支持（`actions` 配置，供机器人任务动作模式使用）。插件 / 协议数
  不变（12 / 18）。
- SDK v0.7.0 起 `APIVersion` 为 6，进位原因是 read 应答新增源端时间戳
  （`TimestampMS`，位置式二进制载荷尾部一个 varint），旧插件会在 `Done()` 处报错。
  同一版本还包含事件推送（`driver.Streamer`、`stream.*`），它是**纯增量**能力
  （旧网关不声明也不调用），不参与本次进位。SDK v0.7.1 追加过期质量子码
  `QualityBadStale`（子码 4），同样不改线协议。
- SDK v0.8.0 / v0.9.0 均为**纯增量**，`APIVersion` 保持 6：v0.8.0 新增可选的长任务
  动作能力（`driver.Actioner`，线协议新增 `action.send` / `action.cancel` /
  `action.status`）；v0.9.0 新增可选的 `Meta.Protocols[].TopicList` + `listTopics`。
  两者都只在协议声明了对应可选能力时才派发 RPC，旧网关不调用、旧插件不声明时行为不变。
- SDK v0.4.0 新增的 `DiscoverySpec.Transport` 是**可选字段**，不递增 `APIVersion`：
  旧插件不带该字段时网关跳过 TCP 预筛，行为与 v0.3.x 一致。
- SDK v0.5.0 新增的 `driver.CanonicalSerialPort`、`driversdk/serialbus`、
  `driversdk/serialproxy` 与 `driver.SerialTransportProvider` 是**纯增量**：
  不改变任何已有接口与线协议。代理能力通过 `serialProxy` 标志协商，旧网关从不置位、
  旧插件不声明 `SerialProxy`，双方都走原直连路径。把多台设备配在同一条串口上的插件
  **应当**用 `serialbus` 共享句柄；跨插件共用时声明 `SerialProxy`，否则网关只能保持
  直连并告警。
- 插件作者必须在 `driversdk.Meta` 里填 `APIVersion: driversdk.APIVersion`，不要手写数字。
- `Meta.Version` 只用于日志与诊断。手工 `go build` 且未传 `-X main.version` 时它是
  `"dev"`，不代表任何官方版本。

## 5. 替换与升级规则

### 5.1 同一 `APIVersion` 内

- **官方支持**：把主二进制与 `plugins/` 目录作为整体替换成同一发行包的内容。
- **技术上**：同 `APIVersion` 的插件可以被单独替换，热升级路径见
  [驱动插件指南 §5.5](driver-plugins.md#55-热升级替换已加载的插件)。若现场确实只换其中一半，
  先用第 6 节的方法核对 `APIVersion`，并记录这一组合不是官方配对矩阵里的行。

> 旧文档里“旧网关 + 新插件、新网关 + 旧插件都会失效”的说法只对**跨 `APIVersion`**
> 成立。同位版本的混搭可以加载，但这不等于官方支持该组合。

### 5.2 `APIVersion` 进位

- 旧插件在新网关、新插件在旧网关上都会在握手期被拒绝，日志会给出期望值与实际值。
- 发行说明必须明确写出“本次 `APIVersion` 由 X 进位到 Y，全部插件必须重编”。
- 回滚时同样成对回滚：主二进制与 `plugins/` 一起换回。

### 5.3 什么情况必须进位

| 变化 | 是否进位 `APIVersion` |
|---|---|
| 帧信封格式、载荷字段、编码方式变化 | **是** |
| 新增或修改插件与网关之间的 RPC 方法 | **是** |
| 插件依赖的网关侧行为发生变化（校验、超时语义等） | **是** |
| 只新增可选 `Meta` 字段（旧网关忽略、旧插件走零值） | 否 |

最后一行是刻意的：能靠“未知字段忽略 / 缺省走空”兼容的演进，不应让全部旧插件二进制失效。
这条规则在 [SDK 的 `Meta` 注释](https://github.com/Ellisata/iot-gateway-sdk/blob/main/driversdk/meta.go)
里有逐例说明。

> 注：新增**仅由可选 `Meta` 字段声明触发的增量 RPC 方法**按同一精神处理 ——
> v0.8.0 的 `action.*`、v0.9.0 的 `listTopics`（`Meta.Protocols[].TopicList`）都保持
> `APIVersion` 6：旧网关不会调用它不认识的方法，旧插件未声明能力时新网关不显示入口也不派发。
> 上表“新增 RPC 方法 = 是”针对的是会改变既有交互语义或要求双方同时具备的方法。

## 6. 如何确认现场版本

1. **网关启动日志**（启动时打印解析后的版本与插件线协议版本）：

   ```
   application starting... (version v1.0.0, plugin APIVersion 6)
   ```

2. **插件加载日志**（每个插件一条，版本来自 `Meta.Version`）：

   ```
   pluginhost: 已加载插件 iot-driver-modbus（协议 ModBus.TCP, ModBus.RTU，scope modbus，版本 v0.8.0，sha256 ...）
   ```

3. **网关身份 / 局域网发现**：`iot_gateway.firmware_version` 与广播报文里的
   `firmwareVersion`，均来自第 2 节的版本解析链。

4. **发行包 `MANIFEST.json`**（包根，`release.sh` / `release.bat` 生成）：

   ```json
   {
     "gateway": "v1.0.0",
     "os": "windows",
     "arch": "amd64",
     "buildTime": "2026-12-18T08:00:00Z",
     "sdk": "v0.9.0",
     "apiVersion": 6,
     "frameMagic": "IGP2",
     "drivers": "v0.8.0",
     "plugins": [
       {"name": "iot-driver-modbus", "version": "v0.8.0", "sha256": "..."}
     ]
   }
   ```

   这是现场核对最快、也最不容易被文件时间误导的入口：`apiVersion` 与插件列表都在里面。
   `install.sh` / `install.bat` 会把它一并复制到安装目录。主二进制与 `plugins/` 来自同一次
   构建；不要用文件时间或 tag 日期推断。

## 7. 发版检查清单

- [ ] 确认 `backend/go.mod` 的 SDK 版本、`drivers.version`、`driversdk.APIVersion` 三者已知。
- [ ] 在第 3 节追加本次发行行，不改历史行。
- [ ] 若 `APIVersion` 进位：更新第 4 节区间，并在 CHANGELOG 与发行说明里写明“全部插件必须重编”。
- [ ] 确认发行包里的主二进制与 `plugins/` 由同一次构建产出，且包根带 `MANIFEST.json`。
- [ ] 核对 `MANIFEST.json` 的 `gateway` / `apiVersion` / `drivers` 与本矩阵行一致。
- [ ] 确认主二进制启动日志打印的版本与发行 tag 一致（不一致说明构建脚本没传 `-X main.version`）。
