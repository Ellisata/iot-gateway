# IoT Gateway Public API Documentation

> This document is intended for **third-party system developers**, describing how to query device data, synchronize configuration and dispatch controls / tasks / flows via the gateway public API (`/openApi/*`).
> Except for **4.8 Control Write**, **4.13~4.15 thing-model configuration writes/deletes**, **4.16.3 configuration writes**, **4.17 plugin binary delivery**, **4.18 device scan**, **4.21 Device Connection Test** and **4.24~4.27 robot tasks / flow orchestration / flow schedules / alarm triggers** (which include write endpoints), all endpoints are read-only queries.
> 4.8 changes the physical device state; make sure you have operational authorization before calling it. 4.24 / 4.25 send actions to robots or write points (subject to `control.enabled` and related gates), and 4.26 / 4.27 can start flow runs on a schedule or on alarms, which likewise changes the physical device state.
> 4.13~4.15 and 4.16.3 only modify configuration inside the gateway and never touch field devices; 4.17 writes and loads executable files into the gateway, equivalent to remote code execution.
> 4.18 actively probes the local subnets over TCP/UDP, while 4.21 opens a real connection to a field device and closes it immediately without changing any configuration or device state; both should only be deployed on a trusted management network.

## Version History

| Version | Date | Changes | Breaking Changes |
| ------- | ---- | ------- | ---------------- |
| v1.0 | 2026-08-27 | Initial release: paginated device query, paginated device address query | - |
| v1.1 | 2026-09-07 | Added: batch device name query (4.2), batch address label query (4.3); subsequent section numbers shifted accordingly | - |
| v1.2 | 2026-10-09 | Added: full sync of devices and points (4.5, **cursor paging**, returns a batch of devices each with all of its points); point objects gain `createdAt`/`updatedAt` (applies to both 4.4 and 4.5); §3.3 notes cursor paging | - |
| v1.3 | 2026-10-09 | Added: device reliability statistics (4.6), point abnormality top-N (4.7) — alarm-based availability and abnormality rankings, for cross-gateway aggregation | - |
| v1.4 | 2026-10-10 | 4.6 unit change: `availability` goes from a 0~1 fraction to a **percentage (0~100)** rounded to two decimals; `downSeconds` / `mttrSeconds` are now rounded to whole seconds | ⚠️ Yes (the `availability` unit changed — callers integrated against the 0~1 form must parse a percentage instead) |
| v1.5 | 2026-10-31 | Added 4.8 Control Write (write PLC points). **The only public endpoint that changes the physical device state**; gated by `control.enabled`, protocol `Writable`, and point `W` permission | - |
| v1.6 | 2026-11-02 | 4.8 write permission tightened: for points bound to a thing-model property, the property's `access_mode` must also include `W` (new error code `40039`). Writing to an `RW` point bound to an `R` property is no longer allowed | ⚠️ Yes (previously writable "RW point + R property" now returns `40039`) |
| v1.7 | 2026-11-06 | Added: alarm history paging (4.9), current active alarms (4.10), threshold record paging (4.11) — detail-level queries that complement the aggregate reports in 4.6 / 4.7 | - |
| v1.8 | 2026-11-06 | Added: batch sync of subscribed devices and points (4.12, cursor paging, same shape as 4.5; the data source is the device/point metadata index maintained from subscription messages) | - |
| v1.9 | 2026-11-09 | Added: thing model and property batch upsert (4.13, create-or-update by the `code` / `identifier` natural keys, partial success across models) | - |
| v1.10 | 2026-11-09 | Added: thing-model batch delete (4.14) and thing-model property batch delete (4.15), deleting per natural key and returning per-item results | - |
| v1.11 | 2026-11-11 | Added: configuration sync (4.16) — capability negotiation, read APIs for five domains, and batch writes for push channels / alarm webhooks / runtime switches / device points. Read APIs return masked desired state plus `contentHash` for template deployment and drift detection | - |
| v1.12 | 2026-11-12 | Added: protocol plugin binary delivery (4.17) — plugin environment / upload limits, loaded-plugin snapshot, multipart upload with optional `X-Content-SHA256` integrity check, for the management platform to select a package by `os/arch` | - |
| v1.13 | 2026-11-13 | Added: device scan (4.18) — LAN device scan, task progress / continue / cancel, and point scan. Scanning only; no "create directly after scan" — devices and points are still delivered via 4.16.3 `deviceConfig/batchUpsert` | - |
| v1.14 | 2026-11-14 | Added: device realtime snapshot (4.19) — device online / collecting / collector-engine status plus each point's latest value, quality code and staleness, for the management platform's realtime monitoring. Read-only; values come from the collector engine's in-memory snapshot | - |
| v1.15 | 2026-11-14 | Added: control capability query (4.20) — `control.enabled`, protocol writability and the reason when not writable, by device code, for the management platform to decide whether to show a write entry. Writes still go through 4.8 | - |
| v1.16 | 2026-11-14 | Added: device connection test (4.21) — connect once to a field device using an unsaved protocol + connection config, for the management platform to validate before creating a device object. Probe only; no configuration or device-state changes | - |
| v1.17 | 2026-11-15 | Added: push channel connectivity test (4.16.7) — connect once downstream using an unsaved channel config, for the management platform to validate before saving a push channel. Probe only; nothing is persisted and gateway configuration is unchanged | - |
| v1.18 | 2026-11-15 | Added: collector group list (4.16.2) — collector group IDs/codes/names across devices, for the management platform's push channel "collector group subscription" selector (`config.groupIds` are gateway-local keys) | - |
| v1.19 | 2026-11-15 | Added: outbound mapping preview (4.16.8) — encode `mapping-json` / `script` against a fixed sample batch, for the management platform's visual mapping editor. Encoding only; nothing is sent or persisted | - |
| v1.20 | 2026-11-16 | Added: push channel runtime status (4.22) — in-memory snapshot of the push engine with connection state, queue/spool depth, publish/write counters, last success and last error, for the management platform to aggregate per gateway. Read-only, does not touch downstreams; counters reset on restart | - |
| v1.21 | 2026-11-21 | Point objects gain the bound thing-model property (`propertyId`/`propertyIdentifier`/`propertyName`/`propertyModelId`/`propertyModelName`, effective in both 4.4 and 4.5); all empty strings when no property is bound | - |
| v1.22 | 2026-11-21 | 4.3 batch address labels gains the same five thing-model property fields, so all three read-only point endpoints use the same field set | - |
| v1.23 | 2026-11-25 | A thing-model property's `kind` is now optional and descriptive only: it no longer participates in point binding validation and can be changed after binding; once bound to a point only `accessMode` remains locked (`41018`) | - |
| v1.24 | 2026-11-27 | Added: push channel recent messages (4.23) — in-memory ring buffer of the push engine, latest 100 records per channel with a 2 KiB payload preview, for the management platform's channel monitor. Read-only, does not touch downstreams; cleared on restart / hot reload | - |
| v1.25 | 2026-12-17 | Added: robot task orchestration (4.24) — separate task definitions and execution records, action mode (`driver.Actioner`) and point mode, execute / re-execute / cancel / events; new error codes `40040`, `43001`–`43011` | - |
| v1.26 | 2026-12-18 | Added: flow orchestration (4.25), flow schedules (4.26), flow alarm triggers (4.27) — 13 step types, parallel branches / batch iteration / condition branching and DAG canvas; new error codes `44001`–`44018` | - |

## Compatibility Commitment

- The **names, types and semantics of published fields will never change or be removed**;
- Only incremental extensions: new fields, new optional request parameters, new error codes;
- New fields do not affect existing integrations (integrators should ignore unknown fields rather than fail);
- Published error codes are append-only.

## 1. Getting Started

### 1.1 Obtaining an Access Key

Please contact the gateway administrator. After the administrator creates a key on the **Open API Keys** page of the admin console, the **AppKey** will be provided to the integrator.

### 1.2 Security Notes

- ⚠️ The key is transmitted **in plain text** via the `X-Api-Key` HTTP header; these endpoints are for **intranet/dedicated-line environments only** — do not expose them over the public internet;
- Keep the key safe; do not commit it to code repositories or embed it in frontend code;
- If the key is compromised, notify the administrator to regenerate it immediately.

## 2. Authentication

All public API endpoints require the key in the request header:

```
X-Api-Key: <AppKey assigned by the administrator>
```

| Scenario | Result |
| -------- | ------ |
| `X-Api-Key` header missing | HTTP **401**, `code=70003` (key is empty) |
| Invalid/non-existent key | HTTP **401**, `code=70004` (invalid key) |

> Note: For security reasons, "key does not exist" and "key is wrong" both return 70004 without distinction.
> This is **intentional** to prevent attackers from probing valid keys — do not attempt repeated guessing.

## 3. Common Conventions

### 3.1 Base URL

```
http://<gateway-IP>:9082
```

> The port depends on the actual deployment configuration; default `9082`.

### 3.2 Unified Response Envelope

The HTTP status code of all business responses is `200`; determine the result from the response body:

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": { ... },
  "serverTime": "2026-08-27 10:30:00"
}
```

| Field | Type | Description |
| ----- | ---- | ----------- |
| code | string | Business code, `"0"` means success |
| msg | string | Description (follows the gateway language configuration, usually Chinese) |
| isSuccess | boolean | Whether the call succeeded, **recommended as the primary check** |
| data | object | Business data, `null` on failure |
| serverTime | string | Server time, format `yyyy-MM-dd HH:mm:ss` |

> ⚠️ Important: On business failure (e.g. parameter error, resource not found) the HTTP status code is still `200`,
> **the only exception being authentication failure which returns `401`**. Do not judge the business result by HTTP status code alone.

### 3.3 Pagination

Paginated endpoints follow a unified request/response structure:

- Request parameters: `page` (page number, starting from 1, required), `size` (page size, 1~100, required);
- Response `data` structure:

```json
{
  "page": 1,
  "size": 20,
  "total": 135,
  "records": [ ... ]
}
```

> **Exception: 4.5 / 4.12 (batch sync) use a "cursor" instead of `page`/`size`.** Their response is
> `{size, hasMore, nextAfter, records}` and carries no `total`. During a long full traversal,
> `OFFSET` paging shifts the unread window whenever rows are inserted or deleted, causing missed
> or duplicated rows; a cursor resumes from an ordered key and is unaffected. See 4.5 / 4.12.

### 3.4 Time Format

All time fields use the `yyyy-MM-dd HH:mm:ss` format (server local time).
Note that an empty string `""` for the device's `lastSuccessTime` means **no successful collection record yet**.

### 3.5 Idempotency and Call Frequency

- Except for 4.8 and 4.13~4.15, all public API endpoints are idempotent read-only queries;
- 4.8 uses `requestId` for idempotency: repeating the same value returns the first result without writing the PLC again;
- 4.13 upserts by natural keys — `code` for models and `identifier` for properties. Repeating the same payload
  never creates duplicate rows; the second call just updates the existing rows to the submitted values;
- 4.14 / 4.15 return `41002` / `41004` when deleting a model or property that no longer exists — this is **not**
  treated as success. Integrations that retry "ensure absent" may treat those codes as already deleted;
- Control writes are rate-limited per device and per point; exceeding the limit returns `40038`, so back off and retry;
- Choose `size` as needed and paginate sequentially for full traversal; avoid high-frequency polling — for most scenarios polling every 5~30 seconds is sufficient.

## 4. API Reference

### 4.1 Paginated Device Query

Lists devices connected to the gateway along with their online status.

```
GET /openApi/device/page
```

**Request Parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| page | int | Yes | Page number, ≥1 |
| size | int | Yes | Page size, 1~100 |
| name | string | No | Device name, fuzzy match |

**Response Fields (elements in records)**

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Device ID (used when querying addresses) |
| name | string | Device name |
| protocolName | string | Protocol name (e.g. `ModBus.TCP`, `Siemens.S7`; identical to the protocol name shown on the gateway's Protocol Management page) |
| description | string | Device description |
| status | int | Config status: `1`=enabled, `0`=disabled |
| online | boolean | Whether currently online (determined by the collection engine; a device is considered offline after prolonged unsuccessful collection) |
| lastSuccessTime | string | Last successful collection time; `""` means no successful record yet |
| createdAt | string | Creation time |
| updatedAt | string | Update time |

> Note: Public API responses do not include sensitive fields such as PLC connection configuration (protocolJson, internal IDs, etc.); this trimming is intentional.

**Example**

```bash
curl -H "X-Api-Key: your-app-key" \
     "http://192.168.1.100:9082/openApi/device/page?page=1&size=20&name=PLC1"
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
        "name": "PLC-01",
        "protocolName": "ModBus.TCP",
        "description": "Workshop A Line 1 PLC",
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

