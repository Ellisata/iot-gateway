# IoT 网关对外开放接口文档

> 本文档面向**第三方系统开发人员**，描述通过网关开放接口（`/openApi/*`）查询设备数据、同步配置以及下发控制 / 任务 / 流程的方式。
> 除 **4.8 控制下发**、**4.13~4.15 物模型配置写入/删除**、**4.16.3 配置写入**、
> **4.17 插件二进制下发**、**4.18 设备扫描**、**4.21 设备连接测试**与
> **4.24~4.27 机器人任务 / 流程编排 / 定时调度 / 报警触发**（含写接口）外，接口均为只读查询；
> 4.8 会改变现场设备状态，调用前请确认已获得操作授权；4.24 / 4.25 会向机器人下发动作或写入点位（受 `control.enabled` 等约束），
> 4.26 / 4.27 可按计划或报警自动拉起流程执行，同样会改变现场设备状态；
> 4.13~4.15 与 4.16.3 只修改网关内配置，不触达现场设备；4.17 会向网关写入并加载可执行文件，
> 等价于远程代码执行；4.18 会主动向本机网段发起 TCP/UDP 探测，4.21 会真实连接一次现场设备，
> 两者都只应部署在受信管理网络。

## 版本记录

| 版本 | 日期 | 变更内容 | 破坏性变更 |
| ---- | ---- | -------- | ---------- |
| v1.0 | 2026-08-27 | 首次发布：设备分页查询、设备地址分页查询 | - |
| v1.1 | 2026-09-07 | 新增：批量查询设备名称（4.2）、批量查询点位标签（4.3）；后续接口章节编号顺延 | - |
| v1.2 | 2026-10-09 | 新增：分批同步设备与点位（4.5，**游标翻页**，一次拿一批设备及其全部点位）；点位对象新增 `createdAt`/`updatedAt`（4.4 与 4.5 同时生效）；§3.3 补游标分页说明 | - |
| v1.3 | 2026-10-09 | 新增：设备可靠性统计（4.6）、点位异常 top-N（4.7）—— 报警口径的可用率与异常排行，供外部跨网关汇总 | - |
| v1.4 | 2026-10-10 | 4.6 的量纲调整：`availability` 由 0~1 小数改为**百分数 0~100**（保留两位小数），`downSeconds` / `mttrSeconds` 改为四舍五入的整秒 | ⚠️ 是（`availability` 量纲变了，与 0~1 时期对接过的调用方需改按百分数解析） |
| v1.5 | 2026-10-31 | 新增 4.8 控制下发（写 PLC 点位）。**唯一会改变现场设备状态的开放接口**，受 `control.enabled`、协议 `Writable`、点位 `W` 权限三层约束 | - |
| v1.6 | 2026-11-02 | 4.8 写入权限收紧：绑定了物模型属性的点位，属性 `access_mode` 也必须含 `W`（新增错误码 `40039`）。`RW` 点位绑定 `R` 属性时不再允许写入 | ⚠️ 是（此前能写的「RW 点位 + R 属性」现在返回 `40039`） |
| v1.7 | 2026-11-06 | 新增：报警历史分页（4.9）、当前活跃报警（4.10）、越限记录分页（4.11）—— 与 4.6/4.7 的聚合报表互补，提供明细级查询 | - |
| v1.8 | 2026-11-06 | 新增：分批同步订阅设备与点位（4.12，游标翻页，形态与 4.5 一致；数据源是订阅报文维护的设备/点位元信息索引） | - |
| v1.9 | 2026-11-09 | 新增：物模型与属性批量 upsert（4.13，按 `code` / `identifier` 自然键创建或更新，跨模型部分成功） | - |
| v1.10 | 2026-11-09 | 新增：物模型批量删除（4.14）、物模型属性批量删除（4.15），按自然键逐条删除并返回逐条结果 | - |
| v1.11 | 2026-11-11 | 新增：配置同步（4.16）—— 能力协商、五域只读、推送通道/告警 Webhook/运行开关/设备点位批量写。读接口返回脱敏期望态与 `contentHash`，供管理平台做模板部署与漂移检测 | - |
| v1.12 | 2026-11-12 | 新增：协议插件二进制下发（4.17）—— 插件环境/上传限制、已加载插件快照、multipart 上传与可选 `X-Content-SHA256` 完整性校验，供管理平台按 `os/arch` 选包 | - |
| v1.13 | 2026-11-13 | 新增：设备扫描（4.18）—— 局域网设备扫描、任务进度/续扫/取消、点位扫描。只提供扫描能力，不提供“扫描后直接建库”；设备与点位下发仍走 4.16.3 的 `deviceConfig/batchUpsert` | - |
| v1.14 | 2026-11-14 | 新增：设备实时数据快照（4.19）—— 设备在线/采集中/采集引擎状态与逐点最新值、质量码、是否过期，供管理平台实时监控。只读，值来自采集引擎内存快照 | - |
| v1.15 | 2026-11-14 | 新增：控制能力查询（4.20）—— 按设备编码查询 `control.enabled`、协议可写性与不可写原因，供管理平台决定是否展示写值入口。写值仍走 4.8 | - |
| v1.16 | 2026-11-14 | 新增：设备连接测试（4.21）—— 用未保存的协议 + 连接配置真实连接一次设备，供管理平台新建设备对象时校验。只探测，不改配置、不改设备状态 | - |
| v1.17 | 2026-11-15 | 新增：推送通道连通性测试（4.16.7）—— 用未保存的通道配置真实连接一次下游，供管理平台保存推送通道前校验。只探测，不落库、不改网关配置 | - |
| v1.18 | 2026-11-15 | 新增：采集组列表（4.16.2）—— 返回网关各设备的采集组 ID/编码/名称，供管理平台的推送通道「采集组订阅」下拉框使用（`config.groupIds` 是网关本地主键） | - |
| v1.19 | 2026-11-15 | 新增：出站映射预览（4.16.8）—— 用固定样例批次试编码 mapping-json / script，供管理平台可视化映射编辑器即时预览。只编码，不发送、不落库 | - |
| v1.20 | 2026-11-16 | 新增：推送通道运行状态（4.22）—— 推送引擎内存快照，含连接状态、队列/补发深度、发布/写出计数、最近成功与错误，供管理平台按网关聚合监控。只读，不触达下游；重启清零 | - |
| v1.21 | 2026-11-21 | 点位对象新增绑定的物模型属性（`propertyId`/`propertyIdentifier`/`propertyName`/`propertyModelId`/`propertyModelName`，4.4 与 4.5 同时生效）；未绑定属性时各项为空串 | - |
| v1.22 | 2026-11-21 | 4.3 批量点位标签同步补齐上述五个物模型属性字段，三个只读点位接口口径一致 | - |
| v1.23 | 2026-11-25 | 物模型属性的 `kind` 改为可选、仅作语义说明：不再参与点位绑定校验，绑定后也可修改；被点位绑定后仅 `accessMode` 仍锁定（`41018`） | - |
| v1.24 | 2026-11-27 | 新增：推送通道最近推送报文（4.23）—— 推送引擎内存环形缓冲，每通道最近 100 条、载荷最多 2 KiB 预览，供管理平台通道监控查看。只读，不触达下游；重启 / 热加载后清空 | - |
| v1.25 | 2026-12-17 | 新增：机器人任务编排（4.24）—— 任务定义与执行记录分离，动作模式（`driver.Actioner`）与点位模式，执行 / 重放 / 取消 / 事件；新增错误码 `40040`、`43001`–`43011` | - |
| v1.26 | 2026-12-18 | 新增：流程编排（4.25）、流程定时调度（4.26）、流程报警触发（4.27）—— 十三种步骤、并行分支 / 批量迭代 / 条件分支与 DAG 画布；新增错误码 `44001`–`44018` | - |

## 兼容性承诺

- 已发布字段的**名称、类型、语义不会变更或删除**；
- 只做增量扩展：新增字段、新增可选请求参数、新增错误码；
- 新增字段不影响既有调用方解析（请集成方忽略未知字段而非报错）；
- 错误码一经对外发布只增不改。

## 1. 接入准备

### 1.1 获取访问密钥

请联系网关管理员。管理员在网关管理端「开放接口密钥」页面创建密钥后将 **AppKey** 提供给接入方。

### 1.2 安全须知

- ⚠️ 密钥通过 HTTP 请求头 `X-Api-Key` **明文传输**，本接口仅限**内网/专线环境**使用，请勿经公网暴露；
- 密钥请妥善保管，勿写入代码仓库或前端代码；
- 密钥泄露时请立即通知管理员重新生成。

## 2. 认证方式

所有开放接口均需在请求头中携带密钥：

```
X-Api-Key: <管理员分配的 AppKey>
```

| 场景 | 结果 |
| ---- | ---- |
| 未携带 `X-Api-Key` 头 | 返回 HTTP **401**，`code=70003`（密钥为空） |
| 密钥无效/不存在 | 返回 HTTP **401**，`code=70004`（密钥无效） |

> 说明：出于安全考虑，「密钥不存在」与「密钥错误」统一返回 70004，不做区分，
> 这是**有意设计**，以避免攻击者探测有效密钥，请勿反复试探。

## 3. 统一约定

### 3.1 基础地址

```
http://<网关IP>:9082
```

> 端口以实际部署配置为准，默认 `9082`。

### 3.2 统一响应信封

所有业务响应的 HTTP 状态码均为 `200`，通过响应体判断结果：

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": { ... },
  "serverTime": "2026-08-27 10:30:00"
}
```

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| code | string | 业务码，`"0"` 表示成功 |
| msg | string | 描述信息（当前随网关语言配置，通常为中文） |
| isSuccess | boolean | 是否成功，**建议以此为主要判断依据** |
| data | object | 业务数据，失败时为 `null` |
| serverTime | string | 服务器时间，格式 `yyyy-MM-dd HH:mm:ss` |

> ⚠️ 重要：业务失败（如参数错误、资源不存在）HTTP 状态码同样是 `200`，
> **唯一例外是认证失败返回 `401`**。请勿仅依赖 HTTP 状态码判断业务结果。

### 3.3 分页约定

分页查询接口遵循统一的请求/响应结构：

- 请求参数：`page`（页码，从 1 开始，必填）、`size`（每页条数，1~100，必填）；
- 响应 `data` 结构：

```json
{
  "page": 1,
  "size": 20,
  "total": 135,
  "records": [ ... ]
}
```

> **例外：4.5 / 4.12 分批同步用「游标」而非 `page`/`size`。** 它们的响应是
> `{size, hasMore, nextAfter, records}`，没有 `total`。全量遍历场景下，`OFFSET` 翻页
> 在遍历途中发生增删会让未读区间整体位移、造成漏读或重读；游标按有序主键续读不受影响。
> 详见 4.5 / 4.12。

### 3.4 时间格式

所有时间字段格式为 `yyyy-MM-dd HH:mm:ss`（服务器本地时间）。
特殊地，设备的 `lastSuccessTime` 为空字符串 `""` 时表示**尚无成功采集记录**。

### 3.5 幂等与调用频率

- 除 4.8 与 4.13~4.15 外，所有开放接口均为幂等的只读查询；
- 4.8 控制下发使用 `requestId` 做幂等：相同值重复调用返回首次结果，不重复写 PLC；
- 4.13 物模型 upsert 以 `code`（模型）与 `identifier`（属性）为自然键：重复提交同一份数据不会产生重复行，
  第二次只会把已有行更新为请求中的值；
- 4.14 / 4.15 删除已不存在的模型或属性时分别返回 `41002` / `41004`，**不会**视为成功；
  外部系统若按「确保不存在」重试，可把这两个码当作已删除处理；
- 控制下发受设备级/点位级每分钟写入次数限制，超限返回 `40038`，请退避后重试；
- 建议 `size` 按需取值、全量遍历时依次翻页；请勿高频轮询，一般场景下 5~30 秒轮询一次足够。

## 4. 接口列表

### 4.1 分页查询设备

获取接入网关的设备列表及其在线状态。

```
GET /openApi/device/page
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| page | int | 是 | 页码，≥1 |
| size | int | 是 | 每页条数，1~100 |
| name | string | 否 | 设备名称，模糊匹配 |

**响应字段（records 内元素）**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 设备 ID（查询点位时使用） |
| name | string | 设备名称 |
| protocolName | string | 协议名称（如 `ModBus.TCP`、`Siemens.S7` 等，与网关「协议管理」页显示的协议名一致） |
| description | string | 设备描述 |
| status | int | 配置状态：`1`=启用，`0`=停用 |
| online | boolean | 当前是否在线（由采集引擎判定，长时间未成功采集视为离线） |
| lastSuccessTime | string | 最近一次成功采集时间；`""` 表示尚无成功记录 |
| createdAt | string | 创建时间 |
| updatedAt | string | 更新时间 |

