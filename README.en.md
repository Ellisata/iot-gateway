# iot-gateway · Industrial IoT Data Gateway

English | [简体中文](README.md)

[![CI](https://github.com/Ellisata/iot-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/Ellisata/iot-gateway/actions/workflows/ci.yml) ![License](https://img.shields.io/badge/license-AGPL--3.0-blue)
[![Release](https://img.shields.io/github/v/tag/Ellisata/iot-gateway?label=release&sort=semver&color=green)](https://github.com/Ellisata/iot-gateway/releases) ![Go](https://img.shields.io/badge/go-1.26-00ADD8)

**Collecting PLC data on a factory PC usually means installing a runtime, a database and a pile of protocol drivers — then keeping them all alive.** iot-gateway replaces that with **one executable + a `plugins/` directory**: it polls PLCs and industrial devices on schedule and pushes the data to MQTT / TDengine / InfluxDB / IoTDB — no database, no runtime to install. Deploys as a Windows service, a Linux systemd unit or a Docker container.

<!-- Admin console tour GIF (Markdown sanitizes <video>; a GIF is the only directly playable form) -->
![Admin console](docs/images/demo.en.gif)

- **Single binary, zero external dependencies** — the frontend is embedded via `go:embed` and SQLite is pure Go (CGO-free); the binary plus `plugins/` is the whole system.
- **Process-isolated protocol drivers** — all 18 protocols run as separate `plugins/` processes: crashes restart with backoff, wedged processes are recycled, and replacing a binary hot-upgrades the driver without touching the gateway.
- **18 protocols out of the box** — Siemens S7, Mitsubishi MC, Omron FINS, Rockwell / Omron / FANUC CIP, Modbus RTU/TCP, OPC UA, DL/T 645 meters, IEC 104, ABB RWS and ROS 2.
- **Reliable delivery** — persistent local outbox with automatic replay, change-only push, zero-downtime config reload, and alarms on poll or channel failures.
- **Multiple outbound channels** — MQTT, HTTP, Kafka, TDengine, InfluxDB and IoTDB, with custom payload mapping for message-based channels.
- **Embedded web console & Open API** — a bilingual admin console for devices, points, protocols, channels, alarms, logs and flows; `/openApi/*` for MES / ERP integration.

## Try it in 5 minutes

> 🌐 **Live demo**: <https://iot-gateway-demo.edwining.com/admin/dashboard> — account `admin / hand@123`; try it without deploying anything. Please do not enter real business data into the demo.

1. **Download** the release for your platform from [Gitee Releases](https://gitee.com/wang4856304/iot-gateway/releases) or [GitHub Releases](https://github.com/Ellisata/iot-gateway/releases) (Windows amd64, Linux amd64 / arm64).
2. **Extract** and keep the `iot-gateway` binary and the `plugins/` directory **side by side**.
3. **Run** `./iot-gateway` (on Windows, double-click `iot-gateway.exe`).
4. **Open the console** at `http://<host-ip>:9082/admin` — default account `admin / hand@123`; **change it immediately after the first login**. Add a device under Device Objects to see data, and an MQTT / TDengine / InfluxDB channel under Channel Management to push it downstream.

> ⚠️ With `plugins/` missing or empty the gateway still starts and lets you log in, but **it cannot collect a single point**. Release bundles ship with the plugins — do not copy the binary alone.
>
> No PLC at hand? Use the fake PLCs in [`backend/cmd/loadtest`](backend/cmd/loadtest/README.en.md) to exercise the full acquisition chain.

**Scope**: small/medium production lines, single-node installs, Windows industrial PCs; Siemens, Mitsubishi, Omron, Rockwell, OPC UA, DL/T 645 meters, IEC 60870-5-104 substations/RTUs, ABB / FANUC / ROS 2 robots. Not yet covered: IEC 61850 / BACnet / CAN, RabbitMQ / MySQL / PostgreSQL downstreams, clustering / HA, visual dashboards (issues welcome).

## Features

- **Multi-protocol acquisition**: 18 protocol/transport drivers with batch register reads and configurable byte/word order; protocol implementations live entirely in out-of-process plugins loaded automatically from `plugins/`, no gateway rebuild needed.
- **Reliable acquisition and push**: worker-pool scheduling, config hot reload; device-grouped batch dispatch, offline outbox replay, change-only push; automatic alarms on poll failures and channel disconnections.
- **Multiple outbound channels**: `mqtt` / `http` / `kafka` / `tdengine-v3` / `influxdb-v3` / `iotdb-v2`, with multiple instances per type; message-based channels support custom mapping payloads.
- **MQTT subscription into time-series databases**: subscribe to JSON messages on an external MQTT broker, map them into collection records via the built-in DSL or a JS script, and write them to TDengine / InfluxDB / IoTDB.
- **Industrial device collaboration & task scheduling**: robot task management (action / point modes, run snapshots and replay) plus a flow orchestration engine (13 step types, parallel branches, batch sub-flows, DAG canvas), triggered by event rules, cron schedules and alarms — taking the gateway beyond data collection into device collaboration. See [change notes](docs/robot-task-scheduling.md).
- **Web admin console & Open API**: device objects, device points, protocols, channels, subscriptions, alarms, logs and API keys — bilingual (EN/中文); `/openApi/*` for MES / ERP integration. Registerable as a Windows service or Linux systemd unit with auto-start and crash restart.

## Architecture

```
PLC / device ─▶ collector (worker pool / hot reload) ─RPC─▶ plugins/iot-driver-* (out-of-process)
                    │
                    ├──▶ push ──▶ MQTT / TDengine / InfluxDB / IoTDB
                    │        └─offline─▶ SQLite outbox (replay on recovery)
                    └──▶ alarms · web console (/admin) · Open API (/openApi)
```

> Protocol drivers run in **separate processes** (the `iot-driver-*` binaries under `plugins/`) and are invoked over RPC, adding one inter-process round-trip per read/write. No protocol implementation lives inside the binary.

## Supported Protocols

18 protocol names in total, **all provided by out-of-process plugins under `plugins/`** (protocol names and type scopes are unchanged, so **existing device configs, `iot_protocol` rows and frontend forms need no migration**):

| Protocol | Transport | Providing plugin |
|---|---|---|
| `ModBus.RTU` / `ModBus.TCP` | Serial / Ethernet | `iot-driver-modbus` |
| `Siemens.S7` | Ethernet | `iot-driver-s7` |
| `Mitsubishi.MC.TCP` / `.Serial` | Ethernet / Serial | `iot-driver-mitsubishi` |
| `Omron.FINS.UDP` / `.TCP` / `.Serial` / `.HostLinkTCP` | UDP / TCP / Serial | `iot-driver-fins` |
| `Omron.CIP` / `Rockwell.CIP` / `FANUC.CIP` | EtherNet/IP | respective `iot-driver-*` |
| `OPC.UA` | Ethernet | `iot-driver-opcua` |
| `ABB.RWS` | Ethernet (HTTP/HTTPS) | `iot-driver-abb` |
| `DLT645.Serial` / `DLT645.TCP` | Serial (RS-485/232) / Ethernet | `iot-driver-dlt645` |
| `IEC104` | Ethernet (TCP 2404) | `iot-driver-iec104` |
| `ROS2.Bridge` | rosbridge WebSocket (TCP 9090) | `iot-driver-ros2` |

> Address syntax, device/point scanning and control writes for ABB.RWS, DL/T 645, IEC 104, FANUC.CIP and ROS 2 are documented in [Detailed notes](docs/details.en.md#protocol-specific-notes).

## MQTT Subscription into Time-Series Databases

Subscribe to JSON messages on an external MQTT broker, map them into records identical to locally collected ones, and funnel them into the same **TDengine / InfluxDB / IoTDB**. Ideal when devices or third-party platforms already publish data over MQTT.

- Each subscription configures its own connection, topics (wildcards and multiple topics supported), QoS and authentication; test the connection and preview the mapping against a sample message before saving.
- Parsers are either the built-in mapping DSL or a goja script; parser-only changes **swap in place without reconnecting MQTT**.
- Records go only to time-series channels (never back to MQTT, avoiding self-excitation) and reuse the push engine's batching, outbox and replay.
- Full mapping rules, `transform` operators and device/point metadata indexing are in [Detailed notes](docs/details.en.md#mqtt-subscription-details).

## Quick Start

**Prerequisites**: Go ≥ 1.26 and Node.js ≥ 22 (only needed for development/building; running in production needs only the binary).

### Development mode (split frontend/backend)

```bash
cd backend && go run .                       # Terminal 1: backend on 9082
cd frontend && npm install && npm run dev    # Terminal 2: frontend on 4000
```

Open `http://localhost:4000` (Vite proxies to 9082); VS Code users can run the `dev` task.

### Production build (single binary)

```bash
build.bat           # Windows: Linux amd64/arm64/arm32 + Windows
build.bat windows   # Windows only
```

Artifacts are `backend/iot-gateway(.exe)` plus a same-layer plugin directory (`backend/plugins-windows/`, …). **Both must be copied together**; rename the platform directory to `plugins/` next to the executable, then run `./iot-gateway` (console at `http://<host-ip>:9082/admin`).

> The binary contains **no protocol implementation**; package releases with `release.sh`. For plugin packaging, rebuilding a single plugin or adding a protocol, see [Detailed notes](docs/details.en.md#plugin-packaging).

### Service deployment (auto-start on boot)

Windows: run `install.bat` / `uninstall.bat [--purge]` as administrator. Linux: `sudo ./install.sh` / `sudo ./uninstall.sh [--purge]`. Default dirs: Windows `%ProgramFiles%\iot-gateway`, Linux `/opt/iot-gateway`; `data/` and `log/` are written there, and `--purge` also deletes data on uninstall.

### Docker Compose

```bash
docker compose up -d --build    # build and start in background; logs -f to follow, down to stop
```

Console at `http://<host-ip>:9082/admin`; `./data` and `./log` are mounted into the container. **Do not bind-mount `plugins/`** — the image already contains every plugin, and mounting an empty host directory masks them.

> The first start seeds an `admin` account with password `hand@123`; **change it immediately** in production and avoid exposing `/admin` directly to the internet. Hardening advice in [SECURITY.md](SECURITY.md).

## Upgrade Notes (breaking change)

With all protocol drivers moved out of process, the **binary and the `plugins/` directory are released and replaced as a pair**: their `driversdk.APIVersion` must match (a mismatch is rejected at handshake time). The current v1.0.0 depends on SDK v0.9.0 and official drivers v0.8.0 with wire `APIVersion` 6 (unchanged in this release, so v0.9.0 plugins need no rebuild); within the same `APIVersion`, swapping the binary and `plugins/` back as a pair rolls back cleanly. See [Version compatibility](docs/version-compatibility.md) for the pairing matrix and [Detailed notes](docs/details.en.md#upgrade-notes-full) for the details.

## Open API

External systems call these endpoints with a key created under "API Keys" (header `X-Api-Key`), covering device / point queries, alarm details, realtime snapshots, control writes, config sync, device scan, robot tasks and flow orchestration; the full contract, version history and error-code reference are in the [Public API documentation](backend/docs/openApi.md) (the gateway also serves an online copy at `/openApiSecret/doc` from the API Keys page).

## Configuration

Configuration lives in `backend/default.yaml` (`APP_ENV=dev|prod` switches overrides), covering the port, JWT secret, SQLite path, plugin switches and `push.changeOnly`. Full options with comments: [Detailed notes](docs/details.en.md#configuration).

## Project Layout

`backend/` (Go backend: acquisition, plugin host, push, subscribe, HTTP layers; frontend embedded via `go:embed`) · `frontend/` (Vue 3 admin frontend) · `docs/` (usage docs). Tech stack: Go 1.26 + Gin + GORM · SQLite (pure Go, CGO-free) · Vue 3 + Vite · single-binary deployment.

## Documentation

| Document | Contents |
|---|---|
| [Detailed notes](docs/details.en.md) | Protocol-specific notes, plugin loading and packaging, MQTT subscription rules, upgrade details, license FAQ |
| [Robot tasks & scheduling](docs/robot-task-scheduling.md) (中文) | Change notes: robot task definitions/runs, flow orchestration, triggers and schedules, compatibility |
| [Driver plugin guide](docs/driver-plugins.md) (中文) | Developing, lifecycle, security and troubleshooting for out-of-process plugins — required reading before adding a protocol |
| [Driver SDK](https://github.com/Ellisata/iot-gateway-sdk) | Apache-2.0 SDK for third-party and proprietary drivers |
| [Version compatibility](docs/version-compatibility.md) (中文) | Release pairing matrix for gateway / official drivers / SDK, and upgrade/rollback rules |
| [Engineering specs](backend/specs/README.md) (中文) | Layering, directory layout, coding standards |
| [Push payload contract](backend/specs/push-payload.en.md) · [Parser spec](backend/specs/parser-plugins.md) (中文) | Field semantics for pushed data; mapping DSL / goja script contract |
| [Public API documentation](backend/docs/openApi.md) (中文) | `/openApi/*` contract, version history and error-code reference (incl. robot tasks and flow orchestration) |
| [Capacity load-test report](backend/cmd/loadtest/README.en.md) | Per-protocol device/point capacity and tuning advice |
| [Security](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md) | Vulnerability reporting, issues/PRs, release history |

> Full documentation index: [docs/](docs/README.md).

## Contributing & Community

Bug reports, documentation, new protocol drivers and push channels are all welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Please do not open public issues for security vulnerabilities; see [SECURITY.md](SECURITY.md).

- **Issues**: [GitHub](https://github.com/Ellisata/iot-gateway/issues) / [Gitee](https://gitee.com/wang4856304/iot-gateway/issues) — either is fine, both are monitored.
- **WeChat / Email**: scan the QR code to add the author, or email `15289288565@163.com`.

<img src="docs/images/wechat.png" width="240" alt="Author WeChat QR code" />

## License

- Gateway core and official drivers: [AGPL-3.0](LICENSE); driver SDK: [Apache-2.0](https://github.com/Ellisata/iot-gateway-sdk).
- Internal deployment and integration with your own systems via Open API / MQTT require **no source disclosure**; modified versions that are conveyed or offered as a network service must release source under AGPL.
- OEM / closed-source delivery is available under a commercial license.

Full FAQ, the closed-source driver boundary and commercial licensing: [Detailed notes](docs/details.en.md#license--faq) and [LICENSING.md](LICENSING.md). External contributions are licensed under [CLA.md](CLA.md).
