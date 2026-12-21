# iot-gateway · 工业 IoT 数据网关

[English](README.en.md) | 简体中文

[![CI](https://github.com/Ellisata/iot-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/Ellisata/iot-gateway/actions/workflows/ci.yml) ![License](https://img.shields.io/badge/license-AGPL--3.0-blue)
[![Release](https://img.shields.io/github/v/tag/Ellisata/iot-gateway?label=release&sort=semver&color=green)](https://github.com/Ellisata/iot-gateway/releases) ![Go](https://img.shields.io/badge/go-1.26-00ADD8)

**在工控机上采集 PLC 数据，通常要装运行时、数据库和一堆协议驱动，还得长期维护它们。** iot-gateway 用一个可执行文件 + 一个 `plugins/` 目录替代这一切：定时轮询 PLC / 工业设备，把数据推送到 MQTT / TDengine / InfluxDB / IoTDB —— 不用装数据库，不用装运行时。支持 Windows 服务 / Linux systemd / Docker 部署。

<!-- 控制台演示动图（Markdown 会清洗 <video>，GIF 是唯一可直接播放的形式） -->
![管理控制台概览](docs/images/demo.zh.gif)

- **单二进制，零外部依赖** —— 前端 `go:embed` 内嵌、SQLite 纯 Go 实现（免 CGO）；主程序 + `plugins/` 即完整系统。
- **协议驱动进程隔离** —— 18 种协议全部是 `plugins/` 下的独立进程：崩溃自动退避重启、卡死自动回收、替换二进制即热升级，主程序不受影响。
- **开箱自带 18 种协议** —— 西门子 S7、三菱 MC、欧姆龙 FINS、罗克韦尔 / 欧姆龙 / FANUC CIP、Modbus RTU/TCP、OPC UA、DL/T 645 电表、IEC 104、ABB RWS、ROS 2。
- **可靠的推送链路** —— 本地持久化 outbox 断网自动补发、变化才推送、配置零中断热加载；采集失败与通道断连自动报警。
- **多通道外发** —— MQTT / HTTP / Kafka / TDengine / InfluxDB / IoTDB，消息类通道支持自定义映射载荷。
- **内嵌 Web 控制台与开放接口** —— 中英双语控制台，管理设备、点位、协议、通道、报警、日志与流程；`/openApi/*` 供 MES / ERP 对接。

## 5 分钟试用

> 🌐 **在线演示**：<https://iot-gateway-demo.edwining.com/admin/dashboard>，账号 `admin / hand@123`，无需部署即可体验；请勿录入真实业务数据。

1. **下载**：从 [Gitee Releases](https://gitee.com/wang4856304/iot-gateway/releases) 或 [GitHub Releases](https://github.com/Ellisata/iot-gateway/releases) 获取对应平台发行包（Windows amd64、Linux amd64 / arm64）。
2. **解压**：保持 `iot-gateway`（Windows 为 `iot-gateway.exe`）与 `plugins/` 目录**同层**。
3. **运行**：`./iot-gateway`（Windows 双击 `iot-gateway.exe`）。
4. **打开控制台**：`http://<主机IP>:9082/admin`，默认账号 `admin / hand@123` —— **首次登录后请立即修改**；在「设备对象」新增设备与点位即可看到数据，「通道管理」添加 MQTT / TDengine / InfluxDB 即可外发。

> ⚠️ `plugins/` 缺失或为空时，网关能启动、能登录，但**一台设备也采不到**。发行包已自带插件，请勿只拷主程序。
>
> 手边没有 PLC？可先用 [`backend/cmd/loadtest`](backend/cmd/loadtest/README.md) 自带的假 PLC 跑通完整链路。

**适用场景**：中小产线、单机部署、Windows 工控机；西门子、三菱、欧姆龙、罗克韦尔、OPC UA、DL/T 645 电表、IEC 60870-5-104 变电站、ABB / FANUC / ROS 2 机器人。暂不覆盖 IEC 61850 / BACnet / CAN、RabbitMQ / MySQL / PostgreSQL 等下游、集群 HA 与可视化组态（欢迎提 Issue）。

## 核心特性

- **多协议采集**：18 种协议/传输驱动，支持寄存器批量读取与字节序/字序配置；协议实现完全在进程外插件中，放入 `plugins/` 即自动加载，无需停机重编。
- **可靠的采集与推送**：Worker 并发池调度、配置热加载；设备级批量分发、断网 outbox 补发、变化才推送；设备采集失败与通道断连自动报警。
- **多通道外发**：`mqtt` / `http` / `kafka` / `tdengine-v3` / `influxdb-v3` / `iotdb-v2`，同类型可建多条实例；消息类通道支持自定义映射载荷。
- **MQTT 订阅入时序库**：订阅外部 MQTT 的 JSON 报文，经内置映射或 JS 脚本转换为采集记录，写入 TDengine / InfluxDB / IoTDB。
- **工业设备协同与任务调度**：机器人任务管理（动作 / 点位双模式、执行快照与重放）与流程编排引擎（13 种步骤、并行分支、批量子流程、DAG 画布），由事件规则、cron 定时与报警触发——网关从数据采集延伸到设备协同。见[变更说明](docs/robot-task-scheduling.md)。
- **Web 控制台与开放接口**：设备对象、设备点位、协议、通道、订阅、报警、日志、密钥管理，中英双语；`/openApi/*` 供 MES / ERP 对接。可注册为 Windows 服务 / Linux systemd，开机自启、崩溃自动拉起。

## 系统架构

```
PLC / 设备 ─▶ 网关核心采集（Worker 池 / 热加载）─RPC─▶ plugins/iot-driver-*（进程外协议插件）
                  │
                  ├──▶ push 推送 ──▶ MQTT / TDengine / InfluxDB / IoTDB
                  │        └─断网─▶ SQLite outbox（恢复后补发）
                  └──▶ 断联报警 · Web 控制台(/admin) · Open API(/openApi)
```

> 协议驱动跑在**独立进程**（`plugins/` 下），网关经 RPC 调用，每次读写多一次进程间往返；协议实现不进入主二进制。

## 支持协议

共 **18 个协议名**，全部由 `plugins/` 下的进程外插件提供（协议名与 scope 沿用历史值，既有设备配置、`iot_protocol` 行与前端表单**无需迁移**）：

| 协议 | 传输方式 | 提供插件 |
|---|---|---|
| `ModBus.RTU` / `ModBus.TCP` | 串口 / 以太网 | `iot-driver-modbus` |
| `Siemens.S7` | 以太网 | `iot-driver-s7` |
| `Mitsubishi.MC.TCP` / `.Serial` | 以太网 / 串口 | `iot-driver-mitsubishi` |
| `Omron.FINS.UDP` / `.TCP` / `.Serial` / `.HostLinkTCP` | UDP / TCP / 串口 | `iot-driver-fins` |
| `Omron.CIP` / `Rockwell.CIP` / `FANUC.CIP` | EtherNet/IP | 各自 `iot-driver-*` |
| `OPC.UA` | 以太网 | `iot-driver-opcua` |
| `ABB.RWS` | 以太网 (HTTP/HTTPS) | `iot-driver-abb` |
| `DLT645.Serial` / `DLT645.TCP` | 串口 (RS-485/232) / 以太网 | `iot-driver-dlt645` |
| `IEC104` | 以太网 (TCP 2404) | `iot-driver-iec104` |
| `ROS2.Bridge` | rosbridge WebSocket (TCP 9090) | `iot-driver-ros2` |

> 地址写法、设备/点位扫描、控制下发等专属说明（ABB.RWS、DL/T 645、IEC 104、FANUC.CIP、ROS 2）见[详细说明](docs/details.md#协议专属说明)。

## MQTT 订阅入时序库

订阅外部 MQTT broker 上的 JSON 报文，映射为与本地采集一致的记录，统一汇入 **TDengine / InfluxDB / IoTDB**。适合设备或第三方平台已通过 MQTT 上报数据的场景。

- 每条订阅独立配置连接、Topic（支持通配符与多 Topic）、QoS 与鉴权；保存前可测试连接、用样例报文预览转换结果。
- 解析器可选内置映射 DSL 或 goja 脚本；仅改解析器时**原地热替换**，不重连 MQTT。
- 记录只投递到时序库通道（不投 MQTT，避免自激），复用推送引擎的攒批、outbox 与补发。
- 完整映射规则、`transform` 算子与设备/点位元信息收录见[详细说明](docs/details.md#mqtt-订阅入时序库详细规则)。

## 快速开始

**环境要求**：Go ≥ 1.26、Node.js ≥ 22（仅开发/构建需要；生产运行只需产物二进制）。

### 开发模式（前后端分离）

```bash
cd backend && go run .                       # 终端 1：后端 9082
cd frontend && npm install && npm run dev    # 终端 2：前端 4000
```

访问 `http://localhost:4000`（Vite 代理至 9082）；VS Code 用户可运行任务 `dev`。

### 生产构建（单二进制）

```bash
build.bat           # Windows：构建 Linux amd64/arm64/arm32 + Windows
build.bat windows   # 仅构建 Windows
```

产物为 `backend/iot-gateway(.exe)` + 同层插件目录（`backend/plugins-windows/` 等）。**两者必须一起拷贝**，把对应平台目录改名为 `plugins/` 放在可执行文件同级，然后运行 `./iot-gateway`（控制台 `http://<主机IP>:9082/admin`）。

> 主二进制**不含任何协议实现**；打包发行版请用 `release.sh`。插件打包、单插件重编与新增协议见[详细说明](docs/details.md#插件打包)。

### 服务化部署（开机自启）

Windows 管理员运行 `install.bat` / `uninstall.bat [--purge]`；Linux 运行 `sudo ./install.sh` / `sudo ./uninstall.sh [--purge]`。默认目录：Windows `%ProgramFiles%\iot-gateway`、Linux `/opt/iot-gateway`；`data/` 与 `log/` 写入该目录，`--purge` 卸载时连数据一并删除。

### Docker Compose

```bash
docker compose up -d --build    # 构建并后台启动；logs -f 跟踪日志，down 停止
```

控制台 `http://<主机IP>:9082/admin`；`./data` 与 `./log` 挂载进容器。**不要绑定挂载 `plugins/`**——镜像内已带全部插件，挂载空目录会遮蔽它们。

> 首次启动自动创建 `admin`，初始密码 `hand@123`；生产环境请**立即修改**，且不要让 `/admin` 直接暴露公网。加固建议见 [SECURITY.md](SECURITY.md)。

## 升级须知（破坏性变更）

协议驱动全部为进程外插件后，**主二进制与 `plugins/` 成对发行、成对替换**：两者的 `driversdk.APIVersion` 必须一致（不匹配会在握手阶段被拒绝加载）。当前 v1.0.0 依赖 SDK v0.9.0 与官方驱动 v0.8.0，线协议 `APIVersion` 为 6（本次未进位，v0.9.0 的插件无需重编）；同一 `APIVersion` 内把主二进制与 `plugins/` 成对换回旧版本即可回滚。配对矩阵见[版本兼容性](docs/version-compatibility.md)，细节见[详细说明](docs/details.md#升级须知完整)。

## 开放接口

外部系统凭「密钥管理」生成的密钥调用（请求头 `X-Api-Key`），覆盖设备 / 点位查询、报警明细、实时快照、控制下发、配置同步、设备扫描、机器人任务与流程编排等接口；完整契约、版本记录与错误码总表见[开放接口文档](backend/docs/openApi.md)（控制台「开放接口密钥」页的文档入口 `/openApiSecret/doc` 可查看在线版）。

## 配置说明

配置文件为 `backend/default.yaml`（`APP_ENV=dev|prod` 可切换覆盖），涵盖端口、JWT 密钥、SQLite 路径、插件开关与 `push.changeOnly` 等。完整配置项与注释见[详细说明](docs/details.md#配置说明)。

## 项目结构

`backend/`（Go 后端：采集、插件宿主、推送、订阅、HTTP 分层，前端经 `go:embed` 内嵌）· `frontend/`（Vue 3 管理前端）· `docs/`（使用文档）。技术栈：Go 1.26 + Gin + GORM · SQLite（纯 Go，免 CGO）· Vue 3 + Vite · 单二进制部署。

## 文档导航

| 文档 | 内容 |
|---|---|
| [详细说明](docs/details.md) | 协议专属说明、插件加载与打包、MQTT 订阅规则、升级细则、许可证 FAQ |
| [机器人任务与调度](docs/robot-task-scheduling.md) | 机器人任务管理与调度变更说明：任务定义/执行、流程编排、触发与调度、兼容约束 |
| [驱动插件指南](docs/driver-plugins.md) | 进程外插件的开发、生命周期、安全与排错（新增协议必读） |
| [驱动 SDK](https://github.com/Ellisata/iot-gateway-sdk) | Apache-2.0 的独立驱动开发套件（第三方 / 闭源驱动） |
| [版本兼容性](docs/version-compatibility.md) | 网关 / 官方驱动 / SDK 的发行配对矩阵与升级回滚规则 |
| [技术规范](backend/specs/README.md) | 分层架构、目录结构、开发规范 |
| [推送载荷契约](backend/specs/push-payload.md) · [订阅解析器规范](backend/specs/parser-plugins.md) | 外发字段语义与解析约定；映射 DSL / goja 脚本契约 |
| [开放接口文档](backend/docs/openApi.md) | `/openApi/*` 对外契约、版本记录与错误码总表（含机器人任务与流程编排） |
| [采集容量压测报告](backend/cmd/loadtest/README.md) | 各协议可承载的设备/点位容量与调优建议（[EN](backend/cmd/loadtest/README.en.md)） |
| [安全策略](SECURITY.md) · [贡献指南](CONTRIBUTING.md) · [更新日志](CHANGELOG.md) | 漏洞报告、提 Issue / PR、版本变更 |

> 完整文档索引见 [docs/](docs/README.md)。

## 参与贡献与社区

欢迎报告问题、补充文档、贡献协议驱动或推送通道，见 [CONTRIBUTING.md](CONTRIBUTING.md)；安全漏洞请勿公开 Issue，参见 [SECURITY.md](SECURITY.md)。

- **Issue**：[GitHub](https://github.com/Ellisata/iot-gateway/issues) / [Gitee](https://gitee.com/wang4856304/iot-gateway/issues)（任选其一，两边都会跟进）。
- **微信 / 邮件**：扫码添加作者微信，或邮件 `15289288565@163.com`。

<img src="docs/images/wechat.png" width="240" alt="作者微信二维码" />

## 许可证

- 网关核心与官方驱动：[AGPL-3.0](LICENSE)；驱动 SDK：[Apache-2.0](https://github.com/Ellisata/iot-gateway-sdk)。
- 公司内部部署、经 Open API / MQTT 对接自有系统**无需开源**；修改后分发或通过网络对外提供服务须按 AGPL 提供源码。
- OEM / 闭源交付可购买商业授权。

完整 FAQ、闭源驱动边界与商业授权方式见[详细说明](docs/details.md#许可证与-faq) 与 [LICENSING.md](LICENSING.md)；外部贡献按 [CLA.md](CLA.md) 授权。