> 注意：对外接口不返回 PLC 连接配置等敏感字段（protocolJson、内部 ID 等），此为有意裁剪。

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/device/page?page=1&size=20&name=温度"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "page": 1,
    "size": 20,
    "total": 2,
    "records": [
      {
        "id": "a1b2c3d4e5f6",
        "name": "1号PLC",
        "protocolName": "ModBus.TCP",
        "description": "车间A 1号线 PLC",
        "status": 1,
        "online": true,
        "lastSuccessTime": "2026-08-27 10:29:58",
        "createdAt": "2026-08-01 09:00:00",
        "updatedAt": "2026-08-20 14:12:33"
      }
    ]
  },
  "serverTime": "2026-08-27 10:30:00"
}
```

### 4.2 批量查询设备名称

根据设备 ID 列表批量查询设备名称。适用于外部系统已持有设备 ID、需要展示名称的场景（如报表、大屏），
一次请求即可完成 ID → 名称 的批量映射，无需逐个调用 4.1 翻页查找。

```
POST /openApi/device/names
Content-Type: application/json
```

**请求参数（JSON Body）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| ids | string[] | 是 | 设备 ID 列表，至少 1 个（如 `["id1","id2"]`） |

**响应字段（data 为数组）**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 设备 ID |
| name | string | 设备名称 |

> 说明：
> - 返回顺序与传入 `ids` 顺序一致；
> - **库中不存在的 ID 不会出现在返回结果里**（不报错、不占位），调用方需自行判断缺失；
> - 单次请求建议不超过 100 个 ID，超长列表请分批请求。

**示例**

```bash
curl -X POST -H "X-Api-Key: your-app-key" -H "Content-Type: application/json" \
     -d '{"ids":["a1b2c3d4e5f6","f6e5d4c3b2a1","not-exist-id"]}' \
     "http://192.168.1.100:9082/openApi/device/names"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": [
    { "id": "a1b2c3d4e5f6", "name": "1号PLC" },
    { "id": "f6e5d4c3b2a1", "name": "2号PLC" }
  ],
  "serverTime": "2026-09-07 10:30:00"
}
```

### 4.3 批量查询点位标签

根据设备 ID 数组 + 点位 ID 数组批量查询点位标签（label）。适用于外部系统已持有设备 ID 与点位 ID、
需要展示点位中文说明的场景（如报表、大屏），一次请求即可完成 点位ID → 标签 的批量映射，
无需按设备逐个调用 4.1 / 4.4 翻页查找。

```
POST /openApi/deviceAddress/labels
Content-Type: application/json
```

**请求参数（JSON Body）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| deviceIds | string[] | 是 | 设备 ID 列表，至少 1 个 |
| addressIds | string[] | 是 | 点位 ID 列表，至少 1 个 |

> `deviceIds` 作归属校验：不属于这些设备的点位视为不存在。

**响应字段（data 为数组）**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 点位 ID |
| deviceId | string | 所属设备 ID |
| deviceName | string | 所属设备名称；设备已被删除时为空串 `""` |
| label | string | 点位标签（地址名称的中文说明，如"温度"、"电流"） |
| propertyId | string | 绑定的物模型属性 ID；**未绑定为空串** |
| propertyIdentifier | string | 属性标识（如 `temperature`）；未绑定为空串 |
| propertyName | string | 属性显示名；未绑定为空串 |
| propertyModelId | string | 属性所属物模型 ID；未绑定为空串 |
| propertyModelName | string | 属性所属物模型名称；未绑定为空串 |

> 说明：
> - 返回顺序与传入 `addressIds` 顺序一致；
> - **库中不存在的点位 ID（或不属于传入设备的点位）不会出现在返回结果里**（不报错、不占位），调用方需自行判断缺失；
> - 单次请求建议 `deviceIds`、`addressIds` 各不超过 100 个，超长列表请分批请求。

**示例**

```bash
curl -X POST -H "X-Api-Key: your-app-key" -H "Content-Type: application/json" \
     -d '{"deviceIds":["a1b2c3d4e5f6"],"addressIds":["f6e5d4c3b2a1","0e9d8c7b6a5f","not-exist-id"]}' \
     "http://192.168.1.100:9082/openApi/deviceAddress/labels"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": [
    {
      "id": "f6e5d4c3b2a1", "deviceId": "a1b2c3d4e5f6", "deviceName": "1号PLC", "label": "炉膛温度",
      "propertyId": "9b1c2d3e4f5a", "propertyIdentifier": "temperature", "propertyName": "炉膛温度",
      "propertyModelId": "7a8b9c0d1e2f", "propertyModelName": "温湿度传感器"
    },
    {
      "id": "0e9d8c7b6a5f", "deviceId": "a1b2c3d4e5f6", "deviceName": "1号PLC", "label": "主轴电流",
      "propertyId": "", "propertyIdentifier": "", "propertyName": "",
      "propertyModelId": "", "propertyModelName": ""
    }
  ],
  "serverTime": "2026-09-07 10:35:00"
}
```

### 4.4 分页查询设备地址（点位定义）

按设备查询其点位（地址）定义列表。依赖 4.1 返回的 `id` 作为 `deviceId`。

```
GET /openApi/deviceAddress/page
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| page | int | 是 | 页码，≥1 |
| size | int | 是 | 每页条数，1~100 |
| deviceId | string | 是 | 所属设备 ID（4.1 返回的 id） |
| name | string | 否 | 地址名称，模糊匹配 |

**响应字段（records 内元素）**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 点位 ID |
| deviceId | string | 所属设备 ID |
| name | string | 地址名称 |
| label | string | 名称的中文说明（如"温度"、"电流"） |
| propertyId | string | 绑定的物模型属性 ID；**未绑定为空串** |
| propertyIdentifier | string | 属性标识（如 `temperature`）；未绑定为空串 |
| propertyName | string | 属性显示名（如"炉膛温度"）；未绑定为空串 |
| propertyModelId | string | 属性所属物模型 ID；未绑定为空串 |
| propertyModelName | string | 属性所属物模型名称（如"温湿度传感器"）；未绑定为空串。属性标识只在模型内唯一，跨模型同名时靠它区分 |
| commonDataType | string | 通用数据类型名（与管理端展示一致） |
| dataType | string | 协议内部数据类型名（如 `modbus.bool`、`s7.int16`），驱动解码用 |
| rwPermission | string | 读写权限：`R`=只读，`W`=只写，`RW`=读写 |
| scanFrequency | int | 采集扫描频率，单位毫秒 |
| description | string | 点位描述 |
| status | int | 配置状态：`1`=启用，`0`=停用 |
| createdAt | string | 创建时间 |
| updatedAt | string | 更新时间（改配置即变，可用于判断"这个点位是不是刚改过"） |

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/deviceAddress/page?page=1&size=50&deviceId=a1b2c3d4e5f6"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "page": 1,
    "size": 50,
    "total": 12,
    "records": [
      {
        "id": "f6e5d4c3b2a1",
        "deviceId": "a1b2c3d4e5f6",
        "name": "D100/temperature",
        "label": "炉膛温度",
        "propertyId": "9b1c2d3e4f5a",
        "propertyIdentifier": "temperature",
        "propertyName": "炉膛温度",
        "propertyModelId": "7a8b9c0d1e2f",
        "propertyModelName": "温湿度传感器",
        "commonDataType": "float32",
        "dataType": "modbus.float32",
        "rwPermission": "R",
        "scanFrequency": 1000,
        "description": "1号线炉膛温度",
        "status": 1,
        "createdAt": "2026-08-01 09:10:00",
        "updatedAt": "2026-08-20 14:12:33"
      }
    ]
  },
  "serverTime": "2026-08-27 10:30:05"
}
```

### 4.5 分批同步设备与点位

一次性拉取**全部设备及其点位定义**，用于外部系统的全量数据同步。每页返回一批设备，
**点位嵌套在设备内**，所以一台设备不会因为"暂无点位"而丢失。

```
GET /openApi/device/sync
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| after | string | 否 | **游标**：上一页响应里的 `nextAfter`；**首次请求不传** |
| size | int | 是 | 每页设备条数，1~100 |

**响应 `data`**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| size | int | 本次请求的 `size`（回显） |
| hasMore | boolean | 是否还有下一页 |
| nextAfter | string | 下一页游标；`hasMore` 为 `false` 时为空串 `""` |
| records | array | 本页设备列表，每个元素见下 |

**`records` 内元素**：先是 4.1 的全部设备字段（`id`/`name`/`protocolName`/`description`/
`status`/`online`/`lastSuccessTime`/`createdAt`/`updatedAt`，语义完全一致），外加：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| addresses | array | 该设备的全部点位；**无点位时是 `[]`（不是 `null`）**。每项字段与 4.4 的点位对象一致 |
| addresses[].id | string | 点位 ID |
| addresses[].deviceId | string | 所属设备 ID |
| addresses[].name | string | 地址名称（设备地址写法，如 `%MW100`） |
| addresses[].label | string | 名称的中文说明（如"温度"、"电流"） |
| addresses[].propertyId | string | 绑定的物模型属性 ID；**未绑定为空串** |
| addresses[].propertyIdentifier | string | 属性标识（如 `temperature`）；未绑定为空串 |
| addresses[].propertyName | string | 属性显示名；未绑定为空串 |
| addresses[].propertyModelId | string | 属性所属物模型 ID；未绑定为空串 |
| addresses[].propertyModelName | string | 属性所属物模型名称；未绑定为空串 |
| addresses[].commonDataType | string | 通用数据类型名 |
| addresses[].dataType | string | 协议内部数据类型名（如 `modbus.float32`） |
| addresses[].rwPermission | string | `R` / `W` / `RW` |
| addresses[].scanFrequency | int | 采集扫描频率，单位毫秒 |
| addresses[].description | string | 点位描述 |
| addresses[].status | int | `1`=启用，`0`=停用 |
| addresses[].createdAt | string | 创建时间 |
| addresses[].updatedAt | string | 更新时间 |

**遍历方式**

```
after = ""                      # 首次不传
loop:
    resp = GET /openApi/device/sync?size=100[&after=<after>]
    process(resp.data.records)
    if not resp.data.hasMore: break
    after = resp.data.nextAfter
```

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/device/sync?size=2"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "size": 2,
    "hasMore": true,
    "nextAfter": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
    "records": [
      {
        "id": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
        "name": "1号PLC",
        "protocolName": "ModBus.TCP",
        "description": "车间A 1号线 PLC",
        "status": 1,
        "online": true,
        "lastSuccessTime": "2026-10-09 10:28:11",
        "createdAt": "2026-08-01 09:00:00",
        "updatedAt": "2026-08-20 14:12:33",
        "addresses": [
          {
            "id": "f6e5d4c3b2a1f6e5d4c3b2a1f6e5d4c3",
            "deviceId": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4",
            "name": "D100",
            "label": "炉膛温度",
            "commonDataType": "float32",
            "dataType": "modbus.float32",
            "rwPermission": "R",
            "scanFrequency": 1000,
            "description": "1号线炉膛温度",
            "status": 1,
            "createdAt": "2026-08-01 09:10:00",
            "updatedAt": "2026-08-20 14:12:33"
          }
        ]
      },
      {
        "id": "b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5",
        "name": "2号PLC（暂无点位）",
        "protocolName": "Siemens.S7",
        "description": "",
        "status": 1,
        "online": false,
        "lastSuccessTime": "",
        "createdAt": "2026-08-02 10:00:00",
        "updatedAt": "2026-08-02 10:00:00",
        "addresses": []
      }
    ]
  },
  "serverTime": "2026-10-09 10:30:00"
}
```

> **说明：**
> - **按设备 `id` 升序返回**（与 4.1 的 `created_at` 倒序不同）。`id` 是时间有序的 UUID，
>   因此遍历途中新增的设备会排在后面被同一次遍历读到，被删除的设备自然消失 —— **不漏读、不重读**。
> - **`after` 请原样回传上一页的 `nextAfter`**，不要自行拼造。`after` 不合法不会报错，
>   但会从"大于该值"的位置续读，可能跳过设备。
> - **停用（`status=0`）的设备与点位照常返回**，靠 `status` 字段自行取舍，与 4.1 / 4.4 一致。
> - **单页体积**：`size` 上限 100，一台设备的点位数不受限制。点位特别多的网关请把 `size` 调小。
> - 遍历结束的标志是 `hasMore` 为 `false`（此时 `nextAfter` 为 `""`），**不是**某页 `records` 变空。

### 4.6 设备可靠性统计

按统计窗口汇总每台设备的断联故障情况，输出可用率、故障段数、累计停机时长与 MTTR。
数据取自**报警口径**（去抖后落库的故障段，见下方说明）。

```
GET /openApi/alarm/deviceReliability
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| from | string | 是 | 统计起始日期，格式 `YYYY-MM-DD`，**含当天** |
| to | string | 是 | 统计截止日期，格式 `YYYY-MM-DD`，**含当天**（窗口实际到 `to` 次日 00:00:00） |
| limit | int | 否 | 只返回可用率最低的前 N 名，1~500 |

> - 窗口 **≤ 90 天**，超限返回 `PARAM_ERROR`；`to` 早于 `from`、或日期格式不对同样报错。
> - `from`/`to` **刻意必填、不给默认值** —— 统计口径不藏在服务端默认值里，由调用方对齐自己的统计周期。
> - **`limit` 省略或 ≤0 = 不截断（返回全部）**。这与 4.7 的 `limit` 默认语义**刻意相反**：设备是天然有限的维度，截断后的列表容易被误读成"全网设备清单"。想按其它字段（故障段数 / MTTR）自行重排的调用方，不传 `limit` 即可拿到全量。

**响应 `data`**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| gatewayId | string | 本网关 ID（跨网关汇总时用它标注每行归属） |
| gatewayName | string | 本网关名称 |
| records | array | 设备可靠性列表，按可用率升序（最差在前）；**无故障设备时为空数组 `[]`**（不是 `null`） |

**`records` 内元素**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| deviceId | string | 设备 ID |
| deviceName | string | 设备名称（名称快照，设备已删除仍有值） |
| episodes | int | 窗口内故障段数 |
| downSeconds | number | 窗口内累计停机秒数，**四舍五入到整秒**（跨窗口边界的段按重叠部分计入；未恢复的段算到窗口终点） |
| mttrSeconds | number | 平均修复时长（秒），**四舍五入到整秒**，只统计窗口内开始且已恢复的段；**无已完成故障时为 `-1`** |
| availability | number | 可用率**百分数（0~100）**，四舍五入到两位小数（如 `99.31` 即 99.31%）；**分母是整窗口** |
| windowSeconds | number | 窗口总秒数（供调用方按自己的分母重算可用率） |
| ranking | int | 按可用率升序的排名，1 = 最差 |