### 4.2 Batch Device Name Query

Batch query device names by a list of device IDs. Suitable for external systems that already hold device IDs and need to display names (e.g. reports, dashboards) — one request completes the ID → name batch mapping without paging through 4.1 repeatedly.

```
POST /openApi/device/names
Content-Type: application/json
```

**Request Parameters (JSON Body)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| ids | string[] | Yes | Device ID list, at least 1 (e.g. `["id1","id2"]`) |

**Response Fields (data is an array)**

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Device ID |
| name | string | Device name |

> Notes:
> - The return order matches the order of the given `ids`;
> - **IDs not present in the database are omitted from the result** (no error, no placeholder) — callers must detect missing entries themselves;
> - Keep each request to no more than 100 IDs; split longer lists into batches.

**Example**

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
    { "id": "a1b2c3d4e5f6", "name": "PLC-01" },
    { "id": "f6e5d4c3b2a1", "name": "PLC-02" }
  ],
  "serverTime": "2026-09-07 10:30:00"
}
```

### 4.3 Batch Address Label Query

Batch query address labels by a device ID array plus an address ID array. Suitable for external systems that already hold device IDs and address IDs and need to display human-readable address descriptions (e.g. reports, dashboards) — one request completes the addressID → label batch mapping without paging through 4.1 / 4.4 per device.

```
POST /openApi/deviceAddress/labels
Content-Type: application/json
```

**Request Parameters (JSON Body)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| deviceIds | string[] | Yes | Device ID list, at least 1 |
| addressIds | string[] | Yes | Address ID list, at least 1 |

> `deviceIds` is used for ownership validation: addresses not belonging to these devices are treated as non-existent.

**Response Fields (data is an array)**

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Address ID |
| deviceId | string | Owning device ID |
| deviceName | string | Owning device name; empty string `""` if the device has been deleted |
| label | string | Address label (human-readable description of the address name, e.g. "temperature", "current") |
| propertyId | string | ID of the bound thing-model property; **empty string when unbound** |
| propertyIdentifier | string | Property identifier (e.g. `temperature`); empty string when unbound |
| propertyName | string | Property display name; empty string when unbound |
| propertyModelId | string | ID of the thing model that owns the property; empty string when unbound |
| propertyModelName | string | Name of the thing model that owns the property; empty string when unbound |

> Notes:
> - The return order matches the order of the given `addressIds`;
> - **Address IDs not present in the database (or not belonging to the given devices) are omitted from the result** (no error, no placeholder) — callers must detect missing entries themselves;
> - Keep `deviceIds` and `addressIds` to no more than 100 each per request; split longer lists into batches.

**Example**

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
      "id": "f6e5d4c3b2a1", "deviceId": "a1b2c3d4e5f6", "deviceName": "PLC-01", "label": "Furnace temperature",
      "propertyId": "9b1c2d3e4f5a", "propertyIdentifier": "temperature", "propertyName": "Furnace temperature",
      "propertyModelId": "7a8b9c0d1e2f", "propertyModelName": "Temp & humidity sensor"
    },
    {
      "id": "0e9d8c7b6a5f", "deviceId": "a1b2c3d4e5f6", "deviceName": "PLC-01", "label": "Spindle current",
      "propertyId": "", "propertyIdentifier": "", "propertyName": "",
      "propertyModelId": "", "propertyModelName": ""
    }
  ],
  "serverTime": "2026-09-07 10:35:00"
}
```

### 4.4 Paginated Device Address Query (Point Definitions)

Lists the address (point) definitions of a device. Use the `id` returned by 4.1 as `deviceId`.

```
GET /openApi/deviceAddress/page
```

**Request Parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| page | int | Yes | Page number, ≥1 |
| size | int | Yes | Page size, 1~100 |
| deviceId | string | Yes | Owning device ID (the `id` returned by 4.1) |
| name | string | No | Address name, fuzzy match |

**Response Fields (elements in records)**

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Address ID |
| deviceId | string | Owning device ID |
| name | string | Address name |
| label | string | Human-readable description of the name (e.g. "temperature", "current") |
| propertyId | string | ID of the bound thing-model property; **empty string when unbound** |
| propertyIdentifier | string | Property identifier (e.g. `temperature`); empty string when unbound |
| propertyName | string | Property display name; empty string when unbound |
| propertyModelId | string | ID of the thing model that owns the property; empty string when unbound |
| propertyModelName | string | Name of the thing model that owns the property (e.g. "Temp & humidity sensor"); empty string when unbound. Property identifiers are unique only within a model — use this to disambiguate same-named properties across models |
| commonDataType | string | Common data type name (as displayed in the admin console) |
| dataType | string | Protocol-internal data type name (e.g. `modbus.bool`, `s7.int16`), used by the driver for decoding |
| rwPermission | string | Read/write permission: `R`=read-only, `W`=write-only, `RW`=read-write |
| scanFrequency | int | Collection scan frequency, in milliseconds |
| description | string | Address description |
| status | int | Config status: `1`=enabled, `0`=disabled |
| createdAt | string | Creation time |
| updatedAt | string | Last modification time (changes whenever the configuration is edited) |

**Example**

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
        "label": "Furnace temperature",
        "propertyId": "9b1c2d3e4f5a",
        "propertyIdentifier": "temperature",
        "propertyName": "Furnace temperature",
        "propertyModelId": "7a8b9c0d1e2f",
        "propertyModelName": "Temp & humidity sensor",
        "commonDataType": "float32",
        "dataType": "modbus.float32",
        "rwPermission": "R",
        "scanFrequency": 1000,
        "description": "Line 1 furnace temperature",
        "status": 1,
        "createdAt": "2026-08-01 09:10:00",
        "updatedAt": "2026-08-20 14:12:33"
      }
    ]
  },
  "serverTime": "2026-08-27 10:30:05"
}
```

### 4.5 Batch Sync of Devices and Points

Fetches **all devices together with their point definitions** in one traversal, for full data
synchronisation into an external system. Each page returns a batch of devices with their points
**nested inside**, so a device is never dropped just because it currently has no points.

```
GET /openApi/device/sync
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| after | string | no | **Cursor**: the `nextAfter` from the previous page. **Omit on the first request** |
| size | int | yes | Devices per page, 1~100 |

**Response `data`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| size | int | Echo of the requested `size` |
| hasMore | boolean | Whether another page exists |
| nextAfter | string | Cursor for the next page; empty string `""` when `hasMore` is `false` |
| records | array | Devices on this page, each described below |

**Elements of `records`**: all device fields from 4.1 (`id`/`name`/`protocolName`/`description`/
`status`/`online`/`lastSuccessTime`/`createdAt`/`updatedAt`, with identical semantics), plus:

| Field | Type | Description |
| ----- | ---- | ----------- |
| addresses | array | All points of this device; **`[]` (not `null`) when it has none**. Each item matches the point object of 4.4 |
| addresses[].id | string | Point ID |
| addresses[].deviceId | string | Owning device ID |
| addresses[].name | string | Address name (the device address notation, e.g. `%MW100`) |
| addresses[].label | string | Human-readable name (e.g. "temperature", "current") |
| addresses[].propertyId | string | ID of the bound thing-model property; **empty string when unbound** |
| addresses[].propertyIdentifier | string | Property identifier (e.g. `temperature`); empty string when unbound |
| addresses[].propertyName | string | Property display name; empty string when unbound |
| addresses[].propertyModelId | string | ID of the thing model that owns the property; empty string when unbound |
| addresses[].propertyModelName | string | Name of the thing model that owns the property; empty string when unbound |
| addresses[].commonDataType | string | Common data type name |
| addresses[].dataType | string | Protocol-internal data type name (e.g. `modbus.float32`) |
| addresses[].rwPermission | string | `R` / `W` / `RW` |
| addresses[].scanFrequency | int | Scan frequency in milliseconds |
| addresses[].description | string | Point description |
| addresses[].status | int | `1` = enabled, `0` = disabled |
| addresses[].createdAt | string | Creation time |
| addresses[].updatedAt | string | Last modification time |

**Traversal**

```
after = ""                      # omit on the first request
loop:
    resp = GET /openApi/device/sync?size=100[&after=<after>]
    process(resp.data.records)
    if not resp.data.hasMore: break
    after = resp.data.nextAfter
```

