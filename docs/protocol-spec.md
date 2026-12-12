# Interface and Protocol Specification: Thermalright Digital LCD (`0416:8001`)

## 1. Purpose
Defines the USB HID wire protocol for the device and the Linux telemetry/config contracts used by the go daemon.

## 2. USB HID Transport and Framing

### 2.1 Device and Permissions
* **Identifiers:** `idVendor = 0416` (`1046`), `idProduct = 8001`, (`32769`)
* **Node:** `/dev/hidrawX` via `udev` rule granting read/write access to the daemon user/group.

## 2.2 Logical Message Construction
Given `N` LED/segment indices (e.g., `N = 124` color slots in `config.json`) and active mask `leds[0..N-1]`:
* For index `i` in `[0, N)`: emit resolved 3-byte `RRGGBB` when `leds[i] != 0`, or `0x00, 0x00, 0x00` when inactive.
* Concatenate all `N` 3-byte entries into `led_stream` (`3 * N` bytes; for `N = 124`, `led_stream` is **372 bytes**).
* If `len(led_stream) < 252` bytes (`504` hex chars), append `0xFF` bytes until `len(led_stream) >= 252`.

### 2.3 Packet Breakdown

1. **Initial Frame (`packet0` — 64 bytes):**
   * Bytes `0..19` (20 bytes): Fixed header `da db dc dd 00 00 00 00 00 00 00 00 00 00 00 00 fc 00 00 ff`.
   * Bytes `20..63` (44 bytes): `led_stream[0:44]` (zero-padded if shorter).
2. **Continuation Frames (`0x00` + up to 64 bytes payload):**
   * Remaining bytes `led_stream[44:]` are sliced into chunks of at most **64 bytes**.
   * Each chunk is written with a leading `0x00` byte (`[0x00] + chunk`).
   * Pace continuation writes with a short sleep (`update_interval / (10 + num_chunks)`) to avoid overwhelming the device.

---

## 3. Configuration & Layout Profile Contract

### 3.1 `config.json` Fields Observed
* **Device & Layout:** `vendor_id`, `product_id`, `layout_mode` (resolves `conf/<layout>.json` defining `leds_indexes` and supported `display_modes`), `nvme_disk` (e.g., `"nvme0n1"`).
* **Display & Timing:** `display_mode` (e.g., `"time"`, `"metrics"`), `update_interval` (default `0.1`s), `metrics_update_interval` (default `1.0`s), `cycle_duration` (default `5.0`s).
* **Units & Thresholds:** `cpu_temperature_unit`, `gpu_temperature_unit`, `cpu_min_temp`/`cpu_max_temp`, `gpu_min_temp`/`gpu_max_temp`.
* **Per-Index Colors:** `metrics.colors` and `time.colors` arrays of length `N` (`124` entries in current config) containing 6-digit hex strings (`"0000ff"`, `"ff0000"`), `"random"`, or gradient specs.

---

## 4. CachyOS Telemetry Data Sources

| Metric | Primary Linux Source | Notes |
| :--- | :--- | :--- |
| **CPU Temp** | `/sys/class/hwmon/hwmon*/temp*_input` (`÷ 1000`) | Match `k10temp` or `coretemp`; convert °C to °F when configured |
| **CPU Usage** | `/proc/stat` | Delta between consecutive aggregate `cpu` jiffy snapshots |
| **CPU Power** | `/sys/class/powercap/*/energy_uj` | Microjoule delta over elapsed time (`Δuj / Δt_s`) |
| **GPU / NVMe Metrics** | `/sys/class/drm/...` / NVML or `/sys/block/<nvme_disk>` | Optional per hardware profile and configured `nvme_disk` |
| **Wall Clock** | Local system clock (`time.Now()`) | Drives `"time"` mode and time-based color gradients |

---

## 5. Fault Handling & Daemon Notes
* **Reconnect on Error:** Close and reopen `/dev/hidrawX` with backoff on write/open errors rather than exiting.
* **Config Reload:** Watch config and layout files on disk instead of reading/parsing JSON on every `update_interval` tick.
