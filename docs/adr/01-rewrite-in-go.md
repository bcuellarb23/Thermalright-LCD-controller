# ADR-0001: Rewrite the LCD Controller in Go

**Date:** 2026-11-28  
**Context:** Thermalright Digital LCD Controller (`0416:8001`)

---

## Context and Problem Statement
The existing controller for the Thermalright digital cooler display (`0416:8001`) is implemented in Python and packaged as a `systemd` background service using `pyinstaller` alongside `numpy`, `psutil`, and GPU helper libraries. Running a Python interpreter and scientific/telemetry packages continuously for a small USB HID packet loop adds packaging friction, virtual-environment maintenance, and unnecessary runtime overhead on CachyOS.

We need a single-language daemon implementation for Linux (`systemd`, `udev`, `sysfs`, `procfs`) that is straightforward to build, package, and maintain.

---

## Decision Drivers
* **Deployment simplicity:** Produce a single native executable without `venv` or `pyinstaller` bundles.
* **Concurrency ergonomics:** Cleanly separate sensor polling, configuration updates, and paced HID writes.
* **Resource profile:** Keep background memory and CPU usage modest for an always-on `systemd` unit.

---

## Considered Options

### 1. Go (Selected)
* **Pros:** Compiles quickly into a single static/self-contained binary; goroutines and channels model concurrent telemetry ticks, config reloads, and HID writes cleanly; strong standard library (`os`, `io`, `time`, `encoding/json`, `context`).
* **Cons:** Garbage collector adds a modest baseline memory footprint compared to C++; `cgo` adds build complexity if a C library wrapper is chosen over pure-Go `hidraw` code.

### 2. C++
* **Pros:** Minimal memory and CPU footprint; direct control over memory and RAII cleanup; natural fit with existing C/C++ hardware libraries (`hidapi`).
* **Cons:** Build setup (`CMake`/`Meson`) and manual threading/synchronization require more boilerplate than Go for a small background daemon.

### 4. Keep Python
* **Pros:** Existing working reference implementation (`src/controller.py`) and existing layout/displayer logic.
* **Cons:** Heavy runtime/packaging dependencies (`numpy`, `pyinstaller`, external `hidapi` shared libraries) for a continuous `systemd` daemon.

---

## Decision
We will rewrite the controller daemon in **Go**.

For a background hardware daemon sending multi-packet HID updates at configurable intervals, Go's concurrency primitives and single-binary build workflow offer the best balance of low maintenance overhead, clean separation of loops, and practical speed of delivery—while keeping memory usage comfortably small for a background service.

---

## Consequences
* **Positive:** Easy single-binary builds on CachyOS and clean `systemd` unit execution without Python virtual environments or `pyinstaller`.
* **Positive:** Goroutines and channels provide a clear structure for sensor polling, config reloads, and USB reconnect logic.
* **Negative / Trade-offs:** Requires porting existing Python layout/displayer behavior into Go packages and verifying exact byte-for-byte HID output against the Python baseline.