> **说明：**
> - **窗口内一次故障都没有的设备不会出现在结果里**（等价于可用率 100%）。结果集只覆盖"出过故障的设备"，可直接当"最差设备排行"用，但**不是**全量设备清单。
> - 带 `limit` 时 `ranking` 仍是**全局名次**（截断发生在排序之后），所以 `limit=10` 拿到的是"最差的前 10 台"。
> - **`availability` 是取整前的原始可用率排出来的名次**：`ranking` 与结果顺序按未取整的值定序，只有输出值保留两位小数。停机只差几秒的两台设备因此不会并列，名次也不会落在设备 ID 上。
> - **`availability` 的分母是整窗口，未扣除网关自身停机时间** —— 网关停机期间不轮询、不产生报警，那段时间在所有设备上都被算作在线。需要扣除的调用方请用 `windowSeconds` 自行重算（网关观测不到自己的停机区间）。
> - **口径是"报警口径"**：只有去抖后落库的故障段才计入（连续 N 轮采集失败才报），低于去抖阈值的抖动不产生报警、不计入。因此算出的可用率会略高于"真实"可用率 —— 它与网关的报警定义保持一致；与第三方 uptime 对比时差距就出在这里。

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/alarm/deviceReliability?from=2026-10-01&to=2026-10-09&limit=10"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "gatewayId": "gw-01",
    "gatewayName": "1号网关",
    "records": [
      {
        "deviceId": "a1b2c3d4e5f6",
        "deviceName": "1号PLC",
        "episodes": 3,
        "downSeconds": 5400,
        "mttrSeconds": 1800,
        "availability": 99.31,
        "windowSeconds": 777600,
        "ranking": 1
      }
    ]
  },
  "serverTime": "2026-10-09 21:00:00"
}
```

### 4.7 点位异常 top-N

按统计窗口汇总采集异常最突出的点位。**采集质量异常与超限分开计数**，不合并：前者要找运维（地址 / 解析问题），后者可能只是工艺波动。

```
GET /openApi/alarm/pointAbnormal
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| deviceId | string | 否 | 只看某台设备下的点位；不传 = 全部设备 |
| from | string | 是 | 统计起始日期 `YYYY-MM-DD`，含当天 |
| to | string | 是 | 统计截止日期 `YYYY-MM-DD`，含当天 |
| limit | int | 否 | 返回前 N 名，1~500；**省略或 ≤0 时服务端默认 20** |

> - 窗口规则与 4.6 相同（`from`/`to` 必填、格式校验、**≤ 90 天**）。
> - `deviceId` 与 `limit` 可一起用：只传 `deviceId` 拿该设备全部上榜点位，只传 `limit` 拿全厂前 N。
> - **`limit` 省略时的默认值是服务端的**（与 4.6 的"省略 = 不截断"刻意相反）—— 点位比设备多 1~2 个数量级，不兜底会返回长尾。

**响应 `data`**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| gatewayId | string | 本网关 ID |
| gatewayName | string | 本网关名称 |
| records | array | 点位异常列表，按异常段数降序；**无异常点位时为空数组 `[]`**（不是 `null`） |

**`records` 内元素**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| targetId | string | 点位 ID（即 4.4 / 4.5 返回的点位 `id`） |
| targetName | string | 「设备名.点位名」拼串，**直接用于展示**；是名称快照，设备删除后仍可读 |
| deviceId | string | 所属设备 ID（分组 / 过滤用这个） |
| qualityEpisodes | int | 窗口内采集质量异常段数 |
| thresholdEpisodes | int | 窗口内超限段数 |
| totalEpisodes | int | 两者之和 |
| lastOccurTime | string | 窗口内最近一次异常的首次发生时间；无异常时为空串 `""` |
| ranking | int | 按 `totalEpisodes` 降序的排名，1 = 最差 |

> **说明：**
> - `targetName` 是拼串，名字里含点号时会有歧义，**不要拆**它来取设备名 —— 要设备请用 `deviceId`。
> - `ranking` **不是速率**：采集频率高的点位单位时间内判定次数更多，抖动型点位因此更容易上榜；永久性坏点不受影响（边沿触发，永远只有一段）。

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/alarm/pointAbnormal?from=2026-10-01&to=2026-10-09&limit=20"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "gatewayId": "gw-01",
    "gatewayName": "1号网关",
    "records": [
      {
        "targetId": "f6e5d4c3b2a1",
        "targetName": "1号PLC.炉膛温度",
        "deviceId": "a1b2c3d4e5f6",
        "qualityEpisodes": 12,
        "thresholdEpisodes": 5,
        "totalEpisodes": 17,
        "lastOccurTime": "2026-10-08 14:22:03",
        "ranking": 1
      }
    ]
  },
  "serverTime": "2026-10-09 21:00:00"
}
```

### 4.8 控制下发（写 PLC 点位）

> ⚠️ 这是开放接口中**唯一会改变现场设备状态**的端点。调用方必须先获得操作授权，
> 并在每次下发前向操作人员确认设备处于可安全操作的状态。

**请求**

```
POST /openApi/control/write
X-Api-Key: <AppKey>
Content-Type: application/json
```

```json
{
  "deviceId": "a1b2c3d4e5f6",
  "requestId": "b6f0b0c6-4d7e-4b6a-9f3a-2f6f1c0a9d11",
  "verify": true,
  "items": [
    { "deviceAddressId": "addr-1", "value": "42" }
  ]
}
```

| 字段 | 必填 | 说明 |
| ---- | ---- | ---- |
| `deviceId` | 是 | 目标设备 id |
| `requestId` | 建议 | 幂等键。相同值重复调用返回首次结果，不重复写 PLC；MQTT/重试场景必须提供 |
| `verify` | 否 | `true` 时写后回读校验（仅对有读权限的点位生效） |
| `items[].deviceAddressId` | 是 | **点位 id，不是 PLC 地址**；必须属于该设备、启用且 `rw_permission` 含 `W`；若该点位绑定了物模型属性，属性的 `access_mode` 也必须含 `W` |
| `items[].value` | 是 | 目标值的字符串形式，按点位数据类型由插件编码（bool 可用 `true`/`false`/`1`/`0`） |

单次最多 50 个点。**批量写不是事务**：每个点位独立返回结果。

**前置条件**（任一不满足即拒绝，不会触达设备）：

1. 网关 `control.enabled=true`；
2. 协议插件声明了 `Writable`；
3. 点位 `rw_permission` 含 `W`；
4. 若点位绑定了物模型属性，属性 `access_mode` 含 `W`（属性是业务语义上界，`R` 属性即使点位 `RW` 也只读）；
5. 设备当前在采集任务中且链路在线（本接口不触发重连）；
6. 未超过设备级/点位级写频率限制。

**响应**

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "requestId": "b6f0b0c6-4d7e-4b6a-9f3a-2f6f1c0a9d11",
    "deviceId": "a1b2c3d4e5f6",
    "deviceName": "1号PLC",
    "protocolName": "ModBus.TCP",
    "duplicate": false,
    "results": [
      {
        "addressId": "addr-1",
        "addressName": "40001",
        "addressLabel": "温度",
        "dataType": "int16",
        "rwPermission": "RW",
        "value": "42",
        "resultValue": "42",
        "readbackValue": "42",
        "verified": true,
        "ok": true,
        "code": 0,
        "message": ""
      }
    ]
  },
  "serverTime": "2026-10-31 10:30:00"
}
```

- `results[].code`：`0` 成功、`1` 地址无效、`2` 只读、`3` 值非法、`4` 不支持、`5` 设备拒绝、`6` 链路失败/状态未知；
- `duplicate=true` 表示该 `requestId` 已处理过，本次未重复下发；
- 链路失败时整批状态可能未知，请回读点位或现场确认后再决定是否重试。

### 4.9 报警历史分页

分页查询网关落库的报警记录（断联 / 采集质量 / 超限 / 恢复）。与 4.6 / 4.7 的聚合报表互补：
那两条回答「谁最差」，本接口回答「具体是哪几条报警」。

```
GET /openApi/alarm/pageAlarm
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| page | int | 是 | 页码，从 1 开始 |
| size | int | 是 | 每页条数，1~100 |
| targetName | string | 否 | 目标名称，模糊匹配 |
| targetType | string | 否 | `device` / `channel` / `point` / `point_threshold`，省略 = 全部 |
| alarmType | string | 否 | `offline` / `quality` / `threshold` / `recover`，省略 = 全部 |
| status | string | 否 | `active` / `cleared`，省略 = 全部 |

**响应 `data`**

分页结构（见 §3.3），`records` 内元素：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 报警 ID |
| targetId | string | 报警目标 ID（设备 / 通道 / 点位） |
| targetName | string | 目标名称（发生时快照，目标删除后仍可读） |
| targetType | string | `device` / `channel` / `point` / `point_threshold` |
| alarmType | string | `offline` / `quality` / `threshold` / `recover` |
| alarmTypeName | string | 报警类型的中文名称（如「断联报警」） |
| level | string | 报警级别 |
| content | string | 报警内容 |
| status | string | `active` / `cleared` |
| statusName | string | 状态的中文名称（「未恢复」/「已恢复」） |
| firstOccurTime | string | 首次发生时间 |
| lastOccurTime | string | 最近一次发生时间 |
| clearTime | string | 恢复时间；未恢复时为空串 `""` |
| createdAt | string | 创建时间 |
| updatedAt | string | 更新时间 |

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/alarm/pageAlarm?page=1&size=20&status=active&alarmType=offline"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "page": 1,
    "size": 20,
    "total": 1,
    "records": [
      {
        "id": "0b6f4f8e-6f2e-4a8e-9d5c-2f7b0f3c1a11",
        "targetId": "a1b2c3d4e5f6",
        "targetName": "1号PLC",
        "targetType": "device",
        "alarmType": "offline",
        "alarmTypeName": "断联报警",
        "level": "critical",
        "content": "设备连续 3 轮采集失败",
        "status": "active",
        "statusName": "未恢复",
        "firstOccurTime": "2026-11-06 08:12:30",
        "lastOccurTime": "2026-11-06 08:13:00",
        "clearTime": "",
        "createdAt": "2026-11-06 08:12:30",
        "updatedAt": "2026-11-06 08:13:00"
      }
    ]
  },
  "serverTime": "2026-11-06 10:30:00"
}
```

### 4.10 当前活跃报警

返回当前**未恢复**的断联报警（离线设备 + 离线通道）。等价于「离线目标列表」，
不分页 —— 活跃目标是需要立即处理的那一小撮，分页只会让调用方多写一层循环。

```
GET /openApi/alarm/listActive
```

**请求参数**：无。

**响应 `data`**

报警对象数组，元素字段与 4.9 的 `records` 完全一致；按 `firstOccurTime` 倒序。
无活跃报警时为空数组 `[]`（不是 `null`）。

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/alarm/listActive"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": [
    {
      "id": "0b6f4f8e-6f2e-4a8e-9d5c-2f7b0f3c1a11",
      "targetId": "a1b2c3d4e5f6",
      "targetName": "1号PLC",
      "targetType": "device",
      "alarmType": "offline",
      "alarmTypeName": "断联报警",
      "level": "critical",
      "content": "设备连续 3 轮采集失败",
      "status": "active",
      "statusName": "未恢复",
      "firstOccurTime": "2026-11-06 08:12:30",
      "lastOccurTime": "2026-11-06 08:13:00",
      "clearTime": "",
      "createdAt": "2026-11-06 08:12:30",
      "updatedAt": "2026-11-06 08:13:00"
    }
  ],
  "serverTime": "2026-11-06 10:30:00"
}
```

### 4.11 越限记录分页

分页查询越限样本明细。与 4.9 的**报警**是两件事：报警是去抖后的状态机（连续 N 轮
才报），本表按**原始越限**逐条留证（同一连续越限段内节流）—— 因此 1~2 轮的尖峰
只在这里看得到。

```
GET /openApi/alarm/pageThresholdRecord
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| page | int | 是 | 页码，从 1 开始 |
| size | int | 是 | 每页条数，1~100 |
| deviceId | string | 否 | 只看某台设备；省略 = 全部 |
| name | string | 否 | 点位名称，模糊匹配 |

**响应 `data`**

分页结构（见 §3.3），`records` 内元素：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| id | string | 记录 ID |
| deviceId | string | 所属设备 ID |
| deviceName | string | 设备名称（发生时快照） |
| addressId | string | 点位 ID（即 4.4 / 4.5 返回的点位 `id`） |
| addressName | string | 点位名称 |
| value | string | 触发越限的采集值 |
| kind | string | 值类型（bool / int / float / str） |
| bound | string | 命中的条件：`range` 时为 `high` / `low`，其余为算子名本身 |
| boundName | string | 命中条件的可读名（「超上限」/「低于下限」/「大于」等） |
| thresholdOp | string | 写入时的阈值算子快照 |
| thresholdValue | string | 写入时的操作数快照（**JSON 数组字符串**，如 `["80","100"]`） |
| occurredAt | string | 越限发生时间 |

