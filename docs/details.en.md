# Detailed Notes

> Details demoted from the [README](../README.en.md): protocol-specific notes, plugin loading and packaging, MQTT subscription rules, upgrade notes and the license FAQ. ([中文](details.md))

## Protocol-specific notes

> Protocol names and type scopes are unchanged from previous releases, so existing device configs, `iot_protocol` rows and frontend forms need no migration.

### ABB.RWS

Polls ABB's **Robot Web Services** REST API for IO signals, RAPID variables, controller panel state, joint/cartesian pose and system information. It auto-detects RWS 1.0 (IRC5/RW6, Digest auth) and RWS 2.0 (OmniCore/RW7, Basic auth). Address syntax lives in the plugin source, e.g. `signal:Local/DRV_1/DI1`, `rapid:T_ROB1/Mod1/nTest`, `panel:ctrlstate`, `motion:ROB_1/joint/rax_1`, `system:rwversion`.

### DL/T 645

`DLT645.Serial` / `DLT645.TCP` collect DL/T 645-2007 and 1997 multifunction electricity meters (voltage, current, power, power factor, energy, meter status words) over RS-485 or through a serial server / DTU. A point address *is* the **data identifier**: the built-in dictionary covers common items such as A-phase voltage `02010100` and total combined active energy `00000000`, while vendor-private identifiers are declared explicitly as `DI:bytes:decimals[:flags]` (e.g. `12345678:2:0:s`). Byte length, decimal places and sign come from the data identifier itself rather than from the type dropdown — the dropdown only selects the output form. For TCP, `host` is the serial server's address and `port` its transparent port.

### IEC 60870-5-104

`IEC104` runs as a master (client), connects to the station's port 2404, completes the STARTDT handshake, sends a general interrogation and keeps consuming interrogation responses plus spontaneous/cyclic reports, maintaining a per-information-object-address (IOA) snapshot that the collector polls.

- A point address **is** the IOA (decimal or `0x` hex, range 0..16777215; 0 is reserved for station-level general interrogation and is not writable). On the read path the point type only selects the output form — decoding follows the ASDU type sent by the station; missing points are reported via quality codes and only link-level failures trigger a reconnect.
- **Device scan** probes port 2404 and accepts a station after the STARTDT handshake; **point scan** runs one general interrogation and lists the IOAs that appear in the responses.
- **Control writes** support single commands (`C_SC_NA_1`), double commands (`C_DC_NA_1`) and normalized/scaled/short-float setpoints (`C_SE_NA/NB/NC_1`): `bool` points map to single commands, `int`/`float` to setpoints, and the extended types `DoubleCommand` / `SetpointNormalized` / `SetpointScaled` / `SetpointFloat` disambiguate per point; the device-level `commandMode` selects direct execute or select-before-operate (`select`). Writes additionally require the gateway's `control.enabled` and a point `rw_permission` containing `W`.

### FANUC.CIP

Polls FANUC robots' numeric registers R[] over EtherNet/IP (CIP explicit messaging) — integer object 0x6B, real object 0x6C — with **read and write** support. The vendor ID 591 is verified via ListIdentity before connecting. Contiguous points of the same class (gap ≤16) are merged into block reads (`Get_Attribute_All`, 100 registers per request by default, max 124; set 1 to disable); on rejection or shifted data the driver falls back to single reads and pauses block reads for 5 minutes. Position registers (PR/CURPOS), DI/DO/GI/GO and string registers (SR) are not supported yet.

### ROS 2 Bridge

`ROS2.Bridge` collects message fields by subscribing to topics over the robot's **rosbridge** WebSocket (default `ws://<host>:9090`); traffic is TCP, so DDS multicast reachability is not required. A point address is `topic#field.path` (for example `/joint_states#position[0]`), with nested objects and arrays expanded by their actual length.

