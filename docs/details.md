# 详细说明

> 本文收录 [README](../README.md) 中下沉的细节：各协议专属说明、插件加载与打包、MQTT 订阅规则、升级须知与许可证 FAQ。

## 协议专属说明

> 协议名与 scope 沿用历史值，既有设备配置、`iot_protocol` 行与前端表单**无需迁移**。

### ABB.RWS

通过 ABB 的 **Robot Web Services** REST 接口采集，可读 IO 信号、RAPID 变量、控制器面板状态、关节/笛卡尔位姿与系统信息；自动识别 RWS 1.0（IRC5/RW6，Digest 认证）与 RWS 2.0（OmniCore/RW7，Basic 认证）。地址写法见插件源码的地址语法说明，例如 `signal:Local/DRV_1/DI1`、`rapid:T_ROB1/Mod1/nTest`、`panel:ctrlstate`、`motion:ROB_1/joint/rax_1`、`system:rwversion`。

### DL/T 645

`DLT645.Serial` / `DLT645.TCP` 采集 DL/T 645-2007 与 1997 两个方言的多功能电能表（电压/电流/功率/功率因数/电能/电表状态字），支持 RS-485 直连与串口服务器/DTU 透传两种链路。点位地址即**数据标识**：内置字典收录 A 相电压 `02010100`、组合有功总电能 `00000000` 等常用项，厂商私有标识按 `DI:字节数:小数位[:标志]` 显式声明（如 `12345678:2:0:s`）。数据的字节数、小数位与符号由数据标识本身决定（不由类型下拉决定），下拉类型只决定输出形态。TCP 的 `host` 填串口服务器地址、`port` 填其透传端口。

### IEC 60870-5-104

`IEC104` 作为主站（客户端）连接站端 2404 端口，完成 STARTDT 握手后发起总召唤，并持续接收总召唤应答与自发/周期上送，按信息对象地址（IOA）维护快照供采集引擎轮询读取。

- 点位地址即 **IOA**（十进制或 `0x` 十六进制，范围 0..16777215；0 保留给站级总召唤，不可写）；读路径的数据类型只决定输出形态，实际解码由站端下发的 ASDU 类型决定，逐点缺失用质量码表达，只有链路级失败才触发重连。
- **设备扫描**按 2404 端口 STARTDT 握手识别站端；**点位扫描**通过一次总召唤把应答中出现过的 IOA 列为候选。
- **控制下发**支持单点命令（`C_SC_NA_1`）、双点命令（`C_DC_NA_1`）与归一化/标度化/短浮点设定值（`C_SE_NA/NB/NC_1`）；点位 `bool` 走单点、`int`/`float` 走设定值，扩展类型 `DoubleCommand` / `SetpointNormalized` / `SetpointScaled` / `SetpointFloat` 逐点区分；设备级 `commandMode` 选择直接执行或先选择后执行（`select`）。控制下发需网关 `control.enabled` 且点位 `rw_permission` 含 `W`。

### FANUC.CIP

通过 EtherNet/IP（CIP 显式消息）采集发那科机器人的数值寄存器 R[]——整型走对象 0x6B、实型走 0x6C，**读写均支持**；连接前用 ListIdentity 校验厂商号 591。同一 class 下连续（间隙 ≤16）的点位自动合并为块读（`Get_Attribute_All`），默认 100 个/请求、上限 124，设为 1 关闭；设备拒绝或数据错位时自动退回单读并暂停块读 5 分钟。位置寄存器 PR/CURPOS、DI/DO/GI/GO 与字符串寄存器 SR 暂不支持。

### ROS 2 Bridge

`ROS2.Bridge` 通过机器人侧的 **rosbridge** WebSocket（默认 `ws://<主机>:9090`）订阅 topic 采集字段；网关与机器人之间走 TCP，不要求 DDS 组播可达。点位地址为 `topic#字段路径`（如 `/joint_states#position[0]`），嵌套对象与数组按实际长度展开。