> - `thresholdOp` / `thresholdValue` 是**写入时的快照**：改配置后历史记录仍可自证当时
>   用的是哪条规则。
> - 本表只保留最近 90 天，更早的记录会被清理。

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/alarm/pageThresholdRecord?page=1&size=20&deviceId=a1b2c3d4e5f6"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "page": 1,
    "size": 20,
    "total": 1,
    "records": [
      {
        "id": "5c2b1f0e-7d8a-4f21-b3e4-9a6c8d5e2f10",
        "deviceId": "a1b2c3d4e5f6",
        "deviceName": "1号PLC",
        "addressId": "f6e5d4c3b2a1",
        "addressName": "40001",
        "value": "105",
        "kind": "int",
        "bound": "high",
        "boundName": "超上限",
        "thresholdOp": "range",
        "thresholdValue": "[\"0\",\"100\"]",
        "occurredAt": "2026-11-06 09:41:12"
      }
    ]
  },
  "serverTime": "2026-11-06 10:30:00"
}
```

### 4.12 分批同步订阅设备与点位

一次性拉取**订阅报文里出现过的全部设备及其点位元信息**，用于外部系统的全量同步。
形态与 4.5 一致（游标分批、点位嵌套在设备内），但**数据源不同**：这里读的是网关的
订阅设备/点位索引（`mqtt_subscription_device_point`），由 MQTT 订阅报文解析结果或
管理端手工维护，**不是**本地 PLC 设备表。

因此本接口没有协议名、在线状态、采集时间等采集字段。

```
GET /openApi/subscription/devicePoint/sync
```

**请求参数（Query）**

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| after | string | 否 | **游标**：上一页响应里的 `nextAfter`；**首次请求不传** |
| size | int | 是 | 每页设备条数，1~100 |

**响应 `data`**（与 4.5 同形）

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| size | int | 本次请求的 `size`（回显） |
| hasMore | boolean | 是否还有下一页 |
| nextAfter | string | 下一页游标；`hasMore` 为 `false` 时为空串 `""` |
| records | array | 本页设备列表，每个元素见下 |

**`records` 内元素**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| deviceId | string | 订阅设备 ID（报文解析出的设备身份） |
| deviceName | string | 设备名称；订阅/手工均未配置时为空串 `""` |
| points | array | 该设备的全部点位；**恒为非空数组**（设备由点位行反推而来） |

**`points` 内元素**

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| deviceId | string | 所属设备 ID（与父级相同，便于调用方展平） |
| deviceAddressId | string | 点位 ID |
| deviceAddressLabel | string | 点位标签（如"电流"、"电压"） |
| kind | string | 数据类型类别（如 `float`）；未配置时为空串 |
| source | string | 维护方式：`auto`=订阅报文自动收录，`manual`=手工新增/编辑/导入 |
| createdAt | string | 首次收录时间 |
| updatedAt | string | 元信息最近更新时间 |

**遍历方式**

```
after = ""                      # 首次不传
loop:
    resp = GET /openApi/subscription/devicePoint/sync?size=100[&after=<after>]
    process(resp.data.records)
    if not resp.data.hasMore: break
    after = resp.data.nextAfter
```

**示例**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/subscription/devicePoint/sync?size=2"
```

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "size": 2,
    "hasMore": false,
    "nextAfter": "",
    "records": [
      {
        "deviceId": "meter-1",
        "deviceName": "电表1",
        "points": [
          {
            "deviceId": "meter-1",
            "deviceAddressId": "current",
            "deviceAddressLabel": "A相电流",
            "kind": "float",
            "source": "auto",
            "createdAt": "2026-10-01 09:00:00",
            "updatedAt": "2026-10-01 12:00:00"
          },
          {
            "deviceId": "meter-1",
            "deviceAddressId": "voltage",
            "deviceAddressLabel": "电压",
            "kind": "float",
            "source": "manual",
            "createdAt": "2026-10-02 09:00:00",
            "updatedAt": "2026-10-02 09:00:00"
          }
        ]
      }
    ]
  },
  "serverTime": "2026-11-06 10:30:00"
}
```

> **说明：**
> - **按 `deviceId` 升序返回**，游标即上一页最后一条 `deviceId`。`after` 请原样回传
>   上一页的 `nextAfter`，不要自行拼造。
> - **一页按设备切分**：一台设备的所有点位都在同一页里，不会把设备切到两页。
> - **不存在「零点位设备」**：设备是从点位行反推出来的，没有点位就不会有这一行；
>   与 4.5 不同，`points` 不会是空数组。
> - **`source=manual` 的行**是运维手工确认过的元信息，后续订阅报文不会再覆盖它；
>   需要以自动收录为准时，管理端可把该行交还自动维护。
> - 遍历结束的标志是 `hasMore` 为 `false`（此时 `nextAfter` 为 `""`），**不是**某页
>   `records` 变空。

### 4.13 物模型与属性批量 upsert

按自然键批量创建或更新物模型及其属性：模型按 `code` 匹配，属性在模型内按 `identifier` 匹配；
**不存在则创建，存在则更新**。本接口只修改网关内的物模型配置，不触达现场设备，
也不会删除请求中未出现的模型或属性。

**请求**

```
POST /openApi/thingModel/batchUpsert
X-Api-Key: <AppKey>
Content-Type: application/json
```

```json
{
  "models": [
    {
      "code": "th_sensor",
      "name": "温湿度传感器",
      "category": "sensor",
      "version": "1.0.0",
      "description": "车间环境传感器",
      "status": 1,
      "properties": [
        {
          "identifier": "temperature",
          "name": "温度",
          "kind": "float",
          "accessMode": "R",
          "unit": "℃",
          "description": "",
          "sortOrder": 10,
          "status": 1
        },
        {
          "identifier": "humidity",
          "name": "湿度",
          "kind": "float",
          "accessMode": "R",
          "unit": "%"
        }
      ]
    }
  ]
}
```

**请求字段**

| 字段 | 必填 | 说明 |
| ---- | ---- | ---- |
| `models` | 是 | 1~100 条模型 |
| `models[].code` | 是 | 模型标识（字母开头，仅字母数字下划线短横线，≤64）。**自然键**：本接口按它定位模型，改名等同于新建（旧模型保留）；改名请在控制台物模型编辑里做 |
| `models[].name` | 是 | 模型显示名（≤100 字符，全局唯一） |
| `models[].category` | 否 | 分类 code：内置 `sensor` / `meter` / `actuator` / `robot` / `plc` / `other`，或管理平台维护的自定义 code（小写字母开头，可含小写字母、数字、`_`、`-`，≤32）；省略 = 保持原值（新建时为未分类），显式 `""` = 未分类 |
| `models[].version` | 否 | ≤32 字符；省略 = 保持原值（新建时 `1.0.0`） |
| `models[].description` | 否 | ≤500 字符；省略 = 保持原值 |
| `models[].status` | 否 | `1` 启用 / `0` 停用；省略 = 保持原值（新建时 `1`） |
| `models[].properties` | 否 | 该模型下要同步的属性，最多 200 条；省略或空数组表示**不改动**该模型的属性 |
| `models[].properties[].identifier` | 是 | 属性标识符（字母开头，仅字母数字下划线，≤64）。**模型内自然键**：本接口按它定位属性，改名等同于新建（旧属性保留）；改名请在控制台属性编辑里做 |
| `models[].properties[].name` | 是 | 属性显示名（≤100 字符） |
| `models[].properties[].kind` | 否 | 仅作语义说明，不参与点位绑定校验：`bool` / `int` / `uint` / `float` / `string` / `time`；新建省略 = 未指定，更新省略 = 保持原值 |
| `models[].properties[].accessMode` | 新建必填 | `R` / `W` / `RW`；更新时省略 = 保持原值 |
| `models[].properties[].unit` | 否 | ≤32 字符；省略 = 保持原值 |
| `models[].properties[].description` | 否 | ≤500 字符；省略 = 保持原值 |
| `models[].properties[].sortOrder` | 否 | 0~99999；新建省略时取该模型当前最大值 +10，更新省略 = 保持原值 |
| `models[].properties[].status` | 否 | `1` 启用 / `0` 停用；省略 = 保持原值（新建时 `1`） |

**语义说明**

- **可选字段**：省略表示“不改动”；显式传空串表示清空（`category` 空串即未分类）。
  `kind` 显式传空串 = 未指定；`accessMode` 更新时显式传空串属于非法值。
- **事务边界是模型**：同一模型的元数据与全部属性在一个事务里提交；任一属性失败会回滚该模型
  （包括元数据），其它模型不受影响 —— 因此一批请求可能部分成功。
- **不删除**：请求中未出现的属性保持原样；本接口没有删除模型或属性的能力。
- **已绑定属性**：属性一旦被点位（`device_address.property_id`）绑定，`accessMode`
  的实际变更会被拒绝（`41018`），需先在管理端解除绑定；`kind` 只是说明，随时可改。
- **批次内重复**：同一批次重复出现同一 `code` 时，首次出现者生效，后续条目失败；
  同一模型内重复出现同一 `identifier` 时，整个模型失败。
- **名称唯一**：模型名称全局唯一，与其它模型撞名时该模型失败（`41001`）。
- `action=updated` 表示**匹配并同步成功**，即使本次提交的值与库中完全相同。

**响应**

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "total": 1,
    "success": 1,
    "failed": 0,
    "created": 1,
    "updated": 0,
    "propertiesCreated": 2,
    "propertiesUpdated": 0,
    "models": [
      {
        "code": "th_sensor",
        "name": "温湿度传感器",
        "action": "created",
        "id": "0b1c2d3e4f5a",
        "properties": [
          { "identifier": "temperature", "action": "created", "id": "a1b2c3" },
          { "identifier": "humidity", "action": "created", "id": "d4e5f6" }
        ]
      }
    ]
  },
  "serverTime": "2026-11-09 10:30:00"
}
```

| 字段 | 说明 |
| ---- | ---- |
| `total` | 请求中的模型数 |
| `success` / `failed` | 成功 / 失败的模型数 |
| `created` / `updated` | 成功的模型中，新建 / 更新的数量 |
| `propertiesCreated` / `propertiesUpdated` | 成功模型中实际新建 / 更新的属性数 |
| `models[]` | 逐条结果，顺序与请求一致 |
| `models[].code` / `name` | 请求中的标识与名称 |
| `models[].action` | `created` / `updated` / `failed` |
| `models[].id` | 模型的网关内部 ID（失败时省略） |
| `models[].errorCode` / `errorMessage` | 失败原因（仅失败时出现） |
| `models[].properties[]` | 属性逐条结果；失败模型至多给出一条失败属性明细 |

> **注意**：批量中单个模型/属性失败**不会**把顶层响应变成错误信封 —— 顶层仍是 `code=0`、
> `isSuccess=true`，调用方必须检查 `data.failed` 与 `models[].action/errorCode`。

**错误码**：逐条错误见 §5 中 `41001` / `41003` / `41007` / `41008` / `41010` / `41018` / `10001`；
请求体格式错误、`models` 为空或超过 100 条时，顶层返回 `PARAM_ERROR`。

### 4.14 物模型批量删除

按模型标识（`code`）批量删除物模型。**删除模型会连带删除其全部属性**；本接口只修改网关内配置，
不触达现场设备。

**请求**

```
POST /openApi/thingModel/batchDelete
X-Api-Key: <AppKey>
Content-Type: application/json
```

```json
{ "codes": ["th_sensor", "th_old"] }
```

| 字段 | 必填 | 说明 |
| ---- | ---- | ---- |
| `codes` | 是 | 模型标识数组，1~200 条；逐条 trim 后按 `code` 精确匹配 |

**语义说明**

- **删除保护**：模型已被设备绑定（`device.model_id`），或模型下仍有属性被点位绑定
  （`device_address.property_id`）时，该模型返回 `41005` 并保持原样。
- **逐条独立**：一个模型失败不影响其它模型；顶层响应始终是成功信封。
- **不存在**：模型不存在返回 `41002`（不视为成功）；外部系统若按「确保不存在」重试，
  可把 `41002` 当作已删除处理。
- **重复 code**：同一批次重复出现同一 `code` 时，第一条删除成功后，后续条目因不存在返回 `41002`。
- 请求体格式错误、`codes` 为空或超过 200 条时，顶层返回 `PARAM_ERROR`。

**响应**

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "requested": 2,
    "deleted": 1,
    "failed": 1,
    "results": [
      { "code": "th_sensor", "action": "deleted" },
      { "code": "th_old", "action": "failed", "errorCode": "41002", "errorMessage": "物模型不存在" }
    ]
  },
  "serverTime": "2026-11-09 11:00:00"
}
```

| 字段 | 说明 |
| ---- | ---- |
| `requested` / `deleted` / `failed` | 请求条数 / 实际删除数 / 失败数 |
| `results[].code` | 请求中的模型标识 |
| `results[].action` | `deleted` / `failed` |
| `results[].errorCode` / `errorMessage` | 失败原因（仅失败时出现） |

### 4.15 物模型属性批量删除

按（模型标识 `modelCode` + 属性标识符 `identifier`）批量删除物模型属性。**只删除指定的属性**，
不影响同模型的其它属性；本接口只修改网关内配置，不触达现场设备。

**请求**

```
POST /openApi/thingModelProperty/batchDelete
X-Api-Key: <AppKey>
Content-Type: application/json
```

```json
{
  "items": [
    { "modelCode": "th_sensor", "identifier": "temperature" },
    { "modelCode": "th_sensor", "identifier": "humidity" }
  ]
}
```

| 字段 | 必填 | 说明 |
| ---- | ---- | ---- |
| `items` | 是 | 1~200 条 |
| `items[].modelCode` | 是 | 所属模型的标识 `code` |
| `items[].identifier` | 是 | 属性标识符 |

**语义说明**

- **删除保护**：属性已被点位绑定（`device_address.property_id`）时返回 `41006` 并保持原样。
- **不存在**：模型不存在返回 `41002`，属性不存在返回 `41004`（均不视为成功）。
- **逐条独立**：一条失败不影响其它条目；顶层响应始终是成功信封。
- **重复条目**：同一批次重复删除同一属性时，第一条成功后，后续条目因不存在返回 `41004`。
- 请求体格式错误、`items` 为空或超过 200 条时，顶层返回 `PARAM_ERROR`。

**响应**

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "requested": 2,
    "deleted": 2,
    "failed": 0,
    "results": [
      { "modelCode": "th_sensor", "identifier": "temperature", "action": "deleted" },
      { "modelCode": "th_sensor", "identifier": "humidity", "action": "deleted" }
    ]
  },
  "serverTime": "2026-11-09 11:00:00"
}
```

| 字段 | 说明 |
| ---- | ---- |
| `requested` / `deleted` / `failed` | 请求条数 / 实际删除数 / 失败数 |
| `results[].modelCode` / `identifier` | 请求中的自然键 |
| `results[].action` | `deleted` / `failed` |
| `results[].errorCode` / `errorMessage` | 失败原因（仅失败时出现） |

### 4.16 配置同步（管理平台统一配置管理）

> 本节接口供管理平台把配置模板下发到网关。**只改网关配置，不触达现场设备**。
> 读接口返回的 `payload` 就是管理平台应保存的期望态；密钥字段脱敏为 `***`。
> 写入接口逐条返回结果，顶层信封恒为成功（`code=0`），调用方必须检查 `items[]`。

#### 4.16.1 能力协商