- **Topic config**: one line per topic as `topic|type|qos|depth|throttleMs|stampField|maxBytes|staleMs`, where the last seven fields are optional. `stampField` defaults to `header.stamp` and writes the message header's source time into the collected record (falling back to arrival time when absent; `none` disables it); `maxBytes` caps a single message for that topic and drops larger frames before decoding, so point clouds or images cannot slow collection; `staleMs` overrides the device-level freshness window (0 disables the expiry check for low-rate and latched/one-shot topics).
- **Stale data**: a topic silent beyond its freshness window reports `QualityBadStale` (quality code 4, automatically back to good once messages resume), repeated at the window cadence so point-quality alarms can debounce.
- **Read topic list from the device**: the device configuration card provides a "Read topic list from device" button that calls `/rosapi/topics` through the plugin using the form's current rosbridge URL and writes each topic present on the device back as `topic|type` lines (confirming before overwriting non-empty content); backed by the optional plugin capability `Meta.Protocols[].TopicList` + `listTopics` (official drivers v0.8.0 and later).
- **Device scan** probes rosbridge endpoints per host (WebSocket connect plus a `/rosapi/topics` response) and only finds robots with rosbridge enabled; **point scan** temporarily subscribes to each topic, samples one message and expands its JSON fields into `topic#field.path` points.
- **Control writes** have two paths: `controlTopic` merges single point writes into the control frame template and publishes the whole frame (with an optional watchdog and safe frame), while `controlServices` maps one-shot commands such as emergency stop, mode switching and task triggers to ROS 2 Service calls (`service:/name[#arg.path]`, request/response with an explicit accept or reject). Writes still require the gateway's `control.enabled` and a point `rw_permission` containing `W`.

## Plugin directory and loading

