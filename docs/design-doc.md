# Project Charter: Thermalright Digital LCD Controller

**Status:** Draft
**Author:** Bryan Cuellar
**Target Hardware:** Thermalright Phantom Spirit 120 Digital EVO
**Target OS:** CachyOS (Arch Linux Base)
**Language:** Go

--- 

## 1. Problem and context
The existing controller for the Thermalright Phantom Spirit 120 Digital EVO is writenn in python and relies on `numpy`, `psutil`, GPU helper libraries, and `pyinstaller` to run as a background `systemd` service. For a lightweight daemon that reads system sensors and writes small USB HID reports, maintaining a Python environment and packaging/runtime overhead adds unnecessary friction. 

## 2. Goals and Non-Goals

### Goals (v1)
* **Single Native Binary:** Compile cleanly with Go into a standalone executable.
* **Non-Blocking Hardware Loop:** Poll telemetry on a timer, react to config updates, and send USB HID reports cleanly using goroutines and channels.
* **Live Config Reload:** Pick up configuration changes (metrics, units, colors, intervals) without restarting the `systemd` service.
* **Resilient Service Lifecycle:** Run reliably under `systemd`, handle `SIGINT`/`SIGTERM`, and recover automatically from USB resets or suspend/resume.
* **Non-Root Operation:** Work for a normal user or service account via `udev` rules and proper sensor file permissions.

### Non-Goals
* **No Desktop GUI in v1:** Avoid GUI toolkits and desktop dependencies in the daemon; a separate TUI or local web configurator can be evaluated later as a standalone v2 tool.
* **No Windows or macOS Support:** Target Linux directly rather than building cross-platform abstractions.
* **No Full-Color Video Framebuffer:** Focus on segment/digital display controllers (`0416:8001`), not full-screen LCD video panels.

## 3. Requirements

### Functional Requirements
* **FR-1 (Device Discovery):** Locate and open the USB HID device matching `0416:8001` via `/dev/hidraw*`.
* **FR-2 (Telemetry Collection):** Read CPU temperature, CPU utilization, CPU power (where available), and optional GPU stats from Linux interfaces on a configurable interval (default `1s`).
* **FR-3 (Packet Encoding):** Encode telemetry and display settings into the Phantom Spirit 120 Digital EVO HID report format, clamping out-of-range values safely.
* **FR-4 (Config & Hot Reload):** Load a configuration file at startup with sensible defaults and apply valid edits live without dropping the daemon.
* **FR-5 (Systemd & Udev Integration):** Ship a `systemd` unit file and `udev` rule for CachyOS startup and device permissions.

### Non-Functional Requirements
* **NFR-1 (Resource Footprint):** Keep steady-state memory low (target < 15 MB RSS) and CPU usage negligible during idle polling.
* **NFR-2 (Fault Tolerance):** Handle missing sensors, transient USB write errors, or suspend/wake cycles with retry backoff rather than crashing.
* **NFR-3 (Maintainability):** Separate hardware I/O, telemetry readers, config handling, and packet encoding into clear internal packages.

## 4. Proposed Architecture

```text
ThermalRight-LCD/
├── docs/
│   ├── design-doc.md
│   ├── protocol-spec.md
│   └── adr/
├── cmd/
│   └── tr-lcd/
│       └── main.go
├── internal/
│   ├── config/
│   ├── hid/
│   └── metrics/
└── deploy/
    ├── 99-thermalright-lcd.rules
    └── tr-lcd.service