```
GET /openApi/config/capabilities
```

返回 `cfgSyncVersion`、`openApiVersion`、`gatewayVersion`、`hashVersion`、
`hashAlgorithm` 与各配置域的 `read/upsert/delete/update/reset/maxBatch`。
管理平台必须先调用本接口：`hashVersion` 不一致时禁止做漂移判断。

#### 4.16.2 只读接口

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| GET | `/openApi/thingModel/page` | 物模型 + 属性 + `contentHash` |
| GET | `/openApi/deviceConfig/page` | 设备 + 采集组 + 点位 + `contentHash`，页大小上限 20 |
| GET | `/openApi/pushChannel/page` | 推送通道，`config` 已脱敏 |
| GET | `/openApi/pushChannel/types` | 通道类型元数据 |
| GET | `/openApi/pushChannel/forms` | 通道动态表单 |
| GET | `/openApi/alarmWebhook/page` | 告警 Webhook，`secret` 已脱敏 |
| GET | `/openApi/alarmWebhook/types` | Webhook 类型元数据 |
| GET | `/openApi/alarmWebhook/forms` | Webhook 动态表单 |
| GET | `/openApi/systemConfig/list` | 运行开关当前值 |
| GET | `/openApi/config/protocols` | 协议与点位数据类型 |
| GET | `/openApi/collectorGroup/list` | 采集组列表（`deviceId` 可选），供推送通道 `groupIds` 订阅选择 |

分页接口使用 `page/size`，返回 `{page,size,total,records}`；每条记录为
`{targetKey,payload,contentHash}`。

#### 4.16.3 写入接口

| 方法 | 路径 | 自然键 | 说明 |
| ---- | ---- | ------ | ---- |
| POST | `/openApi/thingModel/batchUpsert` | `code` / `identifier` | 已有接口；可选 `replaceProperties=true` 删除未出现属性 |
| POST | `/openApi/thingModel/batchDelete` | `code` | 已有接口 |
| POST | `/openApi/pushChannel/batchUpsert` | `type/name` | `config` 为对象；`"***"` 保留现有密钥 |
| POST | `/openApi/pushChannel/batchDelete` | `type/name` | 逐条删除 |
| POST | `/openApi/alarmWebhook/batchUpsert` | `name` | `secret` 为 `"***"` 时保留现有值 |
| POST | `/openApi/alarmWebhook/batchDelete` | `name` | 逐条删除 |
| POST | `/openApi/systemConfig/batchUpdate` | `key` | 批量修改运行开关 |
| POST | `/openApi/systemConfig/batchReset` | `key` | 批量恢复默认 |
| POST | `/openApi/deviceConfig/batchUpsert` | `code` 或 `name` | 设备 + 采集组 + 点位；`mode=replace` 删除未出现点位/组 |
| POST | `/openApi/deviceConfig/batchDelete` | `code` 或 `name` | 逐条删除，保留触发规则/推送通道引用保护 |

单批上限：物模型/推送通道/告警 Webhook 100，运行开关 50，设备 20。
单台设备点位上限 500、采集组上限 100。

#### 4.16.4 contentHash 与密钥保留

- 算法：`sha256-canonical-json-v1`。对象键排序、数字规范化、HTML 不转义；
  密钥字段（`password/secret/token/apiKey/...`）只计存在性，不计值。
- 密钥占位符 `"***"`：写入时表示保留网关现有值（支持 `config`/`protocolJson`
  的嵌套路径与数组下标对齐）；读接口永不返回真实密钥。
- 因此「导入 → 再次下发」即使拿不到密钥，也不会把网关密钥覆盖成 `***`。
- 已知限制：只修改密钥值不会产生漂移（hash 不计值）。

#### 4.16.5 应用顺序

管理平台按 `运行时开关 → 推送通道 → 告警 Webhook → 物模型 → 设备/点位`
的顺序下发。设备/点位依赖物模型与协议，顺序反了会因子键不存在而失败。

#### 4.16.6 错误码

`42001-42009` 为配置同步专用错误码：不支持的配置类型、协议不存在、
物模型不存在/停用、模型变更缺点位、协议变更缺全部点位、采集组不存在、
hash 版本不支持、批量超限、设备配置不合法。逐条结果中的 `errorCode`
以网关实际返回为准。

#### 4.16.7 推送通道连通性测试

```
POST /openApi/pushChannel/testConnectivity
```

```json
{ "type": "mqtt", "name": "mes-out", "configJson": { "broker": "...", "port": 1883 } }
```

用未保存的通道配置真实连接一次下游（MQTT broker、HTTP 下游、时序库等），
成功后立即断开：不落库、不改网关配置。`configJson` 与 4.16.3
`pushChannel/batchUpsert` 的 `config` 同结构，但密钥字段必须是**真实值**，
`"***"` 无法用于鉴权。失败时返回网关的具体原因（口令错误、地址不可达、
端口拒绝等），供管理平台在保存通道前提示用户。`type` 可省略，旧客户端把
类型放在 `name` 里，服务端兼容回落。

#### 4.16.8 出站映射预览

```
POST /openApi/pushChannel/previewMapping
```

```json
{ "format": "mapping-json", "mapping": { "version": 1, "fields": { "value": { "source": "path", "value": "value" } } } }
```

用网关内固定的样例批次（一台启用设备的一条点位记录）试编码，返回
`{payload | payloads, count, error?}`。`format` 支持 `native-json` / `group-json` /
`mapping-json` / `script`，为空时按 `mapping-json` 处理。`native-json` / `group-json`
不需要 `mapping`（传了会被拒绝）；`mapping-json` 的 `mapping` 是字段映射对象，
`script` 时 `mapping` 为 `{script, timeoutMs, maxMessages}`。只编码，不发送到下游、
不落库；映射或编码错误放在 `data.error`，不视为接口失败。

### 4.17 协议插件二进制下发（管理平台按平台选包）

> ⚠️ 本节与前文的只读接口不同：`importPlugin` 会向网关写入**可执行文件**，
> 最终由网关以自身进程权限加载，等价于远程代码执行。只应部署在受信管理网络，
> `X-Api-Key` 必须按管理员凭据保管。网关侧另有 `plugin.enabled` 总开关，
> 关闭时上传直接拒绝（`90001`）。

#### 4.17.1 插件环境与上传限制

```
GET /openApi/plugin/info
```

返回：

| 字段 | 说明 |
| ---- | ---- |
| `os` / `arch` | 网关运行平台（`GOOS` / `GOARCH`），插件构建目标必须完全一致 |
| `glob` | 插件文件名匹配规则（默认 `iot-driver-*`），不匹配的文件不会被加载 |
| `fileExt` | 本平台要求的文件名后缀（Windows 为 `.exe`，其余为空串） |
| `enabled` | 插件总开关；为 `false` 时上传返回 `90001` |
| `maxFileSize` | 单文件字节上限 |
| `maxBatch` | 单次上传的文件数上限 |
| `scanIntervalSeconds` | 目录扫描间隔（秒），写入后需等下一轮扫描才加载 |

本接口**不返回插件目录**：本机路径对外部系统没有用途。

#### 4.17.2 已加载插件快照

```
GET /openApi/plugin/status
```

`data` 为数组，每项：

`name`、`protocols`、`scope`、`version`、`sha256`、`up`、`epoch`、`upgrades`、
`upgradedAt`、`previousSha256`、`lastUpgradeError`。

只包含**已加载**的插件，刚上传但尚未被扫描拉起的文件不在此列。
`lastUpgradeError` 非空表示磁盘上的新二进制没能上线（旧版本仍在运行）。

#### 4.17.3 上传安装

```
POST /openApi/plugin/importPlugin
Content-Type: multipart/form-data
```

- 文件字段名固定为 `files`，可重复出现（多文件）。
- 可选请求头 `X-Content-SHA256`：单个文件的 SHA-256（小写十六进制）。
  **仅适用于单文件上传**，多文件携带该头会被拒绝。它只证明传输完整性，
  不提供来源认证（来源认证需要签名）。
- 限制：单文件 ≤ `maxFileSize`，单批 ≤ `maxBatch`，请求体总量另有网关侧上限。

`data` 与 4.17.2 之外的导入结果同形：

| 字段 | 说明 |
| ---- | ---- |
| `total` / `success` / `failed` | 本批次统计 |
| `errors[]` | 逐文件失败明细 `{name, reason}` |
| `pending` | 本次写入、等待扫描加载的文件数 |
| `hint` | 生效时机与「同名覆盖 = 热升级」的说明 |
| `warnings[]` | 非致命提示，如内容未变而跳过写入 |

语义：

- **同名同内容**：不写盘，计为成功并在 `warnings` 中提示；
- **同名不同内容**：原子替换，下一次扫描按热升级加载，该插件下的设备会重连；
- 逐文件独立校验，允许部分成功；批次级错误（开关关闭、数量超限、重名、
  校验和不一致）整单拒绝。
- 上传**只落盘**，不等待加载完成。管理平台应在返回后轮询
  `/openApi/plugin/status`，直到目标 `sha256` 出现且 `up=true`。

#### 4.17.4 推荐调用顺序

1. `GET /openApi/plugin/info`：核对 `os/arch`、`enabled` 与文件名规则；
2. `POST /openApi/plugin/importPlugin`：一次一个文件，带 `X-Content-SHA256`；
3. 以 `scanIntervalSeconds` 为间隔轮询 `GET /openApi/plugin/status`；
4. 看到目标 `sha256` 且 `up=true` 视为成功；`lastUpgradeError` 非空即失败，
   用上一版重新下发回滚。

#### 4.17.5 错误码

`90001-90007` 为插件上传专用：功能未启用、未接收到文件、数量超限、批内重名、
插件目录不可用、安装失败（逐文件）、内容校验和不一致。

### 4.18 设备扫描（管理平台设备对象主数据）

> 本节只提供**扫描**能力，不提供“扫描后直接在网关建库”的接口。推荐的平台流程是：
> 扫描结果先落管理平台暂存库，审核后通过 **4.16.3 `/openApi/deviceConfig/batchUpsert`**
> 把设备与点位下发到目标网关。
>
> 扫描会主动向网关本机网段发起 TCP 连接（广播型协议还会发 UDP 广播）。受
> `deviceScan.enabled` 总开关控制，关闭后本节接口统一返回 `40021`。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| GET | `/openApi/deviceScan/capabilities` | 开关、可扫描协议、本机网段、单批上限 |
| POST | `/openApi/deviceScan/start` | 发起扫描，登记任务即返回 `jobId` |
| GET | `/openApi/deviceScan/status` | 查询进度与结果，支持 `withDevices=false` |
| POST | `/openApi/deviceScan/continue` | 续扫下一批目标 |
| POST | `/openApi/deviceScan/cancel` | 取消扫描 |
| GET | `/openApi/deviceScan/pointCapability` | 查询某个协议的点位扫描能力 |
| POST | `/openApi/deviceScan/discoverPoints` | 对已下发到该网关的设备（按 `deviceCode`）做点位扫描 |
| POST | `/openApi/deviceScan/discoverPointsFromScan` | 对扫描结果中的一台设备做点位扫描 |

#### 4.18.1 扫描能力

```
GET /openApi/deviceScan/capabilities
```

`data`：

```json
{
  "enabled": true,
  "protocols": [
    {
      "name": "Modbus.TCP",
      "protocolId": "…",
      "title": "Modbus TCP",
      "description": "…",
      "defaultPort": 502,
      "targetMode": "unicast",
      "scanFormJson": { }
    }
  ],
  "subnets": [
    {"iface": "eth0", "cidr": "192.168.1.0/24", "localIp": "192.168.1.10",
     "broadcast": "192.168.1.255", "hostCount": 254}
  ],
  "maxTargets": 1024
}
```

`scanFormJson` 是该协议扫描选项的 form-create schema，直接渲染成表单后作为
`start.options` 原样传回。

#### 4.18.2 发起 / 查询 / 续扫 / 取消

```
POST /openApi/deviceScan/start
```

```json
{
  "protocol": "Modbus.TCP",
  "subnets": ["192.168.1.0/24"],
  "port": 0,
  "options": {}
}
```

- `subnets` 只能从 `capabilities.subnets` 里选，留空表示全部本机网段；
- `port` 为 0 表示使用协议默认端口；
- 登记任务即返回，`data` 是任务快照（含 `jobId`、`state`、`requestedTargets` 等）。

```
GET /openApi/deviceScan/status?jobId=…&withDevices=false
```

- `withDevices=false` 时只返回进度与计数，`devices`/`errors` 为 `null`；
- 省略或 `true` 时返回完整快照，`devices` 为数组，元素含 `host/port/unitId/
  name/vendor/model/version/protocolJson/suggestedCode`；
- 轮询建议：先轻量取 `found`，发现数变化或任务结束时再补一次完整快照。

```
POST /openApi/deviceScan/continue  {"jobId": "…"}
POST /openApi/deviceScan/cancel    {"jobId": "…"}
```

`truncated=true` 表示本批只扫了前 `maxTargets` 个目标，调用方应继续调用
`continue`，直到 `truncated=false`。取消后已扫到的结果保留。

#### 4.18.3 点位扫描

```
GET /openApi/deviceScan/pointCapability?protocolName=Modbus.TCP
```

`data`：`{enabled, supported, protocol, spec?}`。`supported=false` 是正常答案，
不是错误。

```
POST /openApi/deviceScan/discoverPoints
```

两种定位方式，二选一：

**已下发（网关侧配置为准）**

```json
{
  "deviceCode": "管理平台下发的设备编码",
  "options": {}
}
```

- 按自然键 `deviceCode` 定位**已下发到该网关**的设备；
- 连接配置由服务端从网关自己的 `device` 行读取。

**未下发（平台主数据配置为准）**

```json
{
  "protocolName": "Modbus.TCP",
  "protocolJson": {"host": "192.168.1.10", "port": 502, "unitId": 1},
  "options": {}
}
```