- **topic 配置**：每行 `topic|type|qos|depth|throttleMs|stampField|maxBytes|staleMs`，后七项可省略。`stampField` 默认 `header.stamp`，把消息头里的源端时间写进采集记录（取不到时回落到报文到达时刻，`none` 关闭）；`maxBytes` 是该 topic 单条报文的字节上限，超过时整帧丢弃，避免点云/图像这类超大消息拖慢采集；`staleMs` 覆盖设备级新鲜度窗口（0 表示该 topic 不判过期，适合低频与 latched / 一次性 topic）。
- **数据过期**：topic 超过新鲜度窗口没有新报文时，其点位报 `QualityBadStale`（质量码 4，报文恢复后自动回到正常）；持续静默期间按窗口重复上报，供点位质量报警去抖。
- **从设备读取 topic 列表**：设备配置卡提供「从设备读取 topic 列表」按钮，按表单当前 rosbridge 地址经插件调用 `/rosapi/topics`，把设备上实际存在的 topic 以 `topic|type` 逐行写回文本框（原内容非空时先确认，覆盖写入）；由插件可选能力 `Meta.Protocols[].TopicList` + `listTopics` 提供（官方驱动 v0.8.0 起支持）。
- **设备扫描**逐主机探测 rosbridge 端点（WebSocket 建连 + `/rosapi/topics` 应答判据），只能发现启用了 rosbridge 的机器人；**点位扫描**对每个 topic 临时订阅并采样一条报文，把 JSON 字段展开为 `topic#field.path` 点位。
- **控制下发**支持两条路径：`controlTopic` 把单点写入合并进控制帧模板后整帧发布（可配看门狗与安全帧）；`controlServices` 把急停、模式切换、任务触发这类一次性命令映射为 ROS 2 Service 调用（`service:/名称[#参数路径]`，请求-应答，能拿到服务明确的成功或拒绝）。仍需网关 `control.enabled` 且点位 `rw_permission` 含 `W`。

## 插件目录与加载方式

- 每个插件编译为 `iot-driver-<目录名>`（Windows 加 `.exe`），放在**可执行文件同级的 `plugins/`** 目录。
- 网关按 `plugin.dir`（默认 `plugins`，空或相对路径时**相对可执行文件所在目录**解析，而非当前工作目录）与 `plugin.glob`（默认 `iot-driver-*`）扫描目录，**启动即加载，运行期新放入的插件也会被自动加载**。
- `plugin.enabled` **出厂即为 `true`**：协议全部来自插件，关掉它网关就**不支持任何协议**（设备被静默跳过，只有一行 WARN）。
- 插件源码在独立仓库 [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers)：仓库根的 `drivers.version` 固定驱动版本、`drivers.txt` 列出要打包的驱动，`build.sh` / `release.sh` / `backend/Dockerfile` 在构建期用 `go get` 拉取源码后交叉编译打进发行包（**一个插件都没编出来时构建直接失败**，不会产出没有协议的包）。
- 加载插件等于**以网关自身的 OS 权限执行该目录下的程序**——插件是可信代码而非沙箱内容，部署时须保证该目录仅管理员可写，详见 [SECURITY.md](../SECURITY.md)。

### 采集容量与调优

各协议可承载的设备/点位容量与调优建议，见[采集容量压测报告](../backend/cmd/loadtest/README.md)。该报告自 2026-09 起全部采自**插件版**（每次读写多一次网关 ↔ 插件 RPC 往返，读数已含该开销），覆盖 7 个协议在扫描频率 1000/200/100ms × RTT 0/10/20ms 下的完整矩阵，另含 DL/T 645 专节（`ABB.RWS` 未纳入本轮压测）；帧数模型与调优结论见[容量测试结论](../backend/specs/capacity-testing.md)。

## 驱动 SDK（Apache-2.0）