**Example**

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
        "name": "PLC #1",
        "protocolName": "ModBus.TCP",
        "description": "Line 1 PLC, workshop A",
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
            "label": "Furnace temperature",
            "commonDataType": "float32",
            "dataType": "modbus.float32",
            "rwPermission": "R",
            "scanFrequency": 1000,
            "description": "Line 1 furnace temperature",
            "status": 1,
            "createdAt": "2026-08-01 09:10:00",
            "updatedAt": "2026-08-20 14:12:33"
          }
        ]
      },
      {
        "id": "b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5",
        "name": "PLC #2 (no points yet)",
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

> **Notes:**
> - **Ordered by device `id` ascending** (unlike 4.1, which is `created_at` descending). `id` is a
>   time-ordered UUID, so devices created during a traversal have larger ids and are read later in
>   the same traversal, while deleted devices simply disappear — **no missed or duplicated rows**.
> - **Pass the previous page's `nextAfter` back verbatim** as `after`; do not construct it yourself.
>   An invalid `after` does not raise an error but resumes after that value, potentially skipping devices.
> - **Disabled (`status=0`) devices and points are returned normally**; filter on `status` as needed,
>   consistent with 4.1 / 4.4.
> - **Page size**: `size` is capped at 100 while a device's point count is unbounded. Gateways with
>   very large devices should use a smaller `size`.
> - A traversal ends when `hasMore` is `false` (then `nextAfter` is `""`) — **not** when `records` is empty.

### 4.6 Device Reliability Statistics

Aggregates each device's outage faults over a window, returning availability, fault episodes,
cumulative downtime and MTTR. Derived from the **alarm accounting basis** (deduplicated fault
segments, see the notes below).

```
GET /openApi/alarm/deviceReliability
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| from | string | yes | Window start date, `YYYY-MM-DD`, **inclusive** |
| to | string | yes | Window end date, `YYYY-MM-DD`, **inclusive** (the window actually ends at `to` 00:00:00 of the next day) |
| limit | int | no | Return only the top N by lowest availability, 1~500 |

> - The window must be **≤ 90 days**; exceeding it returns `PARAM_ERROR`. A `to` earlier than `from`, or a malformed date, likewise errors.
> - `from`/`to` are **deliberately required with no default** — the accounting basis is not hidden in a server-side default; the caller aligns it with its own reporting period.
> - **Omitted or ≤0 `limit` = no truncation (return all)**. This is **deliberately the opposite** of 4.7's `limit` default: devices are a naturally small dimension, and a truncated list is easily misread as "all devices on the network". Callers wanting to re-sort by another field (episodes / MTTR) simply omit `limit` to get the full set.

**Response `data`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| gatewayId | string | This gateway's ID (use it to label each row when aggregating across gateways) |
| gatewayName | string | This gateway's name |
| records | array | Device reliability list, sorted by availability ascending (worst first); **an empty array `[]` when no device has faults** (not `null`) |

**Elements of `records`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| deviceId | string | Device ID |
| deviceName | string | Device name (a name snapshot; still present after the device is deleted) |
| episodes | int | Number of fault segments in the window |
| downSeconds | number | Cumulative downtime seconds in the window, **rounded to whole seconds** (segments crossing a window boundary count only the overlapping part; an unrecovered segment counts up to the window end) |
| mttrSeconds | number | Mean time to repair (seconds), **rounded to whole seconds**, counting only segments that started within the window and have recovered; **`-1` when there is no completed fault** |
| availability | number | Availability as a **percentage (0~100)**, rounded to two decimals (e.g. `99.31` means 99.31%); **denominator is the whole window** |
| windowSeconds | number | Total window seconds (for callers to recompute availability with their own denominator) |
| ranking | int | Rank by availability ascending, 1 = worst |

> **Notes:**
> - **Devices with no fault in the window do not appear in the result** (equivalent to 100% availability). The result set covers only "devices that had faults", so it works directly as a "worst devices" ranking — but it is **not** a full device list.
> - With `limit`, `ranking` is still the **global rank** (truncation happens after sorting), so `limit=10` yields "the worst 10 devices".
> - **`ranking` and the row order come from the unrounded availability**; only the emitted value is rounded to two decimals. Two devices whose downtime differs by seconds therefore never tie, and the rank never falls back to device ID ordering.
> - **The denominator of `availability` is the whole window and does not exclude the gateway's own downtime** — while the gateway is down it polls nothing and produces no alarms, so that period counts as online for every device. Callers needing to exclude it should recompute using `windowSeconds` (the gateway cannot observe its own downtime).
> - **Basis is the "alarm basis"**: only fault segments that survived deduplication and were persisted count (an alarm is raised only after N consecutive failed polls); jitter below the dedup threshold produces no alarm and is not counted. The resulting availability is therefore slightly higher than "true" availability — it is kept consistent with the gateway's own alarm definition; this is where it diverges from third-party uptime figures.

**Example**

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
    "gatewayName": "Gateway-1",
    "records": [
      {
        "deviceId": "a1b2c3d4e5f6",
        "deviceName": "PLC-1",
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

### 4.7 Point Abnormality Top-N

Aggregates the points with the most pronounced collection abnormalities over a window.
**Collection quality abnormalities and threshold violations are counted separately**, never merged:
the former points to operations (address / parsing issues) while the latter may just be process drift.

```
GET /openApi/alarm/pointAbnormal
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| deviceId | string | no | Restrict to points under one device; omitted = all devices |
| from | string | yes | Window start date `YYYY-MM-DD`, inclusive |
| to | string | yes | Window end date `YYYY-MM-DD`, inclusive |
| limit | int | no | Return top N, 1~500; **server default 20 when omitted or ≤0** |

> - Window rules match 4.6 (`from`/`to` required, format validated, **≤ 90 days**).
> - `deviceId` and `limit` combine: passing only `deviceId` returns all qualifying points of that device; passing only `limit` returns the plant-wide top N.
> - **The default for an omitted `limit` is server-side** (deliberately the opposite of 4.6's "omitted = no truncation") — points outnumber devices by 1~2 orders of magnitude, and without a fallback the long tail would be returned.

**Response `data`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| gatewayId | string | This gateway's ID |
| gatewayName | string | This gateway's name |
| records | array | Point abnormality list, sorted by episode count descending; **an empty array `[]` when there are no abnormal points** (not `null`) |

**Elements of `records`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| targetId | string | Point ID (i.e. the point `id` returned by 4.4 / 4.5) |
| targetName | string | Concatenation of "device name.point name", **for display directly**; a name snapshot, still readable after the device is deleted |
| deviceId | string | Owning device ID (use this for grouping / filtering) |
| qualityEpisodes | int | Collection quality abnormality segments in the window |
| thresholdEpisodes | int | Threshold violation segments in the window |
| totalEpisodes | int | Sum of the two |
| lastOccurTime | string | First occurrence time of the most recent abnormality in the window; `""` when none |
| ranking | int | Rank by `totalEpisodes` descending, 1 = worst |

> **Notes:**
> - `targetName` is a concatenated string and is ambiguous when the name itself contains a dot — **do not split** it to get the device name; use `deviceId` for that.
> - `ranking` is **not a rate**: points sampled more frequently make more judgements per unit time, so jittery points are more likely to appear; a permanently bad point is unaffected (edge-triggered, ever only one segment).

**Example**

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
    "gatewayName": "Gateway-1",
    "records": [
      {
        "targetId": "f6e5d4c3b2a1",
        "targetName": "PLC-1.FurnaceTemperature",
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

### 4.8 Control Write (write PLC points)

> ⚠️ This is the **only public endpoint that changes the physical device state**.
> The caller must have operational authorization and confirm with the operator that the
> device is safe to control before each write.

**Request**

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

| Field | Required | Description |
| ----- | -------- | ----------- |
| `deviceId` | Yes | Target device id |
| `requestId` | Recommended | Idempotency key. Repeating the same value returns the first result without writing again; required for MQTT/retry scenarios |
| `verify` | No | `true` reads the point back after writing (only for points with read permission) |
| `items[].deviceAddressId` | Yes | **Point id, not a PLC address**; must belong to the device, be enabled, and have `W` in `rw_permission` |
| `items[].value` | Yes | Target value as a string; the plugin encodes it according to the point data type (bool accepts `true`/`false`/`1`/`0`) |

At most 50 points per request. **Batched writes are not transactional**: each point returns its own result.

**Preconditions** (any failure rejects the request before touching the device):

1. `control.enabled=true`;
2. The protocol plugin declares `Writable`;
3. The point `rw_permission` contains `W`;
4. The device is in the active collection task and its link is up (this API does not trigger a reconnect);
5. The per-device/per-point write rate limits are not exceeded.

**Response**

```json
{
  "code": "0",
  "msg": "success",
  "isSuccess": true,
  "data": {
    "requestId": "b6f0b0c6-4d7e-4b6a-9f3a-2f6f1c0a9d11",
    "deviceId": "a1b2c3d4e5f6",
    "deviceName": "PLC-1",
    "protocolName": "ModBus.TCP",
    "duplicate": false,
    "results": [
      {
        "addressId": "addr-1",
        "addressName": "40001",
        "addressLabel": "Temperature",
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

- `results[].code`: `0` success, `1` invalid address, `2` read-only, `3` invalid value, `4` unsupported, `5` device rejected, `6` link failure / state unknown;
- `duplicate=true` means the `requestId` was already processed and nothing was written again;
- After a link failure the batch state may be unknown; read the points back or confirm on site before retrying.

### 4.9 Alarm History (paginated)

Paginated query of the alarms persisted by the gateway (offline / data quality / threshold / recovery).
It complements the aggregate reports in 4.6 / 4.7: those answer "who is worst", this answers
"which alarms exactly".

```
GET /openApi/alarm/pageAlarm
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| page | int | Yes | Page number, starting from 1 |
| size | int | Yes | Page size, 1~100 |
| targetName | string | No | Target name, fuzzy match |
| targetType | string | No | `device` / `channel` / `point` / `point_threshold`; omitted = all |
| alarmType | string | No | `offline` / `quality` / `threshold` / `recover`; omitted = all |
| status | string | No | `active` / `cleared`; omitted = all |

**Response `data`**

Pagination envelope (see §3.3); each element of `records`:

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Alarm ID |
| targetId | string | Target ID (device / channel / point) |
| targetName | string | Target name (snapshot taken when the alarm occurred; still readable after the target is deleted) |
| targetType | string | `device` / `channel` / `point` / `point_threshold` |
| alarmType | string | `offline` / `quality` / `threshold` / `recover` |
| alarmTypeName | string | Human-readable alarm type name (in the gateway's configured language) |
| level | string | Alarm level |
| content | string | Alarm content |
| status | string | `active` / `cleared` |
| statusName | string | Human-readable status name |
| firstOccurTime | string | First occurrence time |
| lastOccurTime | string | Most recent occurrence time |
| clearTime | string | Recovery time; empty string `""` when not cleared |
| createdAt | string | Creation time |
| updatedAt | string | Update time |

**Example**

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
        "targetName": "PLC-1",
        "targetType": "device",
        "alarmType": "offline",
        "alarmTypeName": "Offline alarm",
        "level": "critical",
        "content": "Device failed 3 consecutive collection rounds",
        "status": "active",
        "statusName": "Active",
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

### 4.10 Active Alarms

Returns the currently **uncleared** offline alarms (offline devices + offline channels),
i.e. the list of offline targets. It is not paginated — active targets are the small set that
needs immediate attention, and pagination would only add another loop for the caller.

```
GET /openApi/alarm/listActive
```

**Request parameters**: none.

**Response `data`**

An array of alarm objects with exactly the same fields as the 4.9 `records`, ordered by
`firstOccurTime` descending. Empty array `[]` (not `null`) when there are no active alarms.

**Example**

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
      "targetName": "PLC-1",
      "targetType": "device",
      "alarmType": "offline",
      "alarmTypeName": "Offline alarm",
      "level": "critical",
      "content": "Device failed 3 consecutive collection rounds",
      "status": "active",
      "statusName": "Active",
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

### 4.11 Threshold Records (paginated)

Paginated query of threshold-breach samples. This is **not** the same thing as the alarms in 4.9:
alarms are a debounced state machine (requires N consecutive rounds), while this table keeps
evidence for **every raw breach** (throttled within a continuous breach segment) — so a 1~2 round
spike is only visible here.

```
GET /openApi/alarm/pageThresholdRecord
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| page | int | Yes | Page number, starting from 1 |
| size | int | Yes | Page size, 1~100 |
| deviceId | string | No | Limit to one device; omitted = all |
| name | string | No | Point name, fuzzy match |

**Response `data`**

Pagination envelope (see §3.3); each element of `records`:

| Field | Type | Description |
| ----- | ---- | ----------- |
| id | string | Record ID |
| deviceId | string | Owning device ID |
| deviceName | string | Device name (snapshot at occurrence) |
| addressId | string | Point ID (i.e. the point `id` from 4.4 / 4.5) |
| addressName | string | Point name |
| value | string | Collected value that breached the threshold |
| kind | string | Value kind (bool / int / float / str) |
| bound | string | Which part of the condition matched: `high` / `low` for `range`, otherwise the operator name |
| boundName | string | Human-readable name of the matched condition |
| thresholdOp | string | Snapshot of the threshold operator when written |
| thresholdValue | string | Snapshot of the operands when written (**JSON array string**, e.g. `["80","100"]`) |
| occurredAt | string | Breach time |

> - `thresholdOp` / `thresholdValue` are **snapshots taken when the record was written**: after the
>   configuration changes, history still proves which rule was in effect at that time.
> - This table keeps the most recent 90 days; older records are pruned.

**Example**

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
        "deviceName": "PLC-1",
        "addressId": "f6e5d4c3b2a1",
        "addressName": "40001",
        "value": "105",
        "kind": "int",
        "bound": "high",
        "boundName": "Above upper limit",
        "thresholdOp": "range",
        "thresholdValue": "[\"0\",\"100\"]",
        "occurredAt": "2026-11-06 09:41:12"
      }
    ]
  },
  "serverTime": "2026-11-06 10:30:00"
}
```

### 4.12 Batch Sync of Subscribed Devices and Points

Fetches **all devices that have appeared in subscription messages, together with their point
metadata**, for full synchronisation into an external system. The shape is identical to 4.5
(cursor paging, points nested inside devices), but the **data source differs**: this endpoint
reads the gateway's subscription device/point index (`mqtt_subscription_device_point`), which is
maintained from MQTT subscription parsing results or manually in the admin UI — **not** the local
PLC device table.

It therefore has no protocol name, online status, collection time, or other acquisition fields.

```
GET /openApi/subscription/devicePoint/sync
```

**Request parameters (Query)**

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| after | string | no | **Cursor**: the `nextAfter` from the previous page. **Omit on the first request** |
| size | int | yes | Devices per page, 1~100 |

**Response `data`** (same shape as 4.5)

| Field | Type | Description |
| ----- | ---- | ----------- |
| size | int | Echo of the requested `size` |
| hasMore | boolean | Whether another page exists |
| nextAfter | string | Cursor for the next page; empty string `""` when `hasMore` is `false` |
| records | array | Devices on this page, each described below |

**Elements of `records`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| deviceId | string | Subscribed device ID (device identity parsed from messages) |
| deviceName | string | Device name; empty string `""` when configured by neither subscription nor manual entry |
| points | array | All points of this device; **always non-empty** (devices are derived from point rows) |

**Elements of `points`**

| Field | Type | Description |
| ----- | ---- | ----------- |
| deviceId | string | Owning device ID (same as the parent, for easy flattening) |
| deviceAddressId | string | Point ID |
| deviceAddressLabel | string | Point label (e.g. "current", "voltage") |
| kind | string | Data type category (e.g. `float`); empty string when not configured |
| source | string | Maintenance source: `auto` = auto-collected from subscription messages, `manual` = created/edited/imported manually |
| createdAt | string | First collection time |
| updatedAt | string | Last metadata update time |

**Traversal**

```
after = ""                      # omit on the first request
loop:
    resp = GET /openApi/subscription/devicePoint/sync?size=100[&after=<after>]
    process(resp.data.records)
    if not resp.data.hasMore: break
    after = resp.data.nextAfter
```

**Example**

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
        "deviceName": "Meter 1",
        "points": [
          {
            "deviceId": "meter-1",
            "deviceAddressId": "current",
            "deviceAddressLabel": "Phase A current",
            "kind": "float",
            "source": "auto",
            "createdAt": "2026-10-01 09:00:00",
            "updatedAt": "2026-10-01 12:00:00"
          },
          {
            "deviceId": "meter-1",
            "deviceAddressId": "voltage",
            "deviceAddressLabel": "Voltage",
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

> **Notes:**
> - **Ordered by `deviceId` ascending**; the cursor is the last `deviceId` of the previous page.
>   Pass the previous page's `nextAfter` back verbatim as `after`; do not construct it yourself.
> - **A page is split by device**: all points of a device stay on the same page; a device is never
>   cut across two pages.
> - **There are no "point-less devices"** here: devices are derived from point rows, so a device
>   without points simply does not exist. Unlike 4.5, `points` is never an empty array.
> - **`source=manual` rows** have metadata confirmed manually; later subscription messages will not
>   overwrite them. The admin UI can hand such a row back to auto maintenance when needed.
> - A traversal ends when `hasMore` is `false` (then `nextAfter` is `""`) — **not** when `records`
>   is empty.

### 4.13 Thing Model and Property Batch Upsert

Create or update thing models and their properties in batches by natural keys: models are matched by `code`,
and properties by `identifier` within their model. **Create if absent, update if present.** This endpoint only
modifies thing-model configuration inside the gateway; it never touches field devices and never deletes models
or properties that are absent from the request.

**Request**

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
      "name": "Temperature & Humidity Sensor",
      "category": "sensor",
      "version": "1.0.0",
      "description": "Workshop environment sensor",
      "status": 1,
      "properties": [
        {
          "identifier": "temperature",
          "name": "Temperature",
          "kind": "float",
          "accessMode": "R",
          "unit": "C",
          "description": "",
          "sortOrder": 10,
          "status": 1
        },
        {
          "identifier": "humidity",
          "name": "Humidity",
          "kind": "float",
          "accessMode": "R",
          "unit": "%"
        }
      ]
    }
  ]
}
```

**Request fields**

| Field | Required | Description |
| ----- | -------- | ----------- |
| `models` | Yes | 1~100 models |
| `models[].code` | Yes | Model identifier (starts with a letter; letters, digits, `_`, `-`; ≤64). **Natural key, immutable after creation** |
| `models[].name` | Yes | Display name (≤100 characters, globally unique) |
| `models[].category` | No | Category code: built-in `sensor` / `meter` / `actuator` / `robot` / `plc` / `other`, or a custom code maintained by the management platform (starts with a lowercase letter; lowercase letters, digits, `_`, `-`; ≤32). Omitted = keep current value (new models = uncategorized); explicit `""` = uncategorized |
| `models[].version` | No | ≤32 characters; omitted = keep current value (new models = `1.0.0`) |
| `models[].description` | No | ≤500 characters; omitted = keep current value |
| `models[].status` | No | `1` enabled / `0` disabled; omitted = keep current value (new models = `1`) |
| `models[].properties` | No | Properties to sync under this model, up to 200; omitted or an empty array means **leave properties unchanged** |
| `models[].properties[].identifier` | Yes | Property identifier (starts with a letter; letters, digits, `_`; ≤64). **Natural key within the model, immutable after creation** |
| `models[].properties[].name` | Yes | Property display name (≤100 characters) |
| `models[].properties[].kind` | Required on create | `bool` / `int` / `uint` / `float` / `string` / `time`; omitted on update = keep current value |
| `models[].properties[].accessMode` | Required on create | `R` / `W` / `RW`; omitted on update = keep current value |
| `models[].properties[].unit` | No | ≤32 characters; omitted = keep current value |
| `models[].properties[].description` | No | ≤500 characters; omitted = keep current value |
| `models[].properties[].sortOrder` | No | 0~99999; when omitted on create it becomes the model's current maximum +10; omitted on update = keep current value |
| `models[].properties[].status` | No | `1` enabled / `0` disabled; omitted = keep current value (new properties = `1`) |

**Semantics**

- **Optional fields**: omitted means "do not change"; an explicit empty string clears the value
  (`category=""` means uncategorized). An empty `kind` / `accessMode` on update is invalid.
- **Transaction boundary is the model**: a model's metadata and all of its properties commit in one transaction.
  If any property fails, the whole model (including metadata) rolls back; other models are unaffected — so a batch
  may partially succeed.
- **No deletion**: properties absent from the request stay untouched. This endpoint cannot delete models or properties.
- **Bound properties**: once a property is bound to a point (`device_address.property_id`), an actual change to
  `kind` / `accessMode` is rejected (`41018`). Unbind it in the admin console first.
- **Duplicates within a batch**: for a repeated `code`, the first occurrence wins and later entries fail;
  a repeated `identifier` within one model fails the entire model.
- **Name uniqueness**: model names are globally unique; a collision with another model fails that model (`41001`).
- `action=updated` means **matched and synchronized successfully**, even if the submitted values equal the stored ones.

**Response**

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
        "name": "Temperature & Humidity Sensor",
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

| Field | Description |
| ----- | ----------- |
| `total` | Models in the request |
| `success` / `failed` | Models succeeded / failed |
| `created` / `updated` | Among successful models, how many were created / updated |
| `propertiesCreated` / `propertiesUpdated` | Properties actually created / updated under successful models |
| `models[]` | Per-model results, in request order |
| `models[].code` / `name` | Identifier and name from the request |
| `models[].action` | `created` / `updated` / `failed` |
| `models[].id` | Gateway-internal model ID (omitted on failure) |
| `models[].errorCode` / `errorMessage` | Failure reason (present only on failure) |
| `models[].properties[]` | Per-property results; a failed model contains at most one failed property entry |

> **Note**: a failed model or property **does not** turn the top-level response into an error envelope —
> it still returns `code=0`, `isSuccess=true`. Callers must inspect `data.failed` and
> `models[].action/errorCode`.

**Error codes**: per-item errors are listed in §5 as `41001` / `41003` / `41007` / `41008` / `41010` /
`41018` / `10001`. Malformed JSON, an empty `models`, or more than 100 models fails at the top level
with `PARAM_ERROR`.

### 4.14 Thing Model Batch Delete

Deletes thing models in batches by model identifier (`code`). **Deleting a model also deletes all of its
properties.** This endpoint only modifies configuration inside the gateway and never touches field devices.

**Request**

```
POST /openApi/thingModel/batchDelete
X-Api-Key: <AppKey>
Content-Type: application/json
```

```json
{ "codes": ["th_sensor", "th_old"] }
```

| Field | Required | Description |
| ----- | -------- | ----------- |
| `codes` | Yes | Model identifiers, 1~200 entries; trimmed and matched exactly against `code` |

**Semantics**

- **Delete protection**: if the model is bound to a device (`device.model_id`), or one of its properties is
  still bound to a point (`device_address.property_id`), that model returns `41005` and stays untouched.
- **Independent entries**: one failed model does not affect the others; the top-level response is always a
  success envelope.
- **Not found**: a missing model returns `41002` (not treated as success). Integrations that retry
  "ensure absent" may treat `41002` as already deleted.
- **Duplicate codes**: if the same `code` appears twice in one batch, the first entry deletes it and the
  later entry fails with `41002`.
- Malformed JSON, an empty `codes`, or more than 200 entries fails at the top level with `PARAM_ERROR`.

**Response**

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
      { "code": "th_old", "action": "failed", "errorCode": "41002", "errorMessage": "thing model not found" }
    ]
  },
  "serverTime": "2026-11-09 11:00:00"
}
```

| Field | Description |
| ----- | ----------- |
| `requested` / `deleted` / `failed` | Requested entries / actually deleted / failed |
| `results[].code` | Model identifier from the request |
| `results[].action` | `deleted` / `failed` |
| `results[].errorCode` / `errorMessage` | Failure reason (present only on failure) |

### 4.15 Thing Model Property Batch Delete

Deletes thing-model properties in batches by (model identifier `modelCode` + property identifier `identifier`).
**Only the specified properties are deleted**; other properties of the same model are unaffected. This endpoint
only modifies configuration inside the gateway and never touches field devices.

**Request**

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

| Field | Required | Description |
| ----- | -------- | ----------- |
| `items` | Yes | 1~200 entries |
| `items[].modelCode` | Yes | Identifier `code` of the owning model |
| `items[].identifier` | Yes | Property identifier |

**Semantics**

- **Delete protection**: a property bound to a point (`device_address.property_id`) returns `41006` and stays
  untouched.
- **Not found**: a missing model returns `41002`; a missing property returns `41004` (neither is success).
- **Independent entries**: one failure does not affect the others; the top-level response is always a success
  envelope.
- **Duplicate entries**: deleting the same property twice in one batch makes later entries fail with `41004`.
- Malformed JSON, an empty `items`, or more than 200 entries fails at the top level with `PARAM_ERROR`.

**Response**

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

| Field | Description |
| ----- | ----------- |
| `requested` / `deleted` / `failed` | Requested entries / actually deleted / failed |
| `results[].modelCode` / `identifier` | Natural key from the request |
| `results[].action` | `deleted` / `failed` |
| `results[].errorCode` / `errorMessage` | Failure reason (present only on failure) |

### 4.16 Configuration Sync (Management Platform)

> These endpoints let a management platform deploy configuration templates to the gateway.
> **They only modify gateway configuration and never touch field devices.**
> The `payload` returned by read APIs is exactly the desired state the management platform
> should store; secret fields are masked as `***`. Write APIs return per-item results while
> the top-level envelope stays successful (`code=0`); callers must inspect `items[]`.

#### 4.16.1 Capability Negotiation

```
GET /openApi/config/capabilities
```

Returns `cfgSyncVersion`, `openApiVersion`, `gatewayVersion`, `hashVersion`,
`hashAlgorithm`, and per-domain `read/upsert/delete/update/reset/maxBatch`.
The management platform must call this first; if `hashVersion` differs, drift
detection must be disabled.

#### 4.16.2 Read APIs

| Method | Path | Description |
| ------ | ---- | ----------- |
| GET | `/openApi/thingModel/page` | Thing models + properties + `contentHash` |
| GET | `/openApi/deviceConfig/page` | Devices + collector groups + points + `contentHash`; page size max 20 |
| GET | `/openApi/pushChannel/page` | Push channels, `config` masked |
| GET | `/openApi/pushChannel/types` | Channel type metadata |
| GET | `/openApi/pushChannel/forms` | Channel dynamic forms |
| GET | `/openApi/alarmWebhook/page` | Alarm webhooks, `secret` masked |
| GET | `/openApi/alarmWebhook/types` | Webhook type metadata |
| GET | `/openApi/alarmWebhook/forms` | Webhook dynamic forms |
| GET | `/openApi/systemConfig/list` | Current runtime switch values |
| GET | `/openApi/config/protocols` | Protocols and point data types |
| GET | `/openApi/collectorGroup/list` | Collector groups (`deviceId` optional), used to pick push channel `groupIds` |

Paginated endpoints use `page/size` and return `{page,size,total,records}`; each
record is `{targetKey,payload,contentHash}`.

#### 4.16.3 Write APIs

| Method | Path | Natural key | Description |
| ------ | ---- | ----------- | ----------- |
| POST | `/openApi/thingModel/batchUpsert` | `code` / `identifier` | Existing API; optional `replaceProperties=true` deletes absent properties |
| POST | `/openApi/thingModel/batchDelete` | `code` | Existing API |
| POST | `/openApi/pushChannel/batchUpsert` | `type/name` | `config` is an object; `"***"` keeps the existing secret |
| POST | `/openApi/pushChannel/batchDelete` | `type/name` | Per-item delete |
| POST | `/openApi/alarmWebhook/batchUpsert` | `name` | `secret` `"***"` keeps the existing value |
| POST | `/openApi/alarmWebhook/batchDelete` | `name` | Per-item delete |
| POST | `/openApi/systemConfig/batchUpdate` | `key` | Batch update runtime switches |
| POST | `/openApi/systemConfig/batchReset` | `key` | Batch reset to defaults |
| POST | `/openApi/deviceConfig/batchUpsert` | `code` or `name` | Device + groups + points; `mode=replace` deletes absent points/groups |
| POST | `/openApi/deviceConfig/batchDelete` | `code` or `name` | Per-item delete, preserving trigger-rule / push-channel reference guards |

Batch limits: thing models / push channels / alarm webhooks 100, runtime switches 50,
devices 20. Per device: at most 500 points and 100 collector groups.

#### 4.16.4 contentHash and Secret Retention

- Algorithm: `sha256-canonical-json-v1`. Object keys are sorted, numbers normalized,
  HTML not escaped; secret fields (`password/secret/token/apiKey/...`) contribute only
  their presence, not their value.
- Secret placeholder `"***"`: on write it means "keep the gateway's existing value"
  (supported in nested `config`/`protocolJson` paths and aligned array indexes).
  Read APIs never return real secrets.
- Therefore "import → re-deploy" will not overwrite gateway secrets with `***`.
- Known limitation: changing only a secret value does not produce drift.

#### 4.16.5 Apply Order

The management platform applies in this order: `runtime switches → push channels →
alarm webhooks → thing models → devices/points`. Devices and points depend on thing
models and protocols; reversing the order fails on missing references.

#### 4.16.6 Error Codes

`42001-42009` are configuration-sync specific: unsupported type, protocol missing,
thing model missing/disabled, model change missing points, protocol change missing
all points, collector group missing, unsupported hash version, batch limit exceeded,
invalid device configuration. Per-item `errorCode` reflects the gateway's actual result.

#### 4.16.7 Push Channel Connectivity Test

```
POST /openApi/pushChannel/testConnectivity
```

```json
{ "type": "mqtt", "name": "mes-out", "configJson": { "broker": "...", "port": 1883 } }
```

Connects once to the downstream (MQTT broker, HTTP endpoint, time-series database,
etc.) using the unsaved channel config and disconnects immediately: nothing is
persisted and gateway configuration is unchanged. `configJson` has the same shape
as `config` in 4.16.3 `pushChannel/batchUpsert`, but secret fields must hold real
values — `"***"` cannot be used for authentication. On failure the gateway's
concrete reason (bad credentials, unreachable host, refused port, ...) is returned
so the management platform can show it before saving. `type` may be omitted; legacy
clients put the type in `name` and the server falls back to it.

#### 4.16.8 Outbound Mapping Preview

```
POST /openApi/pushChannel/previewMapping
```

```json
{ "format": "mapping-json", "mapping": { "version": 1, "fields": { "value": { "source": "path", "value": "value" } } } }
```

Encodes against the gateway's fixed sample batch (one point from one enabled device)
and returns `{payload | payloads, count, error?}`. `format` accepts `native-json` /
`group-json` / `mapping-json` / `script`; an empty value means `mapping-json`.
`native-json` / `group-json` need no `mapping` (supplying one is rejected); the
`mapping` of `mapping-json` is a field-mapping object, and for `script` it is
`{script, timeoutMs, maxMessages}`. Encoding only — nothing is sent downstream or
persisted; mapping/encoding errors are returned in `data.error`, not as API failures.

### 4.17 Protocol Plugin Binary Delivery (management platform selects by platform)

> ⚠️ Unlike the read-only endpoints above, `importPlugin` writes **executable files**
> into the gateway, which the gateway later loads with its own process privileges —
> equivalent to remote code execution. Deploy only on a trusted management network and
> treat `X-Api-Key` as an administrator credential. The gateway also has a
> `plugin.enabled` master switch; when it is off, uploads are rejected (`90001`).

#### 4.17.1 Plugin Environment and Upload Limits

```
GET /openApi/plugin/info
```

Returns:

| Field | Description |
| ----- | ----------- |
| `os` / `arch` | Gateway runtime platform (`GOOS` / `GOARCH`); the plugin build target must match exactly |
| `glob` | Plugin file-name pattern (default `iot-driver-*`); non-matching files are not loaded |
| `fileExt` | Required extension on this platform (`.exe` on Windows, empty otherwise) |
| `enabled` | Plugin master switch; when `false`, uploads return `90001` |
| `maxFileSize` | Per-file byte limit |
| `maxBatch` | Files per upload |
| `scanIntervalSeconds` | Directory scan interval (seconds); after a write, wait for the next scan before the plugin loads |

This endpoint **does not return the plugin directory**: the local path is of no use
to an external system.

#### 4.17.2 Loaded Plugin Snapshot

```
GET /openApi/plugin/status
```

`data` is an array; each item carries `name`, `protocols`, `scope`, `version`,
`sha256`, `up`, `epoch`, `upgrades`, `upgradedAt`, `previousSha256`,
`lastUpgradeError`.

Only **loaded** plugins are included; files uploaded but not yet picked up by a scan
do not appear. A non-empty `lastUpgradeError` means the new binary on disk failed to
come up (the previous version is still running).

#### 4.17.3 Upload Install

```
POST /openApi/plugin/importPlugin
Content-Type: multipart/form-data
```

- The file field name is fixed as `files` and may repeat (multiple files).
- Optional header `X-Content-SHA256`: SHA-256 of a single file (lowercase hex).
  **Only valid for single-file uploads**; sending it with multiple files is rejected.
  It proves transport integrity only, not origin (origin authentication needs signatures).
- Limits: per file ≤ `maxFileSize`, per batch ≤ `maxBatch`; the total request body has
  its own gateway-side limit.

`data`:

| Field | Description |
| ----- | ----------- |
| `total` / `success` / `failed` | Batch statistics |
| `errors[]` | Per-file failure detail `{name, reason}` |
| `pending` | Files written this round and waiting for the scan to load |
| `hint` | When changes take effect and how "same name = hot upgrade" works |
| `warnings[]` | Non-fatal notices, e.g. skipped because the content was unchanged |

Semantics:

- **Same name, same content**: not written; counted as success with a `warnings` entry;
- **Same name, different content**: atomic replacement, loaded as a hot upgrade on the
  next scan, and devices under that plugin reconnect;
- Each file is validated independently, so partial success is allowed; batch-level errors
  (switch off, count exceeded, duplicate names, checksum mismatch) reject the whole request.
- Upload **only writes to disk** and does not wait for loading. The management platform
  should poll `/openApi/plugin/status` until the target `sha256` appears with `up=true`.

#### 4.17.4 Recommended Order

1. `GET /openApi/plugin/info`: verify `os/arch`, `enabled` and the file-name rule;
2. `POST /openApi/plugin/importPlugin`: one file at a time, with `X-Content-SHA256`;
3. Poll `GET /openApi/plugin/status` at `scanIntervalSeconds` intervals;
4. Treat the target `sha256` with `up=true` as success; a non-empty `lastUpgradeError`
   means failure — re-deliver the previous version to roll back.

#### 4.17.5 Error Codes

`90001-90007` are plugin-upload specific: feature disabled, no files received, count
exceeded, duplicate names in the batch, plugin directory unavailable, install failed
(per file), content checksum mismatch.

### 4.18 Device Scan (management platform device-object master data)

> This section provides **scanning** only; there is no "scan then create directly in the
> gateway" endpoint. The recommended platform flow: store scan results in the platform's
> staging database, review them, then deliver devices and points to the target gateway
> via **4.16.3 `/openApi/deviceConfig/batchUpsert`**.
>
> Scanning actively initiates TCP connections to the gateway's own subnets (and UDP
> broadcasts for broadcast protocols). It is gated by the `deviceScan.enabled` master
> switch; when off, every endpoint in this section returns `40021`.

| Method | Path | Description |
| ------ | ---- | ----------- |
| GET | `/openApi/deviceScan/capabilities` | Switch, scannable protocols, local subnets, per-batch limit |
| POST | `/openApi/deviceScan/start` | Start a scan; returns a `jobId` as soon as the job is registered |
| GET | `/openApi/deviceScan/status` | Progress and results; supports `withDevices=false` |
| POST | `/openApi/deviceScan/continue` | Scan the next batch of targets |
| POST | `/openApi/deviceScan/cancel` | Cancel the scan |
| GET | `/openApi/deviceScan/pointCapability` | Point-scan capability of a protocol |
| POST | `/openApi/deviceScan/discoverPoints` | Point scan for a device already delivered to this gateway (by `deviceCode`) |
| POST | `/openApi/deviceScan/discoverPointsFromScan` | Point scan for one device in a scan result |

#### 4.18.1 Scan Capabilities

```
GET /openApi/deviceScan/capabilities
```

`data`:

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

`scanFormJson` is the form-create schema for that protocol's scan options; render it
as a form and pass it back verbatim as `start.options`.

#### 4.18.2 Start / Status / Continue / Cancel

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

- `subnets` must come from `capabilities.subnets`; empty means all local subnets;
- `port` 0 means the protocol's default port;
- The job is registered and returned immediately; `data` is the job snapshot (including
  `jobId`, `state`, `requestedTargets`, …).

```
GET /openApi/deviceScan/status?jobId=…&withDevices=false
```

- With `withDevices=false` only progress and counters are returned, `devices`/`errors` are `null`;
- When omitted or `true`, the full snapshot is returned; `devices` is an array whose items
  carry `host/port/unitId/name/vendor/model/version/protocolJson/suggestedCode`;
- Polling advice: read the lightweight `found` first, then fetch a full snapshot only when
  the count changes or the job finishes.

```
POST /openApi/deviceScan/continue  {"jobId": "…"}
POST /openApi/deviceScan/cancel    {"jobId": "…"}
```

`truncated=true` means this batch scanned only the first `maxTargets` targets; callers
should keep calling `continue` until `truncated=false`. Cancelling keeps results already found.

#### 4.18.3 Point Scan

```
GET /openApi/deviceScan/pointCapability?protocolName=Modbus.TCP
```

`data`: `{enabled, supported, protocol, spec?}`. `supported=false` is a normal answer,
not an error.

```
POST /openApi/deviceScan/discoverPoints
```

Two mutually exclusive addressing modes:

**Delivered (gateway-side config wins)**

```json
{
  "deviceCode": "device code delivered by the management platform",
  "options": {}
}
```

- Locates a device **already delivered to this gateway** by the natural key `deviceCode`;
- The connection config is read server-side from the gateway's own `device` row.

**Not delivered (platform master-data config wins)**

```json
{
  "protocolName": "Modbus.TCP",
  "protocolJson": {"host": "192.168.1.10", "port": 502, "unitId": 1},
  "options": {}
}
```

- Used when the gateway has no row for the device: scan directly with the caller's
  connection config;
- `protocolJson` must be a **non-empty JSON object**; the protocol must be loaded on the
  gateway and declare point scan (otherwise `40027`);
- This mode serves the platform flow "create master data → scan points → deliver once".
  The caller (the platform server) holds `X-Api-Key` and is in the same trust domain as
  4.16.3 `deviceConfig/batchUpsert`;
- When `deviceCode` is given, `protocolName` / `protocolJson` are ignored so two config
  sources cannot conflict.

Common rules:

- Synchronous; the gateway-side budget is about 9 seconds. `truncated` / `incomplete` /
  `warning` mean the result is incomplete — display them as-is and allow adopting the
  points already read;
- Missing both addressing modes returns `40026`; an unknown `deviceCode` returns `40002`.

```
POST /openApi/deviceScan/discoverPointsFromScan
```

```json
{
  "jobId": "scan job id",
  "index": 0,
  "options": {}
}
```

- `index` is the position in the `devices` array of a full `status` snapshot;
- The connection config is taken server-side from the job snapshot; **a client-supplied
  `protocolJson` is not accepted**;
- Synchronous; the gateway-side budget is about 9 seconds. `truncated` / `incomplete` /
  `warning` mean the result is incomplete — display them as-is and allow adopting the
  points already read;
- Depends on the scan job snapshot; the default job TTL is 10 minutes
  (`deviceScan.jobTTLMinutes`). After it expires the device must be scanned again.

#### 4.18.4 Error Codes

`40021` scan feature disabled, `40022` another scan job is running, `40023` job missing
or expired, `40024` protocol does not support device scan, `40025` no scannable targets,
`40026` invalid scan parameters, `40027` protocol does not support point scan.

### 4.19 Device Realtime Snapshot

> Read-only. Values come from the collector engine's most recent in-memory collection
> result — no time-series store reads and no field-device access. Intended for the
> management platform's "device realtime monitoring"; poll every 1–3 seconds with
> `page`/`size` paging.

| Method | Path | Description |
| ------ | ---- | ----------- |
| GET | `/openApi/realtime/snapshot` | Device status + latest value of the current page of points |

#### 4.19.1 Request Parameters

| Parameter | Required | Description |
| --------- | -------- | ----------- |
| `page` | yes | Page number, ≥1 |
| `size` | yes | Page size, 1–100 |
| `deviceId` | one of two | Gateway-internal device UUID |
| `code` | one of two | Device code (the natural key used for delivery). `deviceId` wins when both are given |
| `name` | no | Fuzzy search on point address or label |
| `addressIds` | no | Comma-separated point IDs; when given, exactly those points are returned and paging is ignored |

#### 4.19.2 Response

```json
{
  "deviceId": "01J…",
  "deviceName": "PLC #1",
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
      "label": "Temperature",
      "value": "23.5",
      "dataType": "uint16",
      "commonDataType": "Word",
      "rwPermission": "R",
      "propertyAccessMode": "R",
      "groupId": "01J…",
      "groupName": "Fast group",
      "scanFrequency": 1000,
      "quality": 0,
      "collected": true,
      "stale": false,
      "updatedAt": "2026-11-14 14:20:03"
    }
  ]
}
```

- `online` / `collecting` / `collectorRunning` together distinguish "not collected",
  "online" and "offline";
- Points not yet collected still occupy a row (`collected=false`) so row order stays
  stable between polls;
- `stale=true` means the last update is older than 3 collection periods (using the point's
  effective period, which is the group period when bound to a collector group);
- `quality` is the collection quality code: `192` means good; `0~3` are bad-point causes
  (`0` unattributed, `1` invalid address, `2` communication failure, `3` parse failure);
  `128` means uncertain but usable; other unknown codes are returned as-is;
- Write-only points (`rwPermission=W`) and unreadable properties do not return collected values.

### 4.20 Control Capability Query

> Read-only; never touches field devices. Actual writes still go through **4.8
> `/openApi/control/write`** (the only public endpoint that changes field-device state).
> This endpoint lets the management platform decide, before showing a write entry,
> "can this device be written now, and why not".

```
GET /openApi/control/capability
```

| Parameter | Required | Description |
| --------- | -------- | ----------- |
| `deviceId` | one of two | Gateway-internal device UUID |
| `code` | one of two | Device code (the natural key used for delivery). `deviceId` wins when both are given |

`data`:

```json
{
  "deviceId": "01J…",
  "deviceName": "PLC #1",
  "protocolName": "ModBus.TCP",
  "enabled": true,
  "writable": true,
  "reason": ""
}
```

- `enabled`: whether the gateway runtime switch `control.enabled` is on;
- `writable`: besides the master switch, the device is enabled and the protocol plugin
  declares `Writable`;
- `reason`: the reason code when not writable: `disabled` (master switch off),
  `device_disabled` (device disabled), `protocol_missing` (protocol missing),
  `protocol_not_writable` (protocol does not support writing).

### 4.21 Device Connection Test (management platform device-object creation)

> Connectivity probe only: open a real connection to the field device and close it
> immediately. It writes no gateway configuration and changes no device state.
> Used by the management platform to validate connection settings before saving a
> new device object; it shares the same driver path as the admin endpoint
> `POST /device/testDeviceConnection`.

```
POST /openApi/device/testConnection
```

```json
{
  "protocolName": "ModBus.TCP",
  "protocolJson": {"host": "192.168.1.10", "port": 502, "unitId": 1}
}
```

| Parameter | Required | Description |
| --------- | -------- | ----------- |
| `protocolName` | yes | Protocol name already loaded by the gateway |
| `protocolJson` | yes | Connection config for that protocol; must be a JSON object, shape defined by the protocol |

`data` is `null` on success. On failure the gateway returns `40003` (device connection
test failed) with the **raw driver error** in `msg` (unreachable address, serial port
busy, timeout, …); callers should surface it verbatim.

- The probe shares the device collection session; exclusive resources such as serial
  ports may fail while collection is running;
- The timeout depends on the driver and device reachability; callers should use an
  HTTP timeout of at least 30 seconds;
- Older gateways do not expose this endpoint and return 404; callers should prompt an upgrade.

### 4.22 Push Channel Runtime Status (management platform monitoring)

> Read-only. Returns an **in-memory snapshot** of the push engine: counters accumulate
> since engine start and reset on restart; only enabled and successfully loaded channels
> are included. It does not read the time-series store or touch downstream systems, and
> newly hot-reloaded configuration may take a few seconds to appear.

```
GET /openApi/pushChannel/status
```

No request parameters. `data` is an array (`[]` when there are no channels); each item has:

| Field | Type | Description |
| ----- | ---- | ----------- |
| `id` | string | Channel primary key |
| `name` | string | Channel name |
| `type` | string | Channel type (mqtt / http / kafka / tdengine-v3 / influxdb-v3 / opcua …) |
| `running` | bool | Whether the runtime instance is started in the engine |
| `connected` | bool | Whether the downstream connection is healthy (semantics vary by channel; for MQTT it means connected to the broker) |
| `broker` | string | Connection target (e.g. MQTT broker address) |
| `topic` | string | Publish topic for message channels |
| `queueDepth` | uint | Pending send-queue depth |
| `spoolDepth` | uint | Batches cached locally for replay after a network outage |
| `publishCount` | uint | Publish operations (time-series = write batches, OPC UA = address-space update batches) |
| `rowsCount` | uint | Successfully written record rows (OPC UA = updated points) |
| `droppedCount` | uint | Batches dropped due to backpressure or unrecoverable errors |
| `lastPublishTime` | string | Time of the last publish (empty = never) |
| `lastSuccessTime` | string | Time of the last success (empty = never) |
| `error` | string | Most recent error (empty = none) |
| `extra` | object | Channel-type-specific metrics keyed by stable identifiers; `{}` when none |

- `running=true, connected=false` usually means the downstream is unreachable and the gateway keeps retrying;
- Channels disabled or invalid on the gateway **do not appear in the array**; callers should display them as "not running";
- Older gateways do not expose this endpoint and return 404; callers should prompt an upgrade.

### 4.23 Push Channel Recent Messages (management platform channel monitor)

> Read-only. Returns the push engine's **in-memory ring buffer**: each channel keeps
> the latest 100 push records, the payload is a 2 KiB preview only, and records are
> cleared on gateway restart / hot reload. It does not read the time-series store or
> touch downstream systems. Payloads may contain collected data; like 4.22, this
> endpoint should only be exposed to a trusted management platform.

```
GET /openApi/pushChannel/recentMessages?channelId=<channel id>&limit=<count>
```

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| `channelId` | string | Yes | Channel primary key, as returned in 4.22 `/openApi/pushChannel/status` |
| `limit` | int | No | Maximum number of records (1~100); omitted = return the whole buffer |

`data` is an object:

| Field | Type | Description |
| ----- | ---- | ----------- |
| `active` | bool | Whether the channel is currently in the push engine; `false` means disabled or being hot-reloaded |
| `messages` | array | Recent records (newest first); `[]` when none |

Fields of each `messages[]` item:

| Field | Type | Description |
| ----- | ---- | ----------- |
| `seq` | uint | Monotonically increasing sequence number, for a stable list key |
| `time` | string | Publish completion time with millisecond precision, e.g. `2026-11-27 10:00:00.123` |
| `target` | string | Target description (MQTT topic, HTTP URL, database / measurement, etc.) |
| `deviceCode` | string | Device code for message channels; may be empty for aggregated time-series writes |
| `groupCode` | string | Collector group code; empty when ungrouped or not a message channel |
| `records` | int | Records in this delivery (time-series = written rows, OPC UA = updated points) |
| `statusCode` | int | HTTP status code; always `0` for backends without that concept |
| `durationMs` | int | Delivery duration in milliseconds |
| `size` | int | Raw payload size in bytes (`payload` is only a preview) |
| `payload` | string | Payload preview up to 2 KiB; for OPC UA it is a point=value preview |
| `truncated` | bool | Whether `payload` was truncated |
| `error` | string | Failure reason (empty = success) |
| `fromDrain` | bool | Whether this record was replayed from the offline spool |

- When the channel is not in the engine the response is `active=false` with `messages=[]`, **not 404**; callers should show "not running";
- Older gateways do not expose this endpoint and return 404; callers should prompt an upgrade.

### 4.24 Robot Task Orchestration

Robot tasks have two layers: **task definitions** (reusable configuration; names globally unique and editable) and **execution records** (each run snapshots the definition parameters and tracks its state). The gateway only orchestrates at this layer and does not compute trajectories. Two mutually exclusive execution modes:

- **Action mode (recommended)**: `actionName` is non-empty. The task submits directly to the driver's declared long-running action interface (SDK `driver.Actioner`), and the gateway polls state by `goalId`. The protocol must declare `Actions` in the plugin (the ROS 2 driver does).
- **Point mode**: `actionName` is empty. The task writes command points and **reads execution state from a status point**.

| Method | Path | Description |
| ------ | ---- | ----------- |
| POST | `/openApi/robotTaskDef/create` | Create a task definition |
| POST | `/openApi/robotTaskDef/update` | Update a task definition (full-object replacement, `id` required) |
| POST | `/openApi/robotTaskDef/delete` | Delete a task definition (`{"id":"..."}`; historical runs are kept) |
| GET | `/openApi/robotTaskDef/page` | Task definition paging (`page`/`size` required, `taskName`/`targetDeviceId` optional) |
| GET | `/openApi/robotTaskDef/get?id=` | Task definition detail |
| POST | `/openApi/robotTaskRun/execute` | Execute a task: create a run from `taskDefId` or inline parameters and dispatch asynchronously (write endpoint) |
| POST | `/openApi/robotTaskRun/reExecute` | Re-execute from a run snapshot (`{"id":"<runId>"}`) |
| GET | `/openApi/robotTaskRun/page` | Run paging (`page`/`size` required, `status`/`taskName`/`taskDefId`/`targetDeviceId`/`targetDeviceCode` optional) |
| GET | `/openApi/robotTaskRun/get?id=` | Run detail |
| GET | `/openApi/robotTaskRun/events?runId=` | State-transition events (optional `limit`, default 100, max 500) |
| POST | `/openApi/robotTaskRun/cancel` | Cancel a run (`{"id":"<runId>"}`) |

Task definition create/update request (action mode example):

```json
{
  "taskName": "Station 1 pick",
  "targetDeviceCode": "ROBOT_1",
  "sourceDeviceId": "CNC_001",
  "actionName": "/pick_place",
  "goal": {"target": {"x": 1.2, "y": 0.3, "z": 0.8}},
  "timeoutMs": 60000
}
```

When `goal` is omitted (or `{}`), the driver-configured goal template is used. Point mode example:

```json
{
  "taskName": "CNC unload",
  "targetDeviceCode": "ROBOT_1",
  "sourceDeviceId": "CNC_001",
  "statusAddressId": "addr-state",
  "cancelAddressId": "addr-cancel",
  "timeoutMs": 60000,
  "items": [{"deviceAddressId": "addr-cmd-x", "value": "1.5"}]
}
```

Execute by definition (`POST /openApi/robotTaskRun/execute`):

```json
{"taskDefId": "0190f0c6-..."}
```

One-step create-and-execute is also supported: put the inline fields above directly in the request body (`taskName` required). In that case **no task definition is created** — only a run record (`taskDefId` is empty and the run's `taskName` is just a label, not required to be unique). When `taskDefId` is non-empty, all other fields are ignored.

| Field | Description |
| ----- | ----------- |
| `taskName` | Task name (≤64). **Globally unique** on task definitions; required but not deduplicated for inline runs. Runs store the name snapshot from trigger time |
| `targetDeviceId` / `targetDeviceCode` | Either one; the target robot device |
| `sourceDeviceId` | Optional; the source device that triggered the task (e.g. a CNC) |
| `actionName` | Required in action mode. The action name from the driver config; must be an **exact** match |
| `goal` | Optional in action mode. Goal message JSON object; leave empty to use the driver template |
| `statusAddressId` | **Required** in point mode: a readable status point on the target device. Accepts a point ID or a point name on the target device (e.g. `action:/name#_state`), normalized to the point ID on save; optional in action mode (display / double check) |
| `items` | 1–50 command points in point mode; `rw_permission` must include `W`; `deviceAddressId` also accepts a point ID or a point name. Must be empty in action mode |
| `cancelAddressId` | Optional in point mode: the cancel point (ID or point name). When empty, a running task cannot be cancelled. Not needed in action mode (cancellation goes through `driver.Actioner`) |
| `timeoutMs` | Deadline counted from successful dispatch; 0 means the default 60000 (allowed range 1000–86400000) |

**Definition vs. run relationship**: a run snapshots the definition parameters (device, action/goal, points, timeout, name) at trigger time; editing or deleting the definition afterwards does not affect historical runs. Execution re-validates the **current** device state / point permissions / protocol capabilities, returning the matching error code on failure. `reExecute` replays the snapshot in the record (even if the definition was edited or deleted), also re-validating against the current configuration.

Run states: `PENDING` (queued) → `RUNNING` (dispatched, waiting for a terminal state) → `SUCCEEDED` / `FAILED` / `TIMEOUT` / `CANCELLED`.

Terminal-state mapping (identical in both modes): `SUCCEEDED` → success; `ABORTED` → failed; `CANCELED` → failed, unless the cancel request came from the gateway, in which case `CANCELLED`; `TIMEOUT` → timed out; `ACCEPTED`/`EXECUTING`/`CANCELING` → keep waiting.

Cancellation is a **request, not a guarantee**: in action mode a successful `robotTaskRun/cancel` only means the cancel request reached the driver — the run stays `RUNNING` with `lastState=CANCELING` until the robot reports a terminal state. The robot may ignore the cancel and eventually `SUCCEEDED`, or reply `CANCELED`/`ABORTED`. After a task times out you can still call cancel again; the request is re-sent using the stored `goalId` (the run status stays `TIMEOUT`).

Notes:

- **A successful dispatch is not the robot finishing** — look only at the run's `status` field. Both modes are gated by `control.enabled`, and action mode additionally requires the protocol to declare `Actions`;
- At most one `PENDING`/`RUNNING` run per target device (across all definitions and inline runs); a duplicate execution returns `43003`;
- Dispatch relies on the collector's live session; when the device is offline the run ends as `FAILED` (the message comes from the control service);
- In **action mode**, the driver returns `goalId` and stores it in the run detail; the gateway polls state every 2 seconds and writes feedback and results to `lastFeedbackJson` / `resultJson`. When a terminal state is reached while the driver is still fetching the result (`resultPending=true`), the run keeps waiting for the result before settling. After a gateway restart, action runs with a `goalId` resume polling (they are not automatically replayed); if the plugin process also restarted and lost the goal, the status query returns `UNKNOWN`, and `timeoutMs` is the final fallback;
- In **point mode**, status-point records must carry a source timestamp (the driver fills `ReadResult.TimestampMS`, as with ROS 2 Action status points); the gateway uses it to discard "old states collected before dispatch" so a previous task's result is never mistaken for the current one. Status points without a source timestamp cannot get this protection.

### 4.25 Flow Orchestration (Task Scheduling Engine)

A flow definition (`flow_def`) orchestrates multiple steps into a reusable flow; each execution creates a flow run (`flow_run`) and advances step by step. Thirteen step types are supported:

- `robot_task`: executes a robot task definition by `taskDefId` (asynchronous submit, tracked to a terminal state via the robot task run; failure / timeout / cancellation all fail the step); optional `config.goal` overrides the definition's goal (JSON object, string values support template variables);
- `write_point`: writes values to points on one device (through the control service; gated by `control.enabled`, protocol `Writable` and point write permission);
- `delay`: waits `durationMs` milliseconds;
- `wait_point`: waits for points to satisfy a DNF condition (`config.conditions.groups[].conditions[]`, `{addressId, op, values}`; AND within a group, OR across groups; comparison semantics match event trigger rules). Only collection records arriving after the step started count; stale samples (older than 3 collection intervals) or unavailable quality count as unsatisfied. Completes when matched, with output containing `matchedAtMs` and the sample snapshot; default timeout 5 minutes;
- `script`: runs `function run(ctx)` in a goja sandbox; `ctx` exposes `run` (run info), `params` (trigger parameters), `steps` (completed step outputs) and `log(...)`. A thrown exception fails the step; a returned object becomes the step output (non-object values go under `result`). Default timeout 2 seconds (also the script interrupt deadline); syntax is validated on save;
- `sub_flow`: calls another enabled flow definition (`config.flowId`, optional `params` JSON object, `wait` defaults to `true`). With `wait=true` the step stays `RUNNING` and polls via `externalRef` (the child run ID) until a terminal state: on success the output contains `flowRunId`, `context` and the child's `steps` (parent templates can reference `steps.<childStep>.steps.<stepId>`); on failure the child's failure reason is passed through. With `wait=false` the child is created and the step succeeds immediately. A flow cannot call itself or form cyclic calls (validated on save); cancelling / timing out the parent best-effort cancels the child; after restart the step resumes tracking via `externalRef`;
- `http`: performs one HTTP request (`method` defaults to GET; supports GET/POST/PUT/PATCH/DELETE/HEAD; `url` accepts only http/https; optional `headers`, `body`, `successStatus` status code array). By default 2xx is success; non-2xx or network errors fail the step; the response body is read up to 64 KiB and outputs `statusCode`, `body`, plus `json` when the body is valid JSON; default timeout 10 seconds;
- `notify`: sends a notification synchronously through alarm webhooks (`webhookId` empty = all enabled alarm webhooks; `title` is the notification target name, `content` required, `level` defaults to `warning`). The message uses the "flow notification" title and reuses the alarm webhook platform payload formats (DingTalk/WeCom/Feishu/custom); send failures fail the step (output contains `sent`/`failed`/`webhookIds`); default timeout 15 seconds;
- `condition` (condition branching): config `{"expr":"<template expression>"}`. The expression uses the same Go `text/template` syntax as parameter templates (`params` / `steps` / `run`), and the rendered result must be boolean text (`true`/`false`; `1`/`0`, `yes`/`no`, `on`/`off` also accepted), otherwise the step fails. True follows `next`; false follows the step-level `elseNext` (empty ends the flow successfully). The two paths may merge on the same step (sequential branch, no join needed; steps on the untaken path produce no records). `elseNext` is only valid on `condition` steps and still must satisfy acyclicity and full reachability; step output is `{"result": true|false}`. `condition` is not allowed inside `fork` branches (branches must stay a single linear path). Default timeout 2 seconds;
- `fork` / `join` (parallel branches): `fork` configures `{"branches":["<branch start step id>",...],"join":"<join step id>"}` and completes immediately, clearing the main cursor (`fork.next` must be empty); each branch starts at its start step and runs independently along `next` until it reaches the `join` step; steps may not overlap across branches, branches may not nest fork/join or configure `onFailure`. `join` configures `{"forkId":"<fork step id>","mode":"all|any"}` (`all` default): `all` continues only when every branch reaches the join — any branch failure fails the join and cancels the remaining running branches; `any` continues as soon as any branch arrives and cancels the rest, failing the join only if every branch failed. Branch step outputs merge into the flow context `steps` as usual; branch step records carry a `branchId` (`<forkId>#<index>`);
- `for_each` (batch iteration): config `{"flowId":"<child flow id>","items":<array or array template>,"params":{...},"parallel":1,"continueOnError":false}` starts one child flow run per `items` entry (up to 20 items, concurrency 1–8, default 1); child parameters are `params` (rendered from parent params) plus `item`/`index`/`total`. `items` can be a JSON array (strings inside support templates) or template text (e.g. JSON array output via the `json` function). Step output is `total`/`succeeded`/`failed`/`results[]` (each item has `index`/`flowRunId`/`status` and, for successful children, `steps`). By default any failed child fails the step; with `continueOnError=true` the remaining iterations continue and failures are only summarized in the output. Progress is stored in the step's `externalRef`; after a gateway restart tracking resumes; cancel/timeout best-effort cancels all children. Like `sub_flow`, `for_each` validates that the target flow exists and is enabled and rejects self-reference and cyclic calls.
- `action_goal` (native robot action): submits a goal directly to the device protocol action (`driver.Actioner`) without a pre-created task definition, reusing robot task run tracking to a terminal state. Config `{"deviceId":"<target device id>","actionName":"<action name>","goal":{...},"taskTimeoutMs":0,"statusAddressId":"","cancelAddressId":""}`; `goal` is optional (JSON object, string values support templates) — empty hands control to the driver goal template.

String fields in some step configs (`write_point`'s `value`, `robot_task`'s `goal`, `sub_flow`'s `params`, `http`'s `url`/`headers`/`body`, `notify`'s `title`/`content`/`level`, `condition`'s `expr`) support parameter templates: Go `text/template` syntax with variables `params` (trigger parameters), `steps` (completed step outputs, e.g. `steps.<stepId>.robotTaskRunId`) and `run` (current run info `id`/`flowId`/`flowName`/`source`/`operator`), plus a `json` function that serializes a value to a JSON string. Missing keys fail the step. Template syntax is validated when saving the definition; reference existence is checked at run time. When an event trigger rule starts a flow, the flow parameters automatically include `conditions` (a flat list of trigger-time conditions with `addressId`/`addressName`/`value`/`op`/`sampledAt`, etc.) and `values` (map of point ID / name to sample value), which templates can reference directly.

Steps are chained explicitly via `next` (empty ends the flow after the step succeeds; a `condition`'s false branch is specified by the step-level `elseNext`), and `onFailure` names the failure branch entry (the flow still ends as `FAILED` after the failure branch finishes). A definition may declare flow-level exclusive resources `resources` (string array) and `resourcePolicy` (`queue` default — wait in line / `reject` — fail immediately): all resource names are claimed atomically before a run enters `RUNNING` and released when it ends or is cancelled; a `PENDING` run's `message` is `等待资源: ...` while resources are held. Example definition:

```json
{
  "name": "CNC load/unload flow",
  "definition": {
    "resources": ["robot-a"],
    "resourcePolicy": "queue",
    "steps": [
      {"id": "load", "type": "robot_task", "config": {"taskDefId": "<task definition id>"},
       "next": "done_wait", "onFailure": "fault", "timeoutMs": 180000},
      {"id": "done_wait", "type": "wait_point",
       "config": {"conditions": {"groups": [{"conditions": [
         {"addressId": "<done bit id>", "op": "eq", "values": ["1"]}]}]}},
       "next": "allow", "timeoutMs": 600000},
      {"id": "allow", "type": "write_point",
       "config": {"deviceId": "<PLC device id>", "items": [{"deviceAddressId": "<continue bit id>", "value": "1"}]}},
      {"id": "fault", "type": "write_point",
       "config": {"deviceId": "<PLC device id>", "items": [{"deviceAddressId": "<fault bit id>", "value": "1"}]}}
    ]
  }
}
```

| Method | Path | Description |
| ------ | ---- | ----------- |
| POST | `/openApi/flowDef/create` | Create a flow definition (`name`/`description`/`status`/`definition`) |
| POST | `/openApi/flowDef/update` | Update a flow definition (full-object replacement, `id` required; `version` +1) |
| POST | `/openApi/flowDef/delete` | Delete a flow definition (`{"id":"..."}`; rejected when referenced by a trigger rule, schedule or alarm trigger; historical runs are kept) |
| GET | `/openApi/flowDef/page` | Flow definition paging (`page`/`size` required, `name`/`status` optional) |
| GET | `/openApi/flowDef/get?id=` | Flow definition detail (includes resolved `steps`, `resources`, `resourcePolicy` and `wait_point` condition point metadata `conditionAddresses`) |
| POST | `/openApi/flowRun/execute` | Execute a flow (`{"flowId":"...","params":{...}}`, write endpoint; disabled flows are rejected) |
| GET | `/openApi/flowRun/page` | Flow run paging (`page`/`size` required, `status`/`flowId`/`flowName` optional) |
| GET | `/openApi/flowRun/get?id=` | Flow run detail (includes `steps` step run records and the `definitionSteps` definition snapshot) |
| GET | `/openApi/flowRun/events?runId=` | Flow run state-transition events (optional `limit`, default 100, max 500) |
| POST | `/openApi/flowRun/cancel` | Cancel a run (`{"id":"<runId>"}`; running robot tasks are best-effort cancelled) |

Run states: `PENDING` / `RUNNING` / `SUCCEEDED` / `FAILED` / `CANCELLED`. Step run `status`: `RUNNING` / `SUCCEEDED` / `FAILED` / `CANCELLED`; asynchronous steps record their external handle in `externalRef` (`robot_task` = robot task run ID, `sub_flow` = child flow run ID).
After a gateway restart: `robot_task` / `sub_flow` steps resume tracking via `externalRef`, `wait_point` steps keep waiting for fresh samples, and all other in-flight steps fail and enter the failure branch; `PENDING` runs continue to be scheduled.

Event trigger rules can also launch flows: rule field `actionType` set to `flow` with `flowId` pointing to an enabled flow definition; a condition rising edge creates one flow run (`source=trigger`). A flow referenced by any trigger rule cannot be deleted (`44008`).

Built-in limits for parallel branches: step IDs are unique within a flow (`flow_step_run(run_id, step_id)` unique), at most 8 branches; `fork` and `join` must be paired one-to-one; branch steps do not support `onFailure` and cannot contain `condition`; nested fork/join inside branches is not supported yet.

### 4.26 Flow Schedules (cron)

Periodically start a flow definition on a 5-field cron expression (minute hour day-of-month month day-of-week, gateway local time): when due, a flow run is created with `source=cron` and `operator=<schedule name>`, merging `scheduleId` / `scheduleName` / `firedAt` into the flow parameters (overriding same-named keys in the schedule's params). Supports `*`, lists, ranges and steps (`*/5`, `a-b/n`); months/weekdays accept English abbreviations; Sunday is `0` or `7`; when both day-of-month and day-of-week are restricted, the classic cron "OR" semantics apply. Triggers missed while the gateway was down are not replayed; after restart the next trigger is computed from the current time.

| Method | Path | Description |
| ------ | ---- | ----------- |
| POST | `/openApi/flowSchedule/create` | Create a schedule (`name`/`description`/`flowId`/`cronExpr`/`params`/`status`) |
| POST | `/openApi/flowSchedule/update` | Update a schedule (full-object replacement, `id` required; last-fire info is kept) |
| POST | `/openApi/flowSchedule/delete` | Delete a schedule (`{"id":"..."}`; historical flow runs are kept) |
| GET | `/openApi/flowSchedule/page` | Schedule paging (`page`/`size` required, `name`/`flowId`/`status` optional) |
| GET | `/openApi/flowSchedule/get?id=` | Schedule detail (includes `nextFireAtMs` computed on the fly) |

Schedule responses include last-fire observability fields: `lastFiredAtMs` (scheduled fire time), `lastRunId`, `lastError`. A flow definition referenced by a schedule cannot be deleted (`44009`).

### 4.27 Flow Alarm Triggers

When an alarm event occurs (device / push channel offline, point quality, point threshold and recoveries), the configured filters start the specified flow run: the engine creates a run with `source=alarm` and `operator=<trigger name>`, merging `alarmId` / `alarmType` / `targetId` / `targetName` / `targetType` / `level` / `content` / `status` / `firstOccurTime` / `lastOccurTime` / `clearTime` / `occurredAt` plus `alarmTriggerId` / `alarmTriggerName` into the flow parameters (overriding same-named keys in `params`). `onStatus` takes `active` (alarm raised, default) / `cleared` (alarm recovered) / `any`; empty arrays for `alarmTypes` (`offline`/`quality`/`threshold`/`recover`), `targetTypes` (`device`/`channel`/`point`/`point_threshold`) and `levels` mean no restriction on that dimension. The engine only enqueues alarm events non-blockingly so the alarm state machine is never slowed down; CRUD changes hot-reload immediately.

| Method | Path | Description |
| ------ | ---- | ----------- |
| POST | `/openApi/flowAlarmTrigger/create` | Create an alarm trigger (`name`/`description`/`flowId`/`onStatus`/`alarmTypes`/`targetTypes`/`levels`/`params`/`status`) |
| POST | `/openApi/flowAlarmTrigger/update` | Update an alarm trigger (full-object replacement, `id` required; last-fire info is kept) |
| POST | `/openApi/flowAlarmTrigger/delete` | Delete an alarm trigger (`{"id":"..."}`; historical flow runs are kept) |
| GET | `/openApi/flowAlarmTrigger/page` | Alarm trigger paging (`page`/`size` required, `name`/`flowId`/`status` optional) |
| GET | `/openApi/flowAlarmTrigger/get?id=` | Alarm trigger detail |

Responses include last-fire observability fields: `lastFiredAtMs`, `lastRunId`, `lastError`. A flow definition referenced by an alarm trigger cannot be deleted (`44013`).

## 5. Error Code Reference

The error codes the public API may return are listed below (the complete list is in this section; other internal error codes never appear in public APIs):

| code | HTTP | Meaning | Recommended Action |
| ---- | ---- | ------- | ------------------ |
| `0` | 200 | Success | - |
| `70003` | 401 | Public API key is empty | The `X-Api-Key` header is missing; check the request construction |
| `70004` | 401 | Public API key invalid | Key is wrong or has been deleted; contact the administrator |
| `PARAM_ERROR` | 200 | Parameter validation failed | Fix the request parameters per msg (msg looks like `参数校验失败: size max`) |
| `40021` | 200 | LAN scan is not enabled | Ask the administrator to check `deviceScan.enabled` |
| `40022` | 200 | Another scan job is running | Wait for it to finish or cancel it first |
| `40023` | 200 | Scan job not found or expired | Start a new scan; jobs are kept for 10 minutes by default |
| `40024` | 200 | Protocol does not support LAN scan | Choose another protocol or install a plugin with scan support |
| `40025` | 200 | No scannable targets | Check the selected subnets and port |
| `40026` | 200 | Invalid scan parameters | Fix the protocol, subnet, port or options per msg |
| `40027` | 200 | Protocol does not support point scan | The protocol plugin does not declare point-scan capability |
| `40031` | 200 | Control writes are disabled | Ask the administrator to check `control.enabled` |
| `40032` | 200 | Protocol does not support control writes | The plugin does not declare `Writable`; read-only |
| `40033` | 200 | Point is not writable | `rw_permission` must be `W` or `RW` |
| `40034` | 200 | Point not found or not on this device | Check `deviceAddressId` and `deviceId` |
| `40035` | 200 | Device is not collecting or is offline | Retry after the device is online |
| `40036` | 200 | Invalid control write parameters | Fix per msg (duplicate point, >50 items, bad time format, …) |
| `40037` | 200 | Control write failed (link error, state unknown) | Read back / verify on site before retrying with a new `requestId` |
| `40038` | 200 | Control writes are too frequent | Back off per the device/point rate limit and retry |
| `40039` | 200 | The thing-model property bound to this point is read-only | The bound property's `access_mode` must be `W` or `RW`; change it or unbind, then retry |
| `40040` | 200 | The protocol does not support robot actions | The plugin does not declare `Actions`; use point mode or switch plugins |
| `43001` | 200 | Robot task not found | Check the task ID |
| `43002` | 200 | Task target device not found or disabled | Check `targetDeviceId` / `targetDeviceCode` and device status |
| `43003` | 200 | The target device already has an unfinished task | Wait for the current task to finish or cancel it first |
| `43004` | 200 | Invalid status/command point referenced by the task | The status point must be readable and the command points writable on the target device |
| `43005` | 200 | Invalid robot task parameters | Fix the type, timeout or point references per msg |
| `43006` | 200 | The task has no cancel point configured | A running task cannot be cancelled; wait or handle it on the device |
| `43007` | 200 | Task not found or already finished | Only `PENDING`/`RUNNING` tasks can be cancelled |
| `43008` | 200 | The target device's protocol does not support robot actions | The plugin does not declare `Actions`; use point mode or switch plugins |
| `43009` | 200 | Task name already exists | Task definition names are globally unique — choose another name |
| `43010` | 200 | Task definition not found | `taskDefId` does not exist or has been deleted |
| `43011` | 200 | Task definition is referenced by a flow | Remove the reference from the flow definition first |
| `44001` | 200 | Flow definition not found | `flowId` does not exist or has been deleted |
| `44002` | 200 | Flow name already exists | Flow names are globally unique — choose another name |
| `44003` | 200 | Flow is not enabled | The flow has `status=0`; enable it before executing |
| `44004` | 200 | Invalid flow parameters or definition | Fix the definition structure (step types, cyclic references, etc.) or parameters per msg |
| `44005` | 200 | Invalid flow step configuration | Check the devices, point write permissions or robot task definitions referenced by the step |
| `44006` | 200 | Flow run not found | Check the run ID |
| `44007` | 200 | Flow run not found or already finished | Only `PENDING`/`RUNNING` flow runs can be cancelled |
| `44008` | 200 | Flow is referenced by an event trigger rule | Edit or delete the trigger rule that references this flow first |
| `44009` | 200 | Flow is referenced by a schedule | Edit or delete the schedule that references this flow first |
| `44010` | 200 | Schedule not found | Check the schedule ID |
| `44011` | 200 | Schedule name already exists | Schedule names are globally unique — choose another name |
| `44012` | 200 | Invalid schedule parameters | Fix the cron expression, target flow or parameters per msg |
| `44013` | 200 | Flow is referenced by an alarm trigger | Edit or delete the alarm trigger that references this flow first |
| `44014` | 200 | Alarm trigger configuration not found | Check the trigger ID |
| `44015` | 200 | Alarm trigger configuration name already exists | Trigger names are globally unique — choose another name |
| `44016` | 200 | Invalid alarm trigger configuration | Fix the trigger timing, filter dimensions or parameters per msg |
| `44017` | 200 | Flow is referenced by another flow's sub-flow step | Remove it from the referencing flow (`sub_flow` / `for_each`) first, then delete |
| `44018` | 200 | Flow definition was modified by someone else | Re-fetch the flow definition and retry (optimistic-lock version conflict) |
| `10001` | 200 | Thing-model/property entry validation failed (per item) | Fix the name, enum value, length or count limit per `models[].errorMessage` |
| `41001` | 200 | Thing-model name already exists, or duplicate `code` in a batch (per item) | Model names are globally unique — rename, or fix the duplicate `code` |
| `41003` | 200 | Duplicate property identifier in a batch (per item) | The same `identifier` may appear only once per model per batch |
| `41002` | 200 | Thing model not found (per item) | It may already be deleted; treat it as deleted or check `code` |
| `41004` | 200 | Thing-model property not found (per item) | It may already be deleted; check `modelCode` and `identifier` |
| `41005` | 200 | Thing model is bound to a device, or its properties are bound to points (per item) | Unbind the device/points first, or keep the model |
| `41006` | 200 | Property is bound to a point and cannot be deleted (per item) | Unbind the point first, then delete |
| `41007` | 200 | Invalid thing-model code (per item) | Starts with a letter; letters, digits, `_`, `-`; ≤64 |
| `41008` | 200 | Invalid property identifier (per item) | Starts with a letter; letters, digits, `_`; ≤64 |
| `41010` | 200 | Invalid thing-model category format (per item) | Empty, or a code that starts with a lowercase letter, contains only lowercase letters/digits/`_`/`-`, and is ≤32 characters (built-in `sensor/meter/actuator/robot/plc/other` also valid) |
| `41018` | 200 | Property is bound to a point and cannot change data type or access mode (per item) | Unbind the point in the admin console first, then change `kind`/`accessMode` |
| `90001` | 200 | Plugin feature is not enabled | Ask the administrator to enable `plugin.enabled` |
| `90002` | 200 | No plugin files received | Check that the multipart field name is `files` |
| `90003` | 200 | Too many plugin files in one upload | Upload in batches per `maxBatch` |
| `90004` | 200 | Duplicate file names in the batch | A later file overwrites an earlier one; deduplicate and re-upload |
| `90005` | 200 | Plugin directory unavailable | Check the plugin directory permissions and disk |
| `90006` | 200 | Plugin install failed (per file) | Fix the file or platform mismatch per `errors[].reason` |
| `90007` | 200 | Plugin content checksum mismatch | Recompute and verify `X-Content-SHA256`, then re-upload |
| `-1` | 200 | System error | Retry later; if persistent, contact the administrator and check gateway logs |

## 6. FAQ

**Q: The request returns 401 but my key is correct?**
Troubleshooting order: ① Confirm the header name is `X-Api-Key` (HTTP header names are case-insensitive — `x-api-key` works too — but the header must be present); ② Confirm the key value matches the one issued — **the key value itself is case-sensitive**, beware of stray whitespace when copying; ③ Confirm the key has not been deleted or regenerated by the administrator. If it still fails, contact the administrator.

**Q: How do I read the current real-time value of an address?**
Read the collector engine's in-memory snapshot via **4.19 `/openApi/realtime/snapshot`** (device status plus each point's latest value, paginated), or subscribe via one of the gateway's push channels (e.g. MQTT) when you need a continuous stream.

**Q: How long until address configuration changes take effect?**
After the admin console modifies device/address configuration, the gateway hot-reloads it within about 10 seconds; subsequent queries return the latest configuration.