- 网关上没有该设备行时使用这一形态，按调用方给的连接配置直接扫描；
- `protocolJson` 必须是 **JSON 对象**，非空；协议必须在网关上已加载且声明了点位扫描
  （否则 `40027`）；
- 这一形态用于管理平台「先建主数据 → 扫点位 → 一次性下发」的流程；调用方
  （平台服务端）持有 `X-Api-Key`，与 4.16.3 `deviceConfig/batchUpsert` 属同一
  信任域；
- 给了 `deviceCode` 时忽略 `protocolName` / `protocolJson`，避免两份配置来源打架。

共同约定：

- 同步返回，网关侧预算约 9 秒；`truncated` / `incomplete` / `warning`
  表示结果不完整，调用方应原样展示并允许采纳已读到的点位；
- 两个定位方式都没给时返回 `40026`；`deviceCode` 查不到设备时返回 `40002`。

```
POST /openApi/deviceScan/discoverPointsFromScan
```

```json
{
  "jobId": "扫描任务 id",
  "index": 0,
  "options": {}
}
```

- `index` 是 `status` 完整快照里 `devices` 数组的下标；
- 连接配置由服务端从扫描任务快照取，**不接收客户端传来的 `protocolJson`**；
- 同步返回，网关侧预算约 9 秒；`truncated` / `incomplete` / `warning`
  表示结果不完整，调用方应原样展示并允许采纳已读到的点位；
- 依赖扫描任务快照，默认任务 TTL 为 10 分钟（`deviceScan.jobTTLMinutes` 可调）。
  过期后需重新扫描设备。

#### 4.18.4 错误码

`40021` 扫描功能未启用、`40022` 已有扫描任务运行、`40023` 任务不存在或过期、
`40024` 协议不支持设备扫描、`40025` 没有可扫描目标、`40026` 扫描参数不合法、
`40027` 协议不支持点位扫描。

### 4.19 设备实时数据快照

> 只读。值来自采集引擎内存中的最近一次采集结果，不读时序库，也不触达现场设备。
> 供管理平台做「设备实时监控」，建议 1–3 秒轮询并按 `page/size` 分页。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| GET | `/openApi/realtime/snapshot` | 设备状态 + 当前页点位最新值 |

#### 4.19.1 请求参数

| 参数 | 必填 | 说明 |
| ---- | ---- | ---- |
| `page` | 是 | 页码，≥1 |
| `size` | 是 | 页大小，1–100 |
| `deviceId` | 二选一 | 网关内部设备 UUID |
| `code` | 二选一 | 设备编码（下发自然键）。与 `deviceId` 同时给出时以 `deviceId` 为准 |
| `name` | 否 | 点位地址或标签模糊查询 |
| `addressIds` | 否 | 英文逗号分隔的点位 ID。给出时精确返回这批点位并忽略分页 |

#### 4.19.2 响应

```json
{
  "deviceId": "01J…",
  "deviceName": "1号PLC",
  "protocolName": "Modbus.TCP",
  "online": true,
  "collecting": true,
  "collectorRunning": true,
  "lastSuccessTime": "2026-11-14 14:20:03",
  "serverTime": "2026-11-14 14:20:04",
  "page": 1,
  "size": 20,
  "total": 120,
  "records": [
    {
      "addressId": "01J…",
      "name": "%MW100",
      "label": "温度",
      "value": "23.5",
      "dataType": "uint16",
      "commonDataType": "Word",
      "rwPermission": "R",
      "propertyAccessMode": "R",
      "groupId": "01J…",
      "groupName": "快速组",
      "scanFrequency": 1000,
      "quality": 0,
      "collected": true,
      "stale": false,
      "updatedAt": "2026-11-14 14:20:03"
    }
  ]
}
```

- `online` / `collecting` / `collectorRunning` 组合区分「未接入」「在线」「离线」；
- 未采集到的点位仍占位返回（`collected=false`），保证轮询之间行序稳定；
- `stale=true` 表示距上次更新超过 3 个采集周期（按该点位生效周期计算，
  绑定采集组时取组周期）；
- `quality` 为采集质量码：`192` 表示正常；`0~3` 是坏点位的成因（`0` 未归因、
  `1` 地址无效、`2` 通信失败、`3` 解析失败）；`128` 表示不确定但值可用，
  其余未知码原样返回；
- 只写点位（`rwPermission=W`）与不可读属性不返回采集值。

### 4.20 控制能力查询

> 只读，不触达现场设备。真正的写值仍走 **4.8 `/openApi/control/write`**（开放接口中
> 唯一会改变现场设备状态的接口）。本接口用于管理平台在展示写值入口前判断
> 「这台设备现在能不能写、为什么不能写」。

```
GET /openApi/control/capability
```

| 参数 | 必填 | 说明 |
| ---- | ---- | ---- |
| `deviceId` | 二选一 | 网关内部设备 UUID |
| `code` | 二选一 | 设备编码（下发自然键）。与 `deviceId` 同时给出时以 `deviceId` 为准 |

`data`：

```json
{
  "deviceId": "01J…",
  "deviceName": "1号PLC",
  "protocolName": "ModBus.TCP",
  "enabled": true,
  "writable": true,
  "reason": ""
}
```

- `enabled`：网关运行开关 `control.enabled` 是否打开；
- `writable`：除总开关外，设备启用且协议插件声明了 `Writable`；
- `reason`：不可写时的原因码：`disabled`（总开关关闭）、`device_disabled`（设备停用）、
  `protocol_missing`（协议不存在）、`protocol_not_writable`（协议不支持写入）。

### 4.21 设备连接测试（管理平台新建设备对象）

> 只做连通性探测：真实连接一次现场设备后立即断开，**不写网关配置、不改设备状态**。
> 供管理平台在「新建设备对象」保存前校验连接配置；与管理端
> `POST /device/testDeviceConnection` 走同一条驱动路径。

```
POST /openApi/device/testConnection
```

```json
{
  "protocolName": "ModBus.TCP",
  "protocolJson": {"host": "192.168.1.10", "port": 502, "unitId": 1}
}
```

| 参数 | 必填 | 说明 |
| ---- | ---- | ---- |
| `protocolName` | 是 | 网关已加载的协议名 |
| `protocolJson` | 是 | 该协议的连接配置，必须是 JSON 对象；结构随协议而定 |

成功时 `data` 为 `null`。失败时返回 `40003`（设备连接测试失败），`msg` 里带
**驱动原始错误**（如地址不可达、串口被占用、超时），调用方应原样展示，便于定位配置问题。

- 该接口会占用设备的采集会话（与采集共用），串口等独占资源正在被采集时可能失败；
- 超时取决于协议驱动与设备可达性，建议调用方 HTTP 超时不低于 30 秒；
- 旧版网关没有该接口，会返回 404，调用方应提示升级网关。

### 4.22 推送通道运行状态（管理平台统一监控）

> 只读。返回推送引擎的**内存快照**：计数自引擎启动累计、重启清零，仅包含已启用
> 且加载成功的通道。不读时序库、不触达下游系统；热加载后的新配置可能延迟数秒才出现。

```
GET /openApi/pushChannel/status
```

无请求参数。`data` 为数组（无通道时为 `[]`），每项字段如下：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| `id` | string | 通道主键 |
| `name` | string | 通道名 |
| `type` | string | 通道类型（mqtt / http / kafka / tdengine-v3 / influxdb-v3 / opcua …） |
| `running` | bool | 引擎中的运行实例是否已启动 |
| `connected` | bool | 下游连接是否正常（语义随通道实现：MQTT 表示已连上 broker） |
| `broker` | string | 连接目标（MQTT broker 地址等） |
| `topic` | string | 消息类通道的发布主题 |
| `queueDepth` | uint | 待发送队列深度 |
| `spoolDepth` | uint | 断网本地缓存待补发批次数 |
| `publishCount` | uint | 下发次数（时序库=写入批次，OPC UA=地址空间更新批次） |
| `rowsCount` | uint | 成功写出的记录行数（OPC UA=更新点位数） |
| `droppedCount` | uint | 因背压或不可恢复错误丢弃的批次数 |
| `lastPublishTime` | string | 最近一次下发时间（空=尚未下发） |
| `lastSuccessTime` | string | 最近一次成功时间（空=尚未成功） |
| `error` | string | 最近一次错误信息（空=无错误） |
| `extra` | object | 通道类型特有观测项，键为稳定标识；无特有指标时为 `{}` |

- `running=true, connected=false` 通常表示下游不可达，网关会持续重连；
- 通道在网关被停用或配置无效时**不会出现在数组中**，调用方应将其显示为「未运行」；
- 旧版网关没有该接口，会返回 404，调用方应提示升级网关。

### 4.23 推送通道最近推送报文（管理平台通道监控）

> 只读。返回推送引擎的**内存环形缓冲**：每个通道最多保留最近 100 条推送记录，
> 载荷只保留 2 KiB 预览，记录随网关重启 / 热加载清空。不读时序库、不触达下游系统。
> 载荷可能包含采集数据；本接口与 4.22 一样只应开放给受信管理平台。

```
GET /openApi/pushChannel/recentMessages?channelId=<通道主键>&limit=<条数>
```

| 参数 | 类型 | 必填 | 说明 |
| ---- | ---- | ---- | ---- |
| `channelId` | string | 是 | 通道主键，取 4.22 `/openApi/pushChannel/status` 返回的 `id` |
| `limit` | int | 否 | 返回条数上限（1~100）；省略 = 返回全部缓冲记录 |

`data` 为对象：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| `active` | bool | 通道当前是否在推送引擎里；`false` 表示未启用或正在热加载 |
| `messages` | array | 最近推送记录（新→旧），无记录时为 `[]` |

`messages[]` 每项字段：

| 字段 | 类型 | 说明 |
| ---- | ---- | ---- |
| `seq` | uint | 单调递增序号，供前端做稳定列表 key |
| `time` | string | 下发结束时间（毫秒精度，如 `2026-11-27 10:00:00.123`） |
| `target` | string | 目标描述（MQTT 主题、HTTP URL、库名 / measurement 等） |
| `deviceCode` | string | 消息类通道的设备编码；时序库聚合写入可能为空 |
| `groupCode` | string | 采集组编码；未分组或非消息类为空 |
| `records` | int | 本次下发的记录数（时序库=写入行数，OPC UA=更新点位数） |
| `statusCode` | int | HTTP 状态码；无此概念的后端恒为 `0` |
| `durationMs` | int | 本次下发耗时（毫秒） |
| `size` | int | 原始载荷字节数（`payload` 只是预览） |
| `payload` | string | 载荷预览，最多 2 KiB；OPC UA 为点位=值预览 |
| `truncated` | bool | `payload` 是否被截断 |
| `error` | string | 失败原因（空=成功） |
| `fromDrain` | bool | 是否来自断网缓存补发 |

- 通道不在引擎里时返回 `active=false` 与 `messages=[]`，**不返回 404**，调用方应显示「未运行」；
- 旧版网关没有该接口，会返回 404，调用方应提示升级网关。

### 4.24 机器人任务编排

机器人任务分为两层：**任务定义**（可复用的配置，名称全局唯一、可编辑）与
**执行记录**（每次执行对定义参数做快照并跟踪状态）。网关只做上层编排，不计算轨迹。
两种执行模式二选一：

- **动作模式**（推荐）：`actionName` 非空。任务直接提交驱动声明的长任务接口
  （SDK `driver.Actioner`），由网关按 `goalId` 轮询状态。协议必须在插件里声明
  `Actions`（ROS 2 驱动即如此）。
- **点位模式**：`actionName` 为空。任务向下发点位写值，再**从状态点位读出执行状态**。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/openApi/robotTaskDef/create` | 创建任务定义 |
| POST | `/openApi/robotTaskDef/update` | 更新任务定义（整对象覆盖，`id` 必填） |
| POST | `/openApi/robotTaskDef/delete` | 删除任务定义（`{"id":"..."}`，历史执行记录保留） |
| GET | `/openApi/robotTaskDef/page` | 任务定义分页（`page`/`size` 必填，`taskName`/`targetDeviceId` 可选） |
| GET | `/openApi/robotTaskDef/get?id=` | 任务定义详情 |
| POST | `/openApi/robotTaskRun/execute` | 执行任务：按 `taskDefId` 或内联参数创建一条执行记录并异步下发（写接口） |
| POST | `/openApi/robotTaskRun/reExecute` | 按执行记录快照重新执行（`{"id":"<runId>"}`） |
| GET | `/openApi/robotTaskRun/page` | 执行记录分页（`page`/`size` 必填，`status`/`taskName`/`taskDefId`/`targetDeviceId`/`targetDeviceCode` 可选） |
| GET | `/openApi/robotTaskRun/get?id=` | 执行记录详情 |
| GET | `/openApi/robotTaskRun/events?runId=` | 状态迁移事件（可选 `limit`，默认 100，最大 500） |
| POST | `/openApi/robotTaskRun/cancel` | 取消执行（`{"id":"<runId>"}`） |

任务定义创建/更新请求（动作模式为例）：

```json
{
  "taskName": "1 号工位取料",
  "targetDeviceCode": "ROBOT_1",
  "sourceDeviceId": "CNC_001",
  "actionName": "/pick_place",
  "goal": {"target": {"x": 1.2, "y": 0.3, "z": 0.8}},
  "timeoutMs": 60000
}
```

`goal` 留空（或 `{}`）时使用驱动配置的目标模板。点位模式示例：

```json
{
  "taskName": "CNC 卸料",
  "targetDeviceCode": "ROBOT_1",
  "sourceDeviceId": "CNC_001",
  "statusAddressId": "addr-state",
  "cancelAddressId": "addr-cancel",
  "timeoutMs": 60000,
  "items": [{"deviceAddressId": "addr-cmd-x", "value": "1.5"}]
}
```

按定义执行（`POST /openApi/robotTaskRun/execute`）：

```json
{"taskDefId": "0190f0c6-..."}
```

也支持旧式一步创建并执行：请求体直接放上面的内联字段（`taskName` 必填），
此时**不创建任务定义**，只生成一条执行记录（`taskDefId` 为空，执行记录里的
`taskName` 只是标签、不要求唯一）。`taskDefId` 非空时忽略其余字段。

| 字段 | 说明 |
| ---- | ---- |
| `taskName` | 任务名称（≤64）。任务定义上**全局唯一**；内联执行时必填但不查重。执行记录保存触发时的名称快照 |
| `targetDeviceId` / `targetDeviceCode` | 二选一，目标机器人设备 |
| `sourceDeviceId` | 可选，触发任务的来源设备（如 CNC） |
| `actionName` | 动作模式必填。驱动配置里的动作名；必须是该动作名**完全一致**的字符串 |
| `goal` | 动作模式可选。goal 消息 JSON 对象；留空用驱动模板 |
| `statusAddressId` | 点位模式**必填**，目标设备上可读的状态点位。点位 ID 或目标设备上的点位名称均可（名称如 `action:/名称#_state`），保存时归一成点位 ID；动作模式可选（仅用于展示/双保险） |
| `items` | 点位模式 1–50 个下发点位，必须 `rw_permission` 含 `W`；`deviceAddressId` 同样支持点位 ID 或点位名称；动作模式必须为空 |
| `cancelAddressId` | 点位模式可选，取消点位（ID 或点位名称）；为空时执行中的任务不允许取消。动作模式不需要（取消走 `driver.Actioner`） |
| `timeoutMs` | 从下发成功起算的时限，0 表示默认 60000（允许 1000–86400000） |