第三方可以基于独立仓库 [`iot-gateway-sdk`](https://github.com/Ellisata/iot-gateway-sdk) 编写协议插件，**包括闭源驱动**。SDK 以 Apache-2.0 发布、零第三方依赖、不 import 网关核心；驱动作为独立进程通过线协议与网关通信，因此闭源驱动不构成 AGPL 衍生作品。官方 12 个驱动在独立仓库 [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers) 维护，保持 AGPL-3.0；本仓库通过 `backend/go.mod`（SDK 与 testkit）和 `drivers.version`（驱动）按版本依赖，不 vendoring 它们的源码。许可证边界见 [LICENSING.md](../LICENSING.md)。

## MQTT 订阅入时序库（详细规则）

订阅外部 MQTT broker 上主题的 JSON 报文，按映射规则转换为与本地采集一致的记录，写入已启用的 **TDengine / InfluxDB / IoTDB** 通道。

```
外部设备 / 平台 ──MQTT──▶ Broker ──订阅──▶ 订阅引擎（JSON → 采集记录）──▶ 推送引擎 ──▶ TDengine / InfluxDB
```

- **只写时序库通道**：记录只投递给 `tdengine-v3` / `influxdb-v3` / `iotdb-v2`，**不投 MQTT 等普通通道**——订阅主题与发布主题相同时会形成自激。转换结果复用推送通道的攒批、断网缓存（outbox）与补发。
- **每条订阅独立连接**：Broker / 端口 / Client ID / 用户名密码 / Topic（支持 `+`、`#` 通配符，多个 Topic 用英文逗号分隔并共用同一套映射与 QoS）/ QoS `0`~`2` 分别配置；保存前可「测试连接」，并用样例报文「预览」转换结果（均不落库）。
- **解析器**：每个订阅可选「内置映射」或「脚本」。内置映射即下一条的声明式 DSL；脚本在 goja 中运行 `function parse(msg, ctx)`，用于 DSL 表达不了的报文（逐报文 1–500ms 超时，超时后重建 VM；不提供文件、网络与 `require`），控制台内置解析器编辑器。仅修改解析器时**原地热替换**，不重连 MQTT。契约见[解析器规范](../backend/specs/parser-plugins.md)，脚本写法见[脚本指南](../backend/docs/parser-scripts.md)。
- **映射规则**：`root` 指定取值根（默认 `$`，整篇报文为数组时自动逐条拆条，也可显式写 `$.data[*]`）；目标字段是采集记录的白名单（设备 ID / 设备名称 / 点位 ID / 点位说明 / 采集值 / 类型类别 / 质量码等，未知字段保存即拒）；每个字段支持 `path`（JSON 路径）、`const`（固定值）、`template`（模板拼接）、`map`（值映射，用于外部类型与质量码翻译）四种取值方式，并可附加 `transform` 算子链（`scale` / `round` / `trim` / `default` / `hexDecode` / `base64Decode` / `bitfield` / `regex`）；`topicPattern` 可按主题路径段取名（配合 `source: "topic"`），`fanout` 可把一条报文扇出成多条测点记录；`filter` 为隐式 AND 的过滤条件（`eq` / `neq` / `gt` / `gte` / `lt` / `lte` / `contains` / `in` / `notin` / `exists` / `notexists`）。
- **采集时间**：报文自带时间时可映射到 `collectedAt`（epoch 秒 / 毫秒 / 微秒 / 纳秒与常见日期串，归一为毫秒精度本地时间）；未配置或无法识别时按收到报文的时间落库。
- **设备 / 点位元信息**：时序库只保存 ID 与数值，订阅报文里出现过的设备 / 点位会按自然键 `(deviceId, deviceAddressId)` 异步收录到「订阅设备与点位」页（不含采样值），便于按名称查询与后续统计分析。该页支持手工维护：新增 / 编辑 / Excel 导入（逐行返回错误）/ 模板下载；来源列区分「自动」与「手工」，手工行不会被后续自动收录覆盖，可批量删除（≤200，仅手工行）并「恢复为自动」。
- 订阅配置每 10 秒比对校验和热加载，新增 / 修改 / 删除 / 启停**无需重启网关**；运行状态页展示每个订阅的连接状态、报文数 / 记录数 / 跳过数 / 丢弃数 / 错误数与最近错误。

## 插件打包

插件**不需要逐个手动编译**——构建入口读取仓库根的 `drivers.txt`（要打包的驱动目录名）与 `drivers.version`（驱动仓库 tag），用 `go get` 拉取已发布驱动源码后交叉编译，**目录名即产物名**：

- `drivers.txt` 每行一个驱动目录名，每个装成 `iot-driver-<目录名>`（Windows 加 `.exe` 后缀）；
- 用与主二进制**同一份** `GOOS` / `GOARCH` / `GOARM` 环境编译——插件与宿主架构不一致时网关照样启动，但该插件会被静默跳过，表现为「设备建好了却采不到值」；
- **一个插件都没装出来时构建直接失败**，不会产出没有协议的包。

| 打包入口 | 运行环境 | 产物 |
|---|---|---|
| `build.bat` / `build.sh` | Windows / Linux·macOS | `backend/iot-gateway(.exe)` + `backend/plugins-<平台>/`（与主二进制同层） |
| `backend/package.bat` | Windows | 同上，一次产出 4 个平台目录（`plugins-linux/`、`plugins-linux-arm64/`、`plugins-linux-arm/`、`plugins-windows/`） |
| `release.sh` / `release.bat` | Linux·macOS / Git Bash、Windows cmd | `release/` 下的 `*.zip` / `*.tar.gz`，压缩包内就是 `iot-gateway(.exe)` + `plugins/` 两层 |
| `backend/Dockerfile` | 容器（多阶段构建） | 镜像内 `/app/plugins/`，出厂即带全部插件 |

**只重编单个插件**（改了某个协议、或本地验证），在驱动仓库检出目录里直接 `go build`：

```bash
cd ../iot-gateway-drivers        # git clone https://github.com/Ellisata/iot-gateway-drivers
go build -o ../iot-gateway/backend/plugins/iot-driver-modbus ./modbus   # Windows 加 .exe
```

想复现发行包里的那一份，则按 `drivers.version` 在临时模块里 `go get` 该版本再 `go build -o`（`build.sh` 的 `build_plugins` 就是这段逻辑）。

**新增协议**在 [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers) 仓库新增一个顶层目录，并在本仓库的 `drivers.txt` 里加一行，**无需改动构建逻辑**——下一次打包就会安装它。唯一约束是**目录名 = 产物名，必须唯一且不嵌套**（所以是 `omroncip` / `rockwellcip`，而不是 `omron/cip`）。

> 本地构建产出的目录带平台后缀（`plugins-windows/` 等），是为了避免四个平台的同名产物互相覆盖——混在一个目录里会覆盖成错的架构，而且**覆盖后不报任何错**。部署时把对应平台的目录改名为 `plugins/` 并放到可执行文件同级即可，`release.sh` 已经替你做好了这一步。

## 升级须知（完整）

协议驱动全部搬为进程外插件后，**主二进制与 `plugins/` 是成对发行、成对测试的关系**：

- **官方支持成对替换**：升级时把**主二进制与 `plugins/` 目录作为一个整体**替换，不要只换其中一个。
- **技术判据只有一条**：插件的 `driversdk.APIVersion` 必须与网关编译时链接的一致；不匹配的插件在握手阶段被拒绝加载，不会静默误解析。**同一 `APIVersion` 内**的混搭可以加载，但不属于官方配对组合；**跨 `APIVersion`** 则必然失效。
- **v0.9.0 起线协议 `APIVersion` 为 6**：v0.8.6 / v0.8.7 的插件（`APIVersion` 5）不能装到 v0.9.0，反过来同样不行；升级到 v0.9.0 必须把主二进制与 `plugins/` 一起替换。SDK v0.7.1 新增源端时间戳、事件推送与过期质量子码，官方驱动版本为 v0.7.0。
- **v1.0.0 线协议 `APIVersion` 保持 6**：依赖 SDK v0.9.0 与官方驱动 v0.8.0；本次只新增可选能力（ROS 2 表单读取 topic 列表的 `TopicList` / `listTopics`、`driver.Actioner` 动作接口与 ROS 2 `actions` 配置），不改动既有线协议，v0.9.0 的插件可直接加载、无需重编。
- **回滚**：把旧二进制与旧 `plugins/` **成对换回**即可回到旧版本软件；数据库迁移为追加式（新版本新增的表在旧版本中不会被使用），跨大版本回滚前建议用 `iot-gateway backup create` 备份数据。
- **协议名没变**：原有的 12 个协议名与类型 scope 沿用原值，**既有设备配置、`iot_protocol` 行、前端表单都不需要迁移**（`ABB.RWS` 与 `DLT645.Serial` / `DLT645.TCP` 是新增的协议，只影响新建设备）。

完整的版本关系、官方发行配对矩阵与升级规则见[版本兼容性](version-compatibility.md)。

**Docker 部署注意**：`docker-compose.yml` 里原先的 `./plugins:/app/plugins:ro` 绑定挂载会**遮蔽镜像内已构建好的插件**（宿主目录为空 = 网关没有任何协议），现已注释掉。若确需在运行期挂载插件（灰度 / 热升级），**必须先把发行包 `plugins/` 的内容拷进宿主目录**再挂载，并保持只读。

## 配置说明

配置文件为 `backend/default.yaml`，可用 `APP_ENV=dev|prod` 切换 `dev.yaml` / `prod.yaml` 覆盖。主要配置项：

```yaml
server:
  port: 9082          # HTTP 服务端口
jwt:
  secret: ""          # JWT 签名密钥：留空则每次启动随机生成（重启后登录态失效）；
                      # 生产环境建议固定，优先读环境变量 IOT_GATEWAY_JWT_SECRET
  expireHour: 24      # 登录令牌有效期
log:
  level: INFO         # 日志级别
  maxSizeMB: 10       # 日志滚动大小
  maxDays: 30         # 日志保留天数
sqlite:
  path: data/iot-gateway.db   # SQLite 数据文件路径
plugin:
  enabled: true       # 进程外协议插件总开关：出厂即为 true —— 全部协议都来自插件，
                      # 关掉它网关不支持任何协议。加载插件 = 以网关自身的 OS 权限执行
                      # plugins/ 下的程序（可信代码，非沙箱），务必保证目录仅管理员可写
  dir: plugins        # 插件目录：空或相对路径时相对「可执行文件所在目录」解析
push:
  changeOnly: true    # 变化才推送：点位值或质量码与上次投递相同就不再外发，降低带宽与写入量。
                      # 启动、新增或改配通道后的首轮总是全量投递。依赖周期心跳时置 false。
```

## 许可证与 FAQ

本项目以 [GNU AGPL-3.0](../LICENSE) 协议开源。以下 FAQ 帮助你快速判断自己的使用场景（仅为友好说明，不构成法律意见）：

**Q1：我在公司内部部署使用（采集自家产线数据），需要开源自己的代码吗？**

不需要。AGPL 的源码开放义务只在**分发**软件或**将其作为网络服务对外提供**时触发。内部使用未修改版本，不向外部用户提供服务，无需开放任何源码。

**Q2：我通过 Open API / MQTT 对接自己的系统（MES、ERP、大屏等），我的业务代码需要以 AGPL 开源吗？**

不需要。你的系统经网络接口与本网关通信，属于独立程序间的数据交互，你的业务代码不是本项目的衍生作品，不受 AGPL 约束。

**Q3：什么情况下我必须开放源码？**

修改了本项目源码，且满足以下任一条件：① 将修改后的版本**分发**给他人（含打包出售、随硬件交付）；② 将修改后的版本**通过网络向用户提供服务**（含部署给第三方使用）。此时须按 AGPL-3.0 向相应对象提供完整的对应源码。

**Q4：我可以为本项目开发闭源的协议驱动 / 推送通道吗？**

- 编译进本网关二进制的驱动 / 通道属于衍生作品，须随项目以 AGPL-3.0 开源。
- 以**独立进程**经网络与本网关交互（如独立采集程序、独立推送代理）则不受约束。
- 欢迎将自研驱动 / 通道以 AGPL-3.0 贡献回社区，见 [CONTRIBUTING.md](../CONTRIBUTING.md)——项目采用注册表 + 接口的插件式设计，接入成本很低。

**Q5：网关采集、推送的数据受 AGPL 约束吗？**

不受。数据归使用者所有，AGPL 只约束软件本身及其衍生作品，不会「传染」到采集、传输、存储的数据。

**Q6：我是硬件 / 网关设备厂商，想把本项目嵌入产品销售，可以吗？**

可以，两条路径任选：① 按 AGPL-3.0 履行义务，向购买者提供完整对应源码；② 联系我们购买**商业授权**，免除 AGPL 义务，支持闭源 OEM 嵌入。

**Q7：如何获得闭源商用 / OEM / 双授权？**

联系 `<15289288565@163.com>`，说明使用场景（OEM 嵌入、SaaS、二次开发交付等），我们提供商业许可。

---

- 外部贡献默认按 [CLA.md](../CLA.md) 授权给项目维护方，并随项目以 AGPL-3.0 许可；商业版仓库与本仓库代码相互独立。
- 开源咨询与商业授权请联系：`<15289288565@163.com>`