- Each plugin builds to `iot-driver-<dir-name>` (plus `.exe` on Windows) and lives in the `plugins/` directory **next to the executable**.
- The gateway scans it using `plugin.dir` (default `plugins`; an empty or relative path resolves **relative to the executable's directory**, not the working directory) and `plugin.glob` (default `iot-driver-*`). Plugins are **loaded at startup, and ones added while running are picked up automatically**.
- `plugin.enabled` **ships as `true`**: all protocols come from plugins, so turning it off means the gateway supports **no protocol at all** (devices are skipped silently with a single WARN line).
- Plugin sources live in the standalone [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers) repository: `drivers.version` pins the driver tag and `drivers.txt` lists the drivers to ship; `build.sh` / `release.sh` / `backend/Dockerfile` fetch their sources with `go get` and cross-compile them into the release archive (**if not a single plugin is installed, the build fails** — it never produces a protocol-less package).
- Loading a plugin means **executing the programs in that directory with the gateway's own OS privileges** — plugins are trusted code, not sandboxed. Ensure the directory is writable only by administrators; see [SECURITY.md](../SECURITY.md).

### Capacity and tuning

For measured per-protocol capacity (devices × points) and tuning advice, see the [capacity load-test report](../backend/cmd/loadtest/README.en.md). Since 2026-09 every measurement there is taken on the **plugin build** (each read/write costs one gateway ↔ plugin RPC round-trip, and the readings already include it), covering 7 protocols across scan 1000/200/100ms × RTT 0/10/20ms, plus a dedicated DL/T 645 section (`ABB.RWS` was not part of this benchmark); the frame-count model and tuning conclusions are in the [capacity testing findings](../backend/specs/capacity-testing.en.md).

## Driver SDK (Apache-2.0)

Third parties can build protocol plugins — including proprietary ones — with the standalone [`iot-gateway-sdk`](https://github.com/Ellisata/iot-gateway-sdk) repository. The SDK is Apache-2.0, has zero third-party dependencies and does not import the gateway core; a driver runs as a separate process and talks to the gateway over the wire protocol, so a closed-source driver is not an AGPL derivative work. The twelve official drivers live in the [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers) repository and stay AGPL-3.0. This repository depends on them by version (`backend/go.mod` for the SDK and testkit, `drivers.version` for the drivers) without vendoring their source; see [LICENSING.md](../LICENSING.md) for the boundary.

## MQTT subscription details

Subscribes to JSON messages on an external MQTT broker, maps them into records identical to locally collected ones, and writes them to enabled **TDengine / InfluxDB / IoTDB** channels.

```
External device / platform ──MQTT──▶ Broker ──subscribe──▶ subscription engine (JSON → record) ──▶ push engine ──▶ TDengine / InfluxDB
```

- **Time-series channels only**: records are delivered only to `tdengine-v3` / `influxdb-v3` / `iotdb-v2`, **never to plain channels such as MQTT** — delivering back to MQTT would self-excite when the subscribed topic is also a publish topic. Converted records reuse the push channels' batching, offline outbox cache and replay.
- **Each subscription has its own connection**: broker / port / client ID / username & password / topic (`+` and `#` wildcards supported; multiple topics separated by commas share the mapping and QoS) / QoS `0`–`2` are configured per subscription. Before saving you can **test the connection** and **preview** the mapping against a sample message (neither is persisted).
- **Parsers**: each subscription uses either the built-in mapping DSL or a JS script. The script runs `function parse(msg, ctx)` under goja for payloads the DSL cannot express (per-message 1–500 ms timeout with VM rebuild; no file, network or `require` access) and is edited in the console's parser editor. Saving parser-only changes **swaps the parser in place without reconnecting MQTT**. Contract: [parser-plugins.md](../backend/specs/parser-plugins.md), authoring guide: [parser-scripts.md](../backend/docs/parser-scripts.md).
- **Mapping rules**: `root` selects the value root (default `$`; a top-level array is split into one record per element automatically, or write `$.data[*]` explicitly); target fields are a whitelist of collection-record fields (device ID / device name / point ID / point description / value / kind / quality, etc. — unknown fields are rejected on save); each field supports `path` (JSON path), `const` (fixed value), `template` (string interpolation) and `map` (value translation for external type and quality codes), plus an optional `transform` operator chain (`scale` / `round` / `trim` / `default` / `hexDecode` / `base64Decode` / `bitfield` / `regex`); `topicPattern` extracts named segments from the topic (with `source: "topic"`), `fanout` expands one message into multiple point records, and `filter` holds implicit-AND conditions (`eq` / `neq` / `gt` / `gte` / `lt` / `lte` / `contains` / `in` / `notin` / `exists` / `notexists`).
- **Collection time**: a timestamp carried by the message can be mapped to `collectedAt` (epoch seconds / milliseconds / microseconds / nanoseconds and common date formats, normalized to local time at millisecond precision). When absent or unrecognized, the batch arrival time is used.
- **Device / point metadata**: the time-series database stores only IDs and values, so devices and points seen in subscribed messages are asynchronously indexed by the natural key `(deviceId, deviceAddressId)` on the "Subscription Devices & Points" page (no sampled values), for name-based lookup and later analytics. The page also supports manual maintenance: create / edit / Excel import (with per-row errors) / template download; a source column distinguishes "auto" from "manual", manual rows are never overwritten by later automatic indexing, and they can be batch-deleted (≤200, manual rows only) or restored to "auto".
- Subscription configs are checksum-compared and hot-reloaded every 10 seconds, so create / update / delete / enable / disable needs **no gateway restart**. The runtime status view shows each subscription's connection state, message / record / skipped / dropped / error counts and last error.

## Plugin packaging

Plugins are **never compiled one by one by hand** — every build entry point reads `drivers.txt` (the driver directory names to ship) and `drivers.version` (the driver repository tag) at the repo root, fetches the published driver sources with `go get`, and **the directory name is the artifact name**:

- Each line of `drivers.txt` is one driver directory, installed as `iot-driver-<directory name>` (with an `.exe` suffix on Windows).
- They are compiled with the **same** `GOOS` / `GOARCH` / `GOARM` environment as the main binary. A plugin whose architecture does not match the host will not stop the gateway from starting, but that plugin is silently skipped — the symptom is "the device is configured but no value is ever collected".
- **If not a single plugin is installed, the build fails outright** — a release without any protocol is never produced.

| Entry point | Runs on | Output |
|---|---|---|
| `build.bat` / `build.sh` | Windows / Linux·macOS | `backend/iot-gateway(.exe)` + `backend/plugins-<platform>/` (same layer as the binary) |
| `backend/package.bat` | Windows | The same, for all four platforms at once (`plugins-linux/`, `plugins-linux-arm64/`, `plugins-linux-arm/`, `plugins-windows/`) |
| `release.sh` / `release.bat` | Linux·macOS / Git Bash, Windows cmd | `*.zip` / `*.tar.gz` under `release/`, containing exactly two layers: `iot-gateway(.exe)` + `plugins/` |
| `backend/Dockerfile` | Container (multi-stage build) | `/app/plugins/` inside the image, shipped with every plugin already built in |

**To rebuild a single plugin** (you changed one protocol, or you want to verify locally), `go build` it inside a driver repository checkout:

```bash
cd ../iot-gateway-drivers        # git clone https://github.com/Ellisata/iot-gateway-drivers
go build -o ../iot-gateway/backend/plugins/iot-driver-modbus ./modbus   # .exe on Windows
```

To reproduce exactly what a release ships, `go get` the driver at `drivers.version` in a throwaway module and `go build -o` it (that is exactly what `build_plugins` in `build.sh` does).

**To add a protocol**, create one top-level directory in the [`iot-gateway-drivers`](https://github.com/Ellisata/iot-gateway-drivers) repository and add one line to `drivers.txt` here — **no build logic changes**; the next build installs it. The only constraint: **directory name = artifact name, and it must be unique and non-nested** (hence `omroncip` / `rockwellcip` rather than `omron/cip`).

> The `-<platform>` suffix on locally built directories (`plugins-windows/`, …) exists to keep the four platforms' identically named artifacts from overwriting one another — mixing them in a single directory overwrites files with the wrong architecture, and **the overwrite fails silently**. At deploy time rename the directory for your platform to `plugins/` and put it next to the executable; `release.sh` already does this for you.

## Upgrade notes (full)

With all protocol drivers moved out of process, the **binary and the `plugins/` directory are built, tested and released as a pair**:

- **Official support is pair-for-pair replacement**: on upgrade, swap the **binary and the `plugins/` directory together** — never just one of them.
- **There is exactly one technical gate**: a plugin's `driversdk.APIVersion` must equal the one the gateway was built against; a mismatch is rejected at handshake time, never silently misparsed. **Within the same `APIVersion`** the two halves can technically be mixed, but that is not an officially paired combination; **across `APIVersion`** the mix cannot work.
- **Wire `APIVersion` is 6 from v0.9.0**: v0.8.6 / v0.8.7 plugins (`APIVersion` 5) cannot load on v0.9.0 and vice versa, so upgrading to v0.9.0 requires replacing the binary and `plugins/` together. SDK v0.7.1 adds source timestamps, event push and the stale quality subcode; the official drivers are v0.7.0.
- **v1.0.0 keeps wire `APIVersion` at 6**: it depends on SDK v0.9.0 and official drivers v0.8.0; this release only adds optional capabilities (ROS 2 form topic list via `TopicList` / `listTopics`, the `driver.Actioner` action interface and ROS 2 `actions` config) without changing the existing wire protocol, so v0.9.0 plugins load without rebuilding.
- **Rollback**: swap the old binary and old `plugins/` back as a pair to return to the old software; database migrations are append-only (tables added by the newer version are unused by the older one), and running `iot-gateway backup create` before rolling back across major versions is recommended.
- **Protocol names are unchanged**: the 12 pre-existing protocol names and type scopes keep their values, so **existing device configs, `iot_protocol` rows and frontend forms need no migration** (`ABB.RWS` and `DLT645.Serial`/`DLT645.TCP` are newly added and only affect new devices).

The full version model, official release pairing matrix and upgrade rules are in [Version compatibility](version-compatibility.md).

**Docker deployment note**: the previous `./plugins:/app/plugins:ro` bind mount in `docker-compose.yml` would **mask the plugins built into the image** (an empty host directory means no protocols at all), so it is now commented out. If you really need to mount plugins at runtime (canary / hot upgrade), **copy the release archive's `plugins/` contents into the host directory first**, then mount it read-only.

## Configuration

Configuration lives in `backend/default.yaml`; `APP_ENV=dev|prod` switches to `dev.yaml` / `prod.yaml` overrides. Key options:

```yaml
server:
  port: 9082          # HTTP service port
jwt:
  secret: ""          # JWT signing secret: if empty, a random ephemeral secret is generated
                      # per start (sessions don't survive restarts). In production set a
                      # fixed one, preferably via IOT_GATEWAY_JWT_SECRET.
  expireHour: 24      # Login token validity
log:
  level: INFO         # Log level
  maxSizeMB: 10       # Log rotation size
  maxDays: 30         # Log retention days
sqlite:
  path: data/iot-gateway.db   # SQLite data file path
plugin:
  enabled: true       # Master switch for out-of-process plugins: ships as true — every protocol
                      # comes from a plugin, so disabling it means no protocols at all. Loading
                      # plugins = running programs in plugins/ with the gateway's own OS
                      # privileges (trusted code, not sandboxed).
  dir: plugins        # Plugin directory; an empty or relative path resolves relative to the
                      # executable's directory, not the working directory
push:
  changeOnly: true    # Push only on change: skip points whose value and quality code are
                      # unchanged since the last delivery. The first round after startup, or
                      # after a channel is added/reconfigured, is always a full snapshot.
                      # Set false when downstream expects periodic heartbeats.
```

## License & FAQ

This project is open-sourced under the [GNU AGPL-3.0](../LICENSE). The FAQ below helps you quickly assess your use case (a friendly explanation only, not legal advice):

**Q1: I deploy it inside my own company (collecting data from our own production lines). Do I have to open-source my code?**

No. AGPL's source-disclosure obligations are triggered only when you **convey** the software or **offer it as a network service to others**. Internal use of an unmodified version, without serving external users, requires no source disclosure at all.

**Q2: I integrate my own systems (MES, ERP, dashboards) via the Open API / MQTT. Do those have to be AGPL-licensed?**

No. Your systems talk to this gateway over network interfaces — that's data exchange between independent programs. Your business code is not a derivative work of this project and is not bound by AGPL.

**Q3: When must I release source code?**

If you modify this project and then either ① **convey** the modified version to others (including bundling it for sale or shipping it with hardware), or ② **offer the modified version as a network service to users** (including deploying it for third parties). In either case you must provide the complete corresponding source code under AGPL-3.0 to the relevant recipients.

**Q4: Can I develop a closed-source protocol driver / push channel for this project?**

- A driver or channel compiled into the gateway binary is a derivative work and must be released under AGPL-3.0.
- A **separate process** interacting with the gateway over the network (a standalone collector, a standalone push agent, etc.) is not bound by it.
- Contributions of self-built drivers / channels under AGPL-3.0 are very welcome — see [CONTRIBUTING.md](../CONTRIBUTING.md). The project's registry + interface plugin design keeps integration cheap.

**Q5: Does AGPL cover the data the gateway collects and pushes?**

No. The data belongs to its owner. AGPL governs the software and its derivative works only — it never "infects" the data collected, transported or stored.

**Q6: I'm a hardware / gateway vendor and want to embed this project in a product I sell. Is that allowed?**

Yes, via either path: ① comply with AGPL-3.0 by providing the complete corresponding source code to buyers; or ② contact us to purchase a **commercial license** exempting you from AGPL obligations, supporting closed-source OEM embedding.

**Q7: How do I get a closed-source / OEM / dual license?**

Contact `<15289288565@163.com>` with your use case (OEM embedding, SaaS, derivative delivery, etc.) and we'll provide a commercial license.

---

- External contributions are licensed to the maintainer under [CLA.md](../CLA.md) and released with the project under AGPL-3.0; the commercial-edition repository stays separate from this one.
- For open-source inquiries and commercial licensing, contact: `<15289288565@163.com>`