**定义与执行记录的关系**：执行记录在触发时对定义参数（设备、动作/goal、点位、
超时、名称）做快照；之后编辑或删除定义都不影响历史记录。执行时按**当前**设备
状态/点位权限/协议能力重新校验，失败按对应错误码返回。`reExecute` 按记录里的
快照重放（定义已编辑或删除也能重放），同样按当前配置重新校验。

执行记录状态：`PENDING`（排队）→ `RUNNING`（已下发，等待终态）→
`SUCCEEDED` / `FAILED` / `TIMEOUT` / `CANCELLED`。

终态映射（两种模式一致）：`SUCCEEDED`→成功；`ABORTED`→失败；`CANCELED`→失败，
但如果取消请求是网关发出的，则映射为 `CANCELLED`；`TIMEOUT`→超时；
`ACCEPTED`/`EXECUTING`/`CANCELING`→继续等待。

取消是**请求而不是保证**：动作模式的 `robotTaskRun/cancel` 成功返回只表示取消请求
已送达驱动，执行仍保持 `RUNNING`、`lastState=CANCELING`，直到机器人给出终态。
机器人可能忽略取消并最终 `SUCCEEDED`，也可能回 `CANCELED`/`ABORTED`。任务超时后
仍可再次调用取消，按保存的 `goalId` 补发请求（任务状态保持 `TIMEOUT`）。

注意：

- **执行成功不等于机器人执行完成**，只看执行记录的 `status` 字段；动作模式与
  点位模式一样受 `control.enabled` 约束，动作模式还要求协议声明 `Actions`；
- 同一目标设备最多一条 `PENDING`/`RUNNING` 执行记录（跨所有定义与内联执行），
  重复执行返回 `43003`；
- 下发依赖采集引擎的活会话，设备离线时执行会以 `FAILED` 结束（错误信息来自控制服务）；
- **动作模式**下，`goalId` 由驱动返回并写入执行记录详情；网关每 2 秒查询一次状态，
  反馈与结果分别写入 `lastFeedbackJson` / `resultJson`。终态已到但驱动还在异步
  取结果时（`resultPending=true`），执行会继续等待结果再落终态。网关重启后，
  带 `goalId` 的动作执行会恢复轮询（不会自动重放）；插件进程也重启导致 goal
  丢失时，状态查询返回 `UNKNOWN`，最终由 `timeoutMs` 兜底；
- **点位模式**下，状态点记录必须带源端时间（驱动填 `ReadResult.TimestampMS`，如
  ROS 2 的 Action 状态点），网关据此丢弃"下发之前采集到的旧状态"，不会把上一个
  任务的结果当成本次结果；没有源端时间的状态点无法做这层保护。

### 4.25 流程编排（任务调度引擎）

流程定义（`flow_def`）把多个步骤编排成可复用的流程，执行时生成流程执行记录
（`flow_run`）并逐步推进。支持十三种步骤：

- `robot_task`：按 `taskDefId` 执行一次机器人任务定义（异步提交，按机器人任务
  执行记录跟踪到终态；失败/超时/被取消都按步骤失败处理）；可选 `config.goal`
  覆盖任务定义的 goal（JSON 对象，字符串值支持模板变量）；
- `write_point`：向一台设备的若干点位写值（经控制服务，受 `control.enabled`、
  协议 `Writable` 与点位写权限约束）；
- `delay`：等待 `durationMs` 毫秒；
- `wait_point`：等待点位满足 DNF 条件（`config.conditions.groups[].conditions[]`，
  `{addressId, op, values}`，组内 AND、组间 OR，比较语义同事件触发规则）。只统计
  步骤开始之后到达的采集记录，样本陈旧（超过 3 个采集周期）或质量不可用按不满足
  处理；满足后步骤完成，输出含 `matchedAtMs` 与样本快照；默认超时 5 分钟；
- `script`：在 goja 沙箱执行 `function run(ctx)`，`ctx` 提供 `run`（执行信息）、
  `params`（触发参数）、`steps`（已完成步骤输出）、`log(...)`；抛异常即步骤失败，
  返回对象作为步骤输出（非对象值放在 `result` 下）。默认超时 2 秒（同时作为脚本
  中断时限）；保存时做语法校验；
- `sub_flow`：调用另一个启用的流程定义（`config.flowId`，可选 `params` JSON 对象、
  `wait` 默认 `true`）。`wait=true` 时步骤保持 `RUNNING` 并按 `externalRef`（子流程
  执行 ID）轮询到终态：成功时输出 `flowRunId`、`context` 与子流程 `steps`（父流程模板
  可引用 `steps.<子步骤>.steps.<步骤ID>`），失败时透传子流程失败原因；`wait=false`
  只创建子流程并立即成功。子流程不能调用自身、不能形成循环调用（保存时校验）；
  取消/超时父流程会尽力取消子流程；重启后按 `externalRef` 恢复跟踪；
- `http`：发起一次 HTTP 请求（`method` 默认 GET，支持 GET/POST/PUT/PATCH/DELETE/HEAD；
  `url` 仅接受 http/https；可选 `headers`、`body`、`successStatus` 状态码数组）。
  默认 2xx 成功；非 2xx 或网络错误判步骤失败；响应体最多读取 64 KiB，输出
  `statusCode`、`body`，合法 JSON 时另含 `json`；默认超时 10 秒；
- `notify`：通过报警 Webhook 同步发送一条通知（`webhookId` 为空时发送到全部启用的
  报警 Webhook；`title` 作为通知目标名称、`content` 必填、`level` 默认 `warning`）。
  消息以「流程通知」标题复用报警 Webhook 的平台报文格式（钉钉/企微/飞书/自定义），
  失败按步骤失败处理（输出含 `sent`/`failed`/`webhookIds`）；默认超时 15 秒。
- `condition`（条件分支）：配置 `{"expr":"<模板表达式>"}`，表达式采用与参数模板相同
  的 Go `text/template` 语法（`params` / `steps` / `run`），渲染结果必须是布尔文本
  （`true`/`false`，也接受 `1`/`0`、`yes`/`no`、`on`/`off`），否则按步骤失败处理。
  为真走 `next`，为假走步骤级 `elseNext`（为空表示流程直接成功结束）；两条路径可
  汇合到同一步骤（顺序分支，无需 join，未走到的路径不产生步骤记录）。`elseNext`
  仅 `condition` 步骤可设置，仍须满足无环与全部步骤可达；步骤输出为
  `{"result": true|false}`。`condition` 不能出现在 `fork` 并行分支内（分支内需保持
  单一线性路径）。默认超时 2 秒；

- `fork` / `join`（并行分支）：`fork` 配置 `{"branches":["<分支起始步骤ID>",...],"join":"<join步骤ID>"}`，
  自身立即完成并清空主游标（`fork.next` 必须为空）；每条分支从起始步骤沿 `next`
  独立执行，必须到达 `join` 步骤，分支之间步骤不得重叠、不得嵌套 fork/join、不支持
  `onFailure`。`join` 配置 `{"forkId":"<fork步骤ID>","mode":"all|any"}`（`all` 默认）：
  `all` 全部分支到达 join 才继续，任一分支失败则 join 失败并取消其余运行中分支；
  `any` 任一分支到达即继续并取消其余分支，全部分支失败才判 join 失败。分支步骤输出
  照常并入流程上下文 `steps`；分支步骤记录带 `branchId`（`<forkId>#<序号>`）。
- `for_each`（批量迭代）：配置 `{"flowId":"<子流程ID>","items":<数组或数组模板>,"params":{...},"parallel":1,"continueOnError":false}`，
  对 `items` 中每项启动一次子流程执行（最多 20 项，并发度 1–8，默认 1）；子流程参数为
  `params`（按父流程参数渲染）附加 `item`/`index`/`total`。`items` 可写 JSON 数组
  （字符串内支持模板）或模板文本（如经 `json` 函数输出 JSON 数组）。步骤输出
  `total`/`succeeded`/`failed`/`results[]`（每项含 `index`/`flowRunId`/`status` 与
  成功子流程的 `steps`）。默认任一子流程失败则步骤失败；`continueOnError=true` 时
  继续其余迭代并只在输出汇总失败。进度状态保存在步骤 `externalRef`，网关重启后继续
  跟踪；取消/超时会尽力取消所有子流程。`for_each` 与 `sub_flow` 同样校验目标流程
  存在且启用、禁止自引用与循环调用。
- `action_goal`（原生机器人动作）：直接把一条 goal 提交给设备协议动作
  （`driver.Actioner`），无需预先创建任务定义，复用机器人任务执行记录跟踪到终态。
  配置 `{"deviceId":"<目标设备ID>","actionName":"<动作名>","goal":{...},"taskTimeoutMs":0,"statusAddressId":"","cancelAddressId":""}`；
  `goal` 可选（JSON 对象，字符串值支持模板），留空交给驱动目标模板。

部分步骤配置的字符串字段（`write_point` 的 `value`、`robot_task` 的 `goal`、
`sub_flow` 的 `params`、`http` 的 `url`/`headers`/`body`、`notify` 的
`title`/`content`/`level`、`condition` 的 `expr`）支持参数模板：采用 Go `text/template` 语法，可用变量
`params`（触发参数）、`steps`（已完成步骤输出，如 `steps.<步骤ID>.robotTaskRunId`）、
`run`（当前执行信息 `id`/`flowId`/`flowName`/`source`/`operator`），另提供 `json`
函数把值序列化为 JSON 字符串；缺失的键按错误处理（步骤失败）。保存定义时校验模板
语法，引用是否存在到执行时才判断。事件触发规则拉起流程时，流程参数自动附带
`conditions`（触发时刻各条件扁平列表，含 `addressId`/`addressName`/`value`/`op`/
`sampledAt` 等）与 `values`（点位 ID / 名称到样本值的映射），可直接在模板里引用。

步骤通过 `next` 显式串联（为空表示流程在该步骤成功后结束；`condition` 的假分支
由步骤级字段 `elseNext` 指定），`onFailure` 指定失败分支入口（失败分支结束后流程终态仍为 `FAILED`）。定义可声明流程级互斥资源
`resources`（字符串数组）与 `resourcePolicy`（`queue` 默认排队 / `reject` 立即失败）：
执行进入 `RUNNING` 前一次性占用全部资源名，结束或取消时释放；资源被占用时
`PENDING` 执行的 `message` 为 `等待资源: ...`。定义示例：

```json
{
  "name": "CNC 上下料流程",
  "definition": {
    "resources": ["robot-a"],
    "resourcePolicy": "queue",
    "steps": [
      {"id": "load", "type": "robot_task", "config": {"taskDefId": "<任务定义ID>"},
       "next": "done_wait", "onFailure": "fault", "timeoutMs": 180000},
      {"id": "done_wait", "type": "wait_point",
       "config": {"conditions": {"groups": [{"conditions": [
         {"addressId": "<加工完成位ID>", "op": "eq", "values": ["1"]}]}]}},
       "next": "allow", "timeoutMs": 600000},
      {"id": "allow", "type": "write_point",
       "config": {"deviceId": "<PLC设备ID>", "items": [{"deviceAddressId": "<继续位ID>", "value": "1"}]}},
      {"id": "fault", "type": "write_point",
       "config": {"deviceId": "<PLC设备ID>", "items": [{"deviceAddressId": "<故障位ID>", "value": "1"}]}}
    ]
  }
}
```

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/openApi/flowDef/create` | 创建流程定义（`name`/`description`/`status`/`definition`） |
| POST | `/openApi/flowDef/update` | 更新流程定义（整对象覆盖，`id` 必填；`version` +1） |
| POST | `/openApi/flowDef/delete` | 删除流程定义（`{"id":"..."}`，被触发规则、定时调度或报警触发引用时拒绝；历史执行保留） |
| GET | `/openApi/flowDef/page` | 流程定义分页（`page`/`size` 必填，`name`/`status` 可选） |
| GET | `/openApi/flowDef/get?id=` | 流程定义详情（含解析后的 `steps`、`resources`、`resourcePolicy` 与 `wait_point` 条件点位元信息 `conditionAddresses`） |
| POST | `/openApi/flowRun/execute` | 执行流程（`{"flowId":"...","params":{...}}`，写接口；停用流程拒绝） |
| GET | `/openApi/flowRun/page` | 流程执行分页（`page`/`size` 必填，`status`/`flowId`/`flowName` 可选） |
| GET | `/openApi/flowRun/get?id=` | 流程执行详情（含 `steps` 步骤执行记录与 `definitionSteps` 定义快照） |
| GET | `/openApi/flowRun/events?runId=` | 流程执行状态迁移事件（可选 `limit`，默认 100，最大 500） |
| POST | `/openApi/flowRun/cancel` | 取消执行（`{"id":"<runId>"}`；执行中的机器人任务会尽力取消） |

执行状态：`PENDING` / `RUNNING` / `SUCCEEDED` / `FAILED` / `CANCELLED`。
步骤执行记录 `status`：`RUNNING` / `SUCCEEDED` / `FAILED` / `CANCELLED`；异步步骤
的外部句柄记录在 `externalRef`（`robot_task` 为机器人任务执行记录 ID，`sub_flow`
为子流程执行记录 ID）。
网关重启后：`robot_task` / `sub_flow` 步骤按 `externalRef` 恢复跟踪、`wait_point`
步骤继续等待新样本，其余执行中的步骤判失败并进入失败分支；`PENDING` 执行继续被调度。

事件触发规则也可拉起流程：规则字段 `actionType` 取 `flow`，`flowId` 指向启用的
流程定义；条件上升沿创建一次流程执行（`source=trigger`）。流程被任何触发规则
引用时拒绝删除（`44008`）。

并行分支的内置限制：步骤 ID 流程内唯一（`flow_step_run(run_id, step_id)` 唯一），
分支数 ≤ 8；`fork` 与 `join` 必须成对出现且一对一；分支内步骤不支持 `onFailure`、
不能包含 `condition`；当前不支持分支内嵌套 fork/join。

### 4.26 流程定时调度（cron）

按 5 段 cron 表达式（分 时 日 月 周，网关本地时区）周期性拉起流程定义：到点以
`source=cron`、`operator=<调度名称>` 创建一次流程执行，并把 `scheduleId` /
`scheduleName` / `firedAt` 合并进流程参数（覆盖调度配置里的同名参数）。支持
`*`、列表、区间与步长（`*/5`、`a-b/n`），月份/星期可用英文缩写，星期日写作 `0`
或 `7`；日与周同时受限时按经典 cron 语义取「或」。网关停机期间错过的触发不补跑；
重启后从当前时刻计算下一次触发。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/openApi/flowSchedule/create` | 创建定时调度（`name`/`description`/`flowId`/`cronExpr`/`params`/`status`） |
| POST | `/openApi/flowSchedule/update` | 更新定时调度（整对象覆盖，`id` 必填；最近触发信息保留） |
| POST | `/openApi/flowSchedule/delete` | 删除定时调度（`{"id":"..."}`；历史流程执行保留） |
| GET | `/openApi/flowSchedule/page` | 定时调度分页（`page`/`size` 必填，`name`/`flowId`/`status` 可选） |
| GET | `/openApi/flowSchedule/get?id=` | 定时调度详情（含服务层现算的 `nextFireAtMs`） |

调度响应含最近触发观测字段：`lastFiredAtMs`（计划触发时刻）、`lastRunId`、
`lastError`。被定时调度引用的流程定义拒绝删除（`44009`）。

### 4.27 流程报警触发

报警事件（设备/推送通道断联、点位质量、点位阈值越限及恢复）产生时，按配置的
过滤条件拉起指定流程执行：引擎以 `source=alarm`、`operator=<触发名称>` 创建执行，
并把 `alarmId` / `alarmType` / `targetId` / `targetName` / `targetType` / `level` /
`content` / `status` / `firstOccurTime` / `lastOccurTime` / `clearTime` / `occurredAt`
以及 `alarmTriggerId` / `alarmTriggerName` 合并进流程参数（覆盖 `params` 里的同名键）。
`onStatus` 取 `active`（报警发生，默认）/ `cleared`（报警恢复）/ `any`；
`alarmTypes`（`offline`/`quality`/`threshold`/`recover`）、`targetTypes`
（`device`/`channel`/`point`/`point_threshold`）、`levels` 为空数组表示不限制对应维度。
引擎内部对报警事件只做非阻塞入队，不拖慢报警状态机；配置 CRUD 后立即热加载。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/openApi/flowAlarmTrigger/create` | 创建报警触发（`name`/`description`/`flowId`/`onStatus`/`alarmTypes`/`targetTypes`/`levels`/`params`/`status`） |
| POST | `/openApi/flowAlarmTrigger/update` | 更新报警触发（整对象覆盖，`id` 必填；最近触发信息保留） |
| POST | `/openApi/flowAlarmTrigger/delete` | 删除报警触发（`{"id":"..."}`；历史流程执行保留） |
| GET | `/openApi/flowAlarmTrigger/page` | 报警触发分页（`page`/`size` 必填，`name`/`flowId`/`status` 可选） |
| GET | `/openApi/flowAlarmTrigger/get?id=` | 报警触发详情 |

响应含最近触发观测字段：`lastFiredAtMs`、`lastRunId`、`lastError`。被报警触发
引用的流程定义拒绝删除（`44013`）。

## 5. 错误码总表

开放接口可能返回的错误码如下（完整列表见本节，其他内部错误码不会出现在开放接口中）：

| code | HTTP | 含义 | 处理建议 |
| ---- | ---- | ---- | -------- |
| `0` | 200 | 成功 | - |
| `70003` | 401 | 开放接口密钥为空 | 请求头未携带 `X-Api-Key`，检查请求构造 |
| `70004` | 401 | 开放接口密钥无效 | 密钥错误或已被删除，联系管理员确认 |
| `PARAM_ERROR` | 200 | 参数校验失败 | 按 msg 提示修正请求参数（msg 形如 `参数校验失败: size max`） |
| `40021` | 200 | 局域网扫描功能未启用 | 联系管理员确认 `deviceScan.enabled` |
| `40022` | 200 | 已有扫描任务在运行 | 等待当前任务结束或先取消 |
| `40023` | 200 | 扫描任务不存在或已过期 | 重新发起扫描；任务默认只保留 10 分钟 |
| `40024` | 200 | 协议不支持局域网扫描 | 换一个协议或安装带扫描能力的插件 |
| `40025` | 200 | 没有可扫描的目标 | 检查所选网段与端口 |
| `40026` | 200 | 扫描参数不合法 | 按 msg 修正协议、网段、端口或选项 |
| `40027` | 200 | 协议不支持点位扫描 | 该协议插件未声明点位扫描能力 |
| `40031` | 200 | 控制下发功能未启用 | 请联系管理员确认 `control.enabled` |
| `40032` | 200 | 该协议不支持控制下发 | 该协议插件未声明 `Writable`，只能读 |
| `40033` | 200 | 该点位没有写权限 | 点位 `rw_permission` 需为 `W` 或 `RW` |
| `40034` | 200 | 点位不存在或不属于该设备 | 核对 `deviceAddressId` 与 `deviceId` |
| `40035` | 200 | 设备不在采集或链路离线 | 等设备恢复在线后重试 |
| `40036` | 200 | 控制下发参数不合法 | 按 msg 修正，如点位重复、超过 50 个、时间格式错误 |
| `40037` | 200 | 控制下发失败（链路错误，状态未知） | 先回读/现场确认，再决定是否换 `requestId` 重试 |
| `40038` | 200 | 控制下发过于频繁 | 按设备级/点位级限流退避后重试 |
| `40039` | 200 | 该点位绑定的物模型属性为只读 | 点位绑定的属性 `access_mode` 需为 `W` 或 `RW`；改属性模式或解绑后重试 |
| `40040` | 200 | 该协议不支持机器人动作 | 协议插件未声明 `Actions`；改用点位模式或更换插件 |
| `43001` | 200 | 机器人任务不存在 | 核对任务 ID |
| `43002` | 200 | 任务目标设备不存在或未启用 | 核对 `targetDeviceId` / `targetDeviceCode` 与设备状态 |
| `43003` | 200 | 目标设备已有未完成的任务 | 等当前任务结束或先取消 |
| `43004` | 200 | 任务引用的状态/下发点位不合法 | 状态点位需可读、下发点位需可写且属于目标设备 |
| `43005` | 200 | 机器人任务参数不合法 | 按 msg 修正类型、超时或点位引用 |
| `43006` | 200 | 该任务未配置取消点位 | 执行中的任务无法取消；等其结束或在设备侧处理 |
| `43007` | 200 | 任务不存在或已结束 | 只有 `PENDING`/`RUNNING` 任务可以取消 |
| `43008` | 200 | 目标设备协议不支持机器人动作 | 协议插件未声明 `Actions`；改用点位模式或更换插件 |
| `43009` | 200 | 任务名称已存在 | 任务定义名称全局唯一，换一个名称 |
| `43010` | 200 | 任务定义不存在 | `taskDefId` 不存在或已被删除 |
| `43011` | 200 | 任务定义已被流程引用 | 先从流程定义中移除对该任务定义的引用 |
| `44001` | 200 | 流程定义不存在 | `flowId` 不存在或已被删除 |
| `44002` | 200 | 流程名称已存在 | 流程名称全局唯一，换一个名称 |
| `44003` | 200 | 流程未启用 | 流程 `status=0`，启用后再执行 |
| `44004` | 200 | 流程参数或定义不合法 | 按 msg 修正定义结构（步骤类型、循环引用等）或参数 |
| `44005` | 200 | 流程步骤配置不合法 | 核对步骤引用的设备、点位写权限或机器人任务定义 |
| `44006` | 200 | 流程执行记录不存在 | 核对执行 ID |
| `44007` | 200 | 流程执行不存在或已结束 | 只有 `PENDING`/`RUNNING` 的流程执行可以取消 |
| `44008` | 200 | 流程已被事件触发规则引用 | 先修改或删除引用该流程的触发规则 |
| `44009` | 200 | 流程已被定时调度引用 | 先修改或删除引用该流程的定时调度 |
| `44010` | 200 | 定时调度不存在 | 核对调度 ID |
| `44011` | 200 | 定时调度名称已存在 | 调度名称全局唯一，换一个名称 |
| `44012` | 200 | 定时调度参数不合法 | 按 msg 修正 cron 表达式、目标流程或参数 |
| `44013` | 200 | 流程已被报警触发引用 | 先修改或删除引用该流程的报警触发 |
| `44014` | 200 | 报警触发配置不存在 | 核对触发 ID |
| `44015` | 200 | 报警触发配置名称已存在 | 触发名称全局唯一，换一个名称 |
| `44016` | 200 | 报警触发配置不合法 | 按 msg 修正触发时机、过滤维度或参数 |
| `44017` | 200 | 流程已被其他流程的子流程步骤引用 | 先从引用它的流程（`sub_flow` / `for_each`）中移除，再删除 |
| `44018` | 200 | 流程定义已被其他人修改 | 重新拉取流程定义后重试（乐观锁版本冲突） |
| `10001` | 200 | 物模型/属性条目参数校验失败（逐条） | 按 `models[].errorMessage` 修正名称、枚举值、长度或数量上限 |
| `41001` | 200 | 物模型名称已存在，或批次内 `code` 重复（逐条） | 模型名称全局唯一；换一个名称，或修正批次内重复的 `code` |
| `41003` | 200 | 批次内属性标识符重复（逐条） | 同一批次内同一模型的 `identifier` 只能出现一次 |
| `41002` | 200 | 物模型不存在（逐条） | 模型可能已被删除；按「已删除」处理或核对 `code` |
| `41004` | 200 | 物模型属性不存在（逐条） | 属性可能已被删除；核对 `modelCode` 与 `identifier` |
| `41005` | 200 | 物模型已被设备绑定或其属性已被点位绑定，不能删除（逐条） | 先解绑设备/点位，或保留该模型 |
| `41006` | 200 | 属性已被点位绑定，不能删除（逐条） | 先解除点位绑定再删除 |
| `41007` | 200 | 物模型标识不合法（逐条） | 字母开头，仅字母数字下划线短横线，≤64 |
| `41008` | 200 | 属性标识符不合法（逐条） | 字母开头，仅字母数字下划线，≤64 |
| `41010` | 200 | 物模型分类格式不合法（逐条） | 空串，或小写字母开头、仅含小写字母/数字/`_`/`-`、≤32 位的 code（内置 `sensor/meter/actuator/robot/plc/other` 同样合法） |
| `41018` | 200 | 属性已被点位绑定，不能修改读写模式（逐条） | 先在管理端解除点位绑定，再修改 `accessMode`（`kind` 仅作说明，不受限） |
| `90001` | 200 | 插件功能未启用 | 联系管理员开启 `plugin.enabled` |
| `90002` | 200 | 未接收到插件文件 | 检查 multipart 字段名是否为 `files` |
| `90003` | 200 | 单次上传的插件文件数量超限 | 按 `maxBatch` 分批上传 |
| `90004` | 200 | 同一批次中存在重名文件 | 同名文件后者会覆盖前者，请去重后重传 |
| `90005` | 200 | 插件目录不可用 | 检查网关插件目录权限与磁盘 |
| `90006` | 200 | 插件安装失败（逐文件） | 按 `errors[].reason` 修正文件或平台不匹配问题 |
| `90007` | 200 | 插件内容校验和不一致 | 重新计算并核对 `X-Content-SHA256`，重新上传 |
| `-1` | 200 | 系统错误 | 稍后重试，持续出现请联系管理员并查看网关日志 |

## 6. FAQ

**Q: 请求返回 401 但我的密钥是正确的？**
排查顺序：① 确认请求头名称为 `X-Api-Key`（HTTP 头名称大小写不敏感，写 `x-api-key` 也可以，但该头必须存在）；② 确认密钥值与下发的一致——**密钥值本身严格区分大小写**，注意复制时不要混入多余空格；③ 确认密钥未被管理员删除或重建。若仍失败，联系管理员。

**Q: 需要实时读取某个点位的当前值怎么办？**
**实时数据**可通过 **4.19 `/openApi/realtime/snapshot`** 读取采集引擎内存快照（设备状态 + 逐点最新值，分页），需要持续数据流时再通过网关的推送通道（如 MQTT）订阅获取。

**Q: 修改了点位配置多久生效？**
管理端修改设备/点位配置后，网关会在约 10 秒内热加载生效，随后查询结果即为最新配置。
