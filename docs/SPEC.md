# CroSharing — Product & Technical Specification (v3.1, reviewed)

> Open-source (MIT), **serverless** file sharing between **Windows, macOS, iOS/iPadOS, Android** (+ Linux). Devices discover and connect directly on the local network. **Nothing to deploy, no accounts, no running costs.**
>
> **Stack:** Flutter (UI) + Go (core), behind a swappable C interface so the core can later be replaced by Rust.

---

## 0. Decision Log

| Topic | Decision |
|---|---|
| Hosting | **None.** Everything runs on the devices. Nothing to deploy. |
| App type | Native apps on all platforms. Web/PWA was dropped because browsers can't do LAN discovery without a server. |
| UI | **Flutter** (Dart) |
| Core | **Go** for networking, crypto, transfers, and storage. It sits behind a stable C ABI, so a **Rust replacement later** needs no Flutter changes. |
| Accounts | None. Per-device **identity keys** (encrypted at rest by Keychain / Keystore / DPAPI) + **QR/code pairing** + **biometric app lock**, which are the local equivalents of passkeys. |
| Internet transfers | Not in v1. Phase 2 opt-in via `wormhole-william` (free public Magic Wormhole relays). |
| License | **MIT** |
| Team | **Dev A (you):** macOS + iOS. **Dev B:** Android + Windows. Go core and Flutter UI are shared. |
| Workflow | **One feature at a time:** build → test on all 4 platforms → done checklist passes → next feature (§15). |

### Review changes in v3.1
| # | Problem found | Fix |
|---|---|---|
| 1 | `modernc.org/sqlite` doesn't support iOS/Android | Switched to **`mattn/go-sqlite3`** (cgo, works everywhere; we use cgo anyway) |
| 2 | Android 17 enforces **Local Network Protection** (`ACCESS_LOCAL_NETWORK` runtime permission) for apps targeting API 37 | Added to the Android permissions and onboarding |
| 3 | Android 15+ caps `dataSync` foreground services at ~6 h/day | `dataSync` only for active transfers. Always-on "Receive mode" uses a different service type (§4). |
| 4 | Windows 11 modern context menu and MSIX **require a code-signing certificate** | v1 uses the classic context menu + "Send to" + an unsigned Inno Setup installer. Signed MSIX later. |
| 5 | Homebrew disabled unsigned/un-notarized casks (Sept 2026). macOS 15+ removed the right-click "Open" bypass. | Homebrew needs notarization (\$99/yr). Unsigned DMG users approve via System Settings → Privacy & Security → *Open Anyway*. |
| 6 | Free Apple ID **likely can't use App Groups**, which the Share Extension needs | Share Extension is built and tested in the **Simulator** first. A real-device test needs the paid program (or confirm otherwise in F8). |
| 7 | iOS share extensions can't officially open their host app | Hand-off design decided in F8 (§6, trap 5) |
| 8 | "Hardware-backed Ed25519 key" overclaimed (Secure Enclave doesn't do Ed25519) | Reworded: key **encrypted at rest** by OS secure storage |
| 9 | Flutter **build hooks (native assets)** can compile and bundle Go automatically | F0 spike: build hooks vs manual xcframework/jniLibs scripts. Note Go has no iOS `c-shared`, so link the `c-archive` into a dylib. |
| 10 | cgo can't call C function pointers directly | Tiny C trampoline in `libcrosharing` for the event callback |
| 11 | Roadmap was parallel milestones, but you want feature-by-feature | Rewrote §15 as a sequential feature list with done checklists |
| 12 | Missing identifiers needed on day 1 | Added to §16: bundle ID, GitHub repo, public/private |
| 13 | `bonsoir` Windows support unverified | Verified ✅ (`bonsoir_windows`). `nsd` is the fallback package. |

---

## 1. Goals & Non-Goals

**Goals:** one codebase for 5 platforms · works with no internet (incl. phone hotspot) · always E2E encrypted · ≥ 80% of LAN link speed.

**Non-goals (v1):** internet transfers · AirDrop/Quick Share interoperability · folder sync · watchOS/tvOS.

---

## 2. Platforms & Distribution

| Platform | Min version | Owner | Distribution |
|---|---|---|---|
| macOS | 12+, Apple Silicon + Intel | Dev A | GitHub Releases (DMG). Notarized DMG, Homebrew cask, and Mac App Store need \$99/yr. |
| iOS / iPadOS | 15+ | Dev A | Xcode install (free, 7-day), TestFlight/App Store (\$99/yr) |
| Android | 8.0 (API 26)+ | Dev B | GitHub APK, F-Droid, optional Google Play (\$25 once) |
| Windows | 10 1809+ / 11, x64 (+ARM64 later) | Dev B | GitHub Releases (unsigned Inno Setup installer + portable zip), winget. Signed MSIX later. |
| Linux | x64/ARM64 | Either (low priority) | AppImage/Flatpak |

> [!IMPORTANT]
> Building Apple apps requires a **Mac + Xcode**. Building Windows desktop apps requires **Windows** (Flutter doesn't cross-compile it). CI builds everything (§14).
>
> **Paid things are all optional:** Apple Developer Program (\$99/yr) for TestFlight/App Store, notarized Mac apps, Homebrew, and testing the Share Extension on a real iPhone. A Windows code-signing certificate for no SmartScreen warning and the modern Win11 context menu. Google Play (\$25 once).

---

## 3. v1 Features

### F1. Nearby discovery & one-tap send
- Devices advertise via **Bonjour/DNS-SD** service `_crosharing._udp`. The TXT record carries `v`, `id` (fingerprint prefix), `name`, `type`. The **SRV record carries the actual port** (ports are dynamic, see §7).
- Nearby devices appear in < 3 s. Tap one, pick files/folders/photos/text, and the receiver gets an **Accept / Decline** prompt.
- Visibility: `Everyone nearby` · `Only trusted` · `Hidden`.
- Fallbacks when a network blocks mDNS: **QR code** (IP:port + fingerprint), **manual IP**, and UDP multicast announce (desktop/Android only).

### F2. End-to-end encryption & authentication
- **QUIC + TLS 1.3 mutual auth.** Each device's self-signed certificate key *is* its identity.
- Trusted devices: the fingerprint is pinned, and a mismatch is a hard block. Unpaired devices: optional **4-emoji SAS** check, then "Trust this device".

### F3. Pairing codes & local browser links
- **QR pairing** (strongest) and **6-digit code pairing** via **SPAKE2** (for devices without a camera).
- **Browser link:** a temporary local web server with a URL + QR, so anyone on the same Wi‑Fi can download (or upload) without the app. Optional PIN, auto-expiry. Labelled **"not encrypted"** because it uses HTTP on the LAN.

### F4. Clipboard / text sharing
- Text/URLs up to 1 MB. Desktop + Android: optional auto-copy from "Mine" devices. iOS: banner with **Copy** / **Open**.

### F5. Resume interrupted transfers
- **4 MiB blocks** with **BLAKE3** per block. Received data goes to a `.crosharing-partial` file plus a bitmap in SQLite. Resume survives disconnects *and* app restarts. The whole-file hash is verified before the file is finalized.

### F6. Device identity, trusted devices & biometric lock
- Ed25519 device key, **encrypted at rest** by OS secure storage (Keychain on Apple, a Keystore-wrapped key on Android, DPAPI on Windows, libsecret on Linux) via `flutter_secure_storage`, and handed to Go at `cs_init`.
- Trusted list with a **"Mine"** flag (auto-accept, auto-copy). Your other devices can import the trusted list after pairing.
- Optional **Face ID / Touch ID / Windows Hello / fingerprint** lock.

### Cross-cutting
Multi-file and folder transfers, drag-and-drop, progress/ETA, pause/resume/cancel, local history, dark mode, i18n, accessibility.

---

## 4. Platform Integration

| | macOS (Dev A) | iOS/iPadOS (Dev A) | Android (Dev B) | Windows (Dev B) |
|---|---|---|---|---|
| Always-on receive | Menu-bar app, launch at login | ⚠️ App must be open. Running transfers continue via `BGContinuedProcessingTask` (iOS 26+) or `beginBackgroundTask` | `dataSync` foreground service **only while transferring** (Android 15+ caps it at ~6 h/day). Optional "Receive mode" uses `connectedDevice` or `specialUse` (decided in F8, Play policy review) + Quick Settings tile | Tray app, start with Windows |
| Send from OS | Finder Share extension + Services menu | Share Extension (Photos, Files, Safari…). Hand-off to the app: see §6, trap 5. | Share target (`ACTION_SEND[_MULTIPLE]`) | Classic right-click entry (registry, under "Show more options" on Win11) + "Send to". The modern Win11 menu needs a signed sparse package, so it comes later. |
| Where files go | `~/Downloads/CroSharing` (configurable) | App Documents, visible in the **Files** app. Optional "Save to Photos". | MediaStore Downloads/Pictures or an SAF folder | `Downloads\CroSharing` (configurable) |
| Permissions/setup | App Sandbox: network client/server, user-selected files, Downloads | `NSLocalNetworkUsageDescription`, `NSBonjourServices=[_crosharing._udp]`, App Group (paid account likely needed on device) | `ACCESS_LOCAL_NETWORK` runtime permission (Android 17 / API 37 targets, "Nearby devices" group), `CHANGE_WIFI_MULTICAST_STATE` + multicast lock, `POST_NOTIFICATIONS` (13+), `FOREGROUND_SERVICE_DATA_SYNC`, battery-optimisation guidance | Firewall rules on **Private** networks, plus "Public network" detection with a guided fix |
| Notifications | Accept/Decline actions | Local notifications | Accept/Decline actions | Toast Accept/Decline |

---

## 5. Architecture

```mermaid
flowchart TB
    subgraph App["CroSharing app"]
        UI["Flutter UI (Dart, shared)"]
        PS["PlatformServices (Dart interface)<br/>discovery, file access, share-in, tray, notifications,<br/>biometrics, secure storage, local IPs"]
        APPLE["Apple impl (Dev A)<br/>Swift: share extensions, bookmarks, BG tasks"]
        DROID["Android impl (Dev B)<br/>Kotlin: foreground service, SAF fds, share target"]
        WIN["Windows impl (Dev B)<br/>C++/MSIX: context menu, firewall"]
        FFI["core_bridge (Dart, dart:ffi)<br/>cs_call / events via NativeCallable.listener"]
        subgraph CORE["Go core (shared) — libcrosharing"]
            API["C ABI (cmd/libcrosharing)"]
            NET["transport: quic-go + crypto/tls"]
            ENG["engine: blocks, BLAKE3, resume"]
            PAIR["pairing: SPAKE2, SAS, trust"]
            WEB["webshare: net/http"]
            DB[("store: SQLite")]
        end
        UI --> PS
        PS --> APPLE
        PS --> DROID
        PS --> WIN
        UI --> FFI --> API
        API --> NET
        API --> ENG
        API --> PAIR
        API --> WEB
        API --> DB
    end
```

**Responsibility split**
- **Flutter/native:** UI, **discovery** (Bonjour/NSD via `bonsoir`), opening files from the OS (pickers, share sheets, `content://`, security-scoped URLs), notifications, tray, biometrics, secure key storage, and reporting local IP addresses.
- **Go core:** everything that crosses the network, plus transfer state and the local database.

### 5.1 The C ABI (the contract that makes Go → Rust swappable)
```c
// crosharing.h — implemented by Go today, by Rust later
typedef void (*cs_event_cb)(const char* event_json);

int32_t cs_init(const char* config_json);          // data dir, device key handle, ports; idempotent
void    cs_set_event_callback(cs_event_cb cb);      // peer_found, transfer_request, progress, done, error…
char*   cs_call(const char* request_json);          // {"method":"send","params":{…}} -> response JSON
void    cs_free(char* ptr);                         // free strings returned by cs_call
void    cs_shutdown(void);
```
- **Request/response:** JSON in v1. It can move to CBOR or Protobuf later without changing the ABI.
- **Events:** Go calls the C callback from any goroutine. Dart receives it through `NativeCallable.listener` (Dart 3.1+), which is thread-safe and async.
- **File handles:** `params` may carry a **path** or a **file descriptor** (Android SAF), so Go never needs to understand `content://` or iOS bookmarks.
- Dart bindings are generated from `crosharing.h` with `ffigen`.

---

## 6. Feasibility: Known Traps & Mitigations

| # | Issue | Mitigation (built in from M0) |
|---|---|---|
| 1 | iOS blocks raw multicast without a restricted entitlement, so Go mDNS libraries fail | Discovery lives in Flutter (native Bonjour). Go only opens unicast connections, which are allowed after the Local Network prompt. |
| 2 | Android 11+: Go `net.Interfaces()` fails (`netlinkrib: permission denied`, golang/go#40569) | Use `github.com/wlynxg/anet`, and Flutter also passes local IPs into Go |
| 3 | Go can't open Android `content://` URIs or iOS security-scoped URLs | Native code opens the file and passes an **fd** (Android) or path-after-`startAccessingSecurityScopedResource` (Apple) |
| 4 | Callbacks from Go threads into Dart | `NativeCallable.listener`, with one event callback for everything |
| 5 | iOS Share Extension: ~120 MB RAM limit, **and extensions can't officially open their host app** | The extension writes item references to the App Group container, then either (a) shows "Open CroSharing to send" (official, slightly clunky), (b) uses the widely used URL-open workaround (can break across iOS versions), or (c) sends directly from the extension with Go capped at `GOMEMLIMIT≈60MiB`. Decided in F8 after a spike. |
| 6 | Platform-specific build modes and toolchains | Scripted build matrix (§10.2) plus CI. Windows uses MinGW-w64 or `zig cc` for cgo. |
| 7 | Flutter hot restart can't restart the Go runtime | `cs_init` is idempotent and resets its internal state |
| 8 | iOS statically links Go, so its symbols can get stripped | Load via `DynamicLibrary.process()`, set Strip Style = *Non-Global Symbols*, and add a force-link reference |
| 9 | Two instances on one machine (Mac app + iOS Simulator) conflict on ports | **Dynamic ports**: prefer the default, fall back to a random one, and advertise the real port via SRV/QR (§7) |
| 10 | App size | Go adds ~6–10 MB per architecture. Accepted. |
| 11 | cgo can't call a C function pointer directly | A small C trampoline (`static void call_cb(cs_event_cb cb, const char* s){ cb(s); }`) in `libcrosharing` |
| 12 | SQLite in Go on iOS/Android | `mattn/go-sqlite3` (cgo). The pure-Go `modernc.org/sqlite` doesn't support iOS/Android. |
| 13 | Android 17 Local Network Protection | Request `ACCESS_LOCAL_NETWORK` in onboarding. Show an explanatory screen + Settings deep-link if denied. Note that this blocks **native (Go) sockets too**, not only Java ones. |
| 14 | Free Apple ID and App Groups | Share Extension is developed in the Simulator. Device testing needs the paid program. |

**Platform limits (any stack):** iOS must be open to receive · client-isolated Wi‑Fi blocks discovery and may block traffic · no AirDrop/Quick Share interoperability.

---

## 7. Security & Protocol

### 7.1 Security
| Topic | Design |
|---|---|
| Identity | Ed25519 key per device, encrypted at rest by OS secure storage. Fingerprint = `base32(SHA-256(SPKI))`, shown as 4×5 chars. |
| Channel | QUIC (`quic-go`) + TLS 1.3 mutual auth with self-signed X.509 certs (`crypto/x509`). A custom `VerifyPeerCertificate` checks fingerprints instead of certificate authorities. ALPN `crosharing/1`. |
| Paired | Pinned fingerprint, mismatch is a hard fail |
| Unpaired | TOFU + 4-emoji SAS from `HKDF(TLS exporter, fingerprints)` |
| Code pairing | SPAKE2 (`gospake2`), bound to the TLS exporter. 3 attempts, 2 min TTL. |
| Integrity | TLS AEAD + BLAKE3 per block + whole-file BLAKE3 |
| Hostile input | Always prompt (except "Mine"). Sanitize names (`..`, absolute paths, control characters, `CON`/`NUL`…). Never auto-open. Manifest limits and request rate limits. |
| Browser link | 128-bit token, optional PIN, LAN-only bind, auto-stop, "not encrypted" label |
| Privacy | No telemetry, no accounts, no non-LAN traffic |

### 7.2 Protocol `crosharing/1`
- **Ports:** QUIC prefers **UDP 47771**, browser share prefers **TCP 47772**. If a port is busy, the app uses a random one and advertises the actual port via mDNS SRV and the QR code. Multicast fallback uses `239.255.77.77:47771` with `SO_REUSEPORT`.
- **Streams:** stream 0 is the bidirectional control stream (length-prefixed **CBOR**). There is one unidirectional stream per file, up to 4 concurrent.
- **Control messages:** `HELLO`, `OFFER`, `TEXT`, `ACCEPT{resume bitmaps}`, `DECLINE`, `BLOCK_ACK`, `FILE_DONE{blake3}`, `FILE_OK|FILE_FAIL`, `PAUSE|RESUME|CANCEL`, `PAIR_*`, `PING|PONG`.
- **File stream header:** `u8 version | 16B transferId | u32 fileId | u32 startBlock`, followed by raw bytes.
- **Versioning:** semver in `HELLO`. A major-version mismatch shows an "update app" message.
- The full byte-level spec lives in `docs/protocol.md`. It is **language-neutral**, so Go and Rust cores must interoperate.

---

## 8. Local Data Model (SQLite in Go via `mattn/go-sqlite3`)
```text
settings(key pk, value)
identity(id=1, device_id, public_key, created_at)          -- private key stays in OS secure storage
trusted_devices(device_id pk, name, type, fingerprint, is_mine, paired_at, last_seen_at, last_ip)
transfers(transfer_id pk, direction, peer_device_id, peer_name, kind, status, total_bytes, done_bytes, started_at, finished_at)
transfer_files(transfer_id, file_id, name, relative_path, size, status, blake3, pk(transfer_id, file_id))
partials(transfer_id, file_id, file_ref, block_size, bitmap blob, updated_at)
```

---

## 9. Screens
Onboarding (name, permissions, biometric) · Home (nearby + Mine + Trusted, Send) · Incoming request (SAS, Accept/Decline/Always) · Transfers · Share via link · Pair device (QR show/scan, code) · Devices · History · Settings (incl. **network diagnostics**).

---

## 10. Tech Stack & Repository

### 10.1 Stack
| Area | Choice |
|---|---|
| UI | Flutter 3.x, Riverpod, go_router, Material 3 + adaptive widgets |
| Bridge | `dart:ffi` + `ffigen`, `NativeCallable.listener` |
| Go core | Go 1.25+ (pinned via `toolchain` in `go.mod`), `quic-go`, `crypto/tls`, `crypto/ed25519`, `gospake2`, `zeebo/blake3`, `fxamacker/cbor`, `mattn/go-sqlite3`, `net/http`, `wlynxg/anet` |
| Toolchain pinning | Flutter version pinned via **FVM** (`.fvmrc`), so both devs and CI use identical versions |
| Flutter plugins | `bonsoir`, `file_picker`, `desktop_drop`, `super_clipboard`, `mobile_scanner`, `qr_flutter`, `local_auth`, `flutter_secure_storage`, `flutter_local_notifications`, `tray_manager`, `window_manager`, `launch_at_startup`, `share_handler` |
| Native | Swift (Apple extensions, bookmarks, BG tasks) · Kotlin (service, SAF, tile) · C++/MSIX (Windows shell) |
| Phase 2 | `wormhole-william` (internet send-by-code) |

### 10.2 Go build matrix
| Target | Build mode | Output | Built on |
|---|---|---|---|
| iOS device | `GOOS=ios GOARCH=arm64 -buildmode=c-archive` | `.a` | Mac |
| iOS Simulator | `GOOS=ios GOARCH=arm64/amd64` + clang `-target …-ios15.0-simulator` | `.a` | Mac |
| → combined | `xcodebuild -create-xcframework` | `Crosharing.xcframework` | Mac |
| macOS | `GOOS=darwin` arm64 + amd64, `c-archive`, `lipo` | universal `.a` | Mac |
| Android | `GOOS=android` arm64/armv7/x86_64, `c-shared`, NDK clang | `jniLibs/<abi>/libcrosharing.so` | Mac / Windows / Linux |
| Windows | `GOOS=windows GOARCH=amd64 c-shared`, MinGW-w64 or `zig cc` | `crosharing.dll` | Windows (or `zig cc` cross) |
| Linux | `c-shared` | `libcrosharing.so` | Linux |

Scripted in `core/Makefile`: `make ios`, `make macos`, `make android`, `make windows`, `make linux`.

> [!NOTE]
> **F0 spike:** Flutter's now-stable **build hooks / native assets** (`hook/build.dart` + `package:code_assets`) can run `go build` for each target during `flutter build` and bundle the library automatically. If the spike works on all 4 platforms, it replaces most of the manual Makefile/xcframework wiring. Go doesn't support `c-shared` on iOS, so the hook builds a `c-archive` and links it into a dylib with `clang -dynamiclib`.

### 10.3 Repository layout
```text
crosharing/
├─ app/                          # Flutter app
│  ├─ lib/
│  │  ├─ ui/                     # shared screens (both devs)
│  │  ├─ core_bridge/            # dart:ffi bindings to crosharing.h
│  │  └─ platform/               # PlatformServices interface
│  │     ├─ apple/               # Dev A
│  │     ├─ android/             # Dev B
│  │     └─ windows/             # Dev B
│  ├─ ios/  (+ ShareExtension/)  # Dev A
│  ├─ macos/ (+ ShareExtension/) # Dev A
│  ├─ android/                   # Dev B
│  ├─ windows/                   # Dev B
│  └─ linux/
├─ core/                         # Go module
│  ├─ cmd/libcrosharing/         # C ABI exports (//export)
│  ├─ cmd/crosharing-cli/        # headless CLI for testing
│  ├─ include/crosharing.h       # THE contract
│  ├─ transport/ engine/ pairing/ webshare/ store/ netif/ proto/
│  └─ Makefile
├─ docs/  SPEC.md · protocol.md · threat-model.md · CONTRIBUTING.md
└─ .github/workflows/
```

---

## 11. Team & Workflow

| Area | Owner | Notes |
|---|---|---|
| macOS + iOS platform layer, Swift extensions, Apple builds & signing | **Dev A** | Mac + Xcode + iOS Simulator |
| Android + Windows platform layer, Kotlin/C++, installers, firewall | **Dev B** | Windows PC + Android Studio + Android phone |
| Go core | **Shared, split by package.** Suggested: Dev A → `transport`, `engine`; Dev B → `pairing`, `store`, `webshare`, `netif` | Pure Go, testable on any OS |
| Flutter UI | Shared | Screens split per milestone |
| `crosharing.h`, `docs/protocol.md` | **Both must approve changes** | These are the contracts |

**Rules that keep two people from colliding**
- One GitHub monorepo with a protected `main`. Feature branches and PRs, reviewed by the other dev.
- Platform code lives only under its own `platform/<os>/` and native folders, which avoids merge conflicts.
- Every PR runs CI: `go test ./...`, `flutter analyze`, `flutter test`, plus builds for all platforms.
- The **Go CLI is the shared test tool.** Each dev can test the core against the other's platform without the full app.
- A weekly cross-platform interop session (Mac/iOS ↔ Windows/Android), see §12.4.

---

## 12. Development Environment & Testing

### 12.1 Setup
| | Dev A (Mac) | Dev B (Windows PC) |
|---|---|---|
| Required | Xcode (+ iOS Simulator), Flutter, Go, CocoaPods | Flutter, Go, Visual Studio 2022 ("Desktop development with C++"), Android Studio + NDK, MinGW-w64 or `zig` |
| Can build | macOS, iOS, Android (optional) | Windows, Android |
| Can't build | Windows desktop | macOS, iOS |
| Test devices | Mac, iOS Simulator, borrowed iPhone (milestones) | Windows PC, a real Android phone (recommended), Android emulator |

### 12.2 iOS Simulator: what it can and can't test
| ✅ Works in the Simulator | ❌ Needs a real iPhone |
|---|---|
| All UI, navigation, iPhone/iPad layouts, dark mode, accessibility | **Camera QR scanning** (the simulator has no camera; workaround: "Import QR from image" / paste link) |
| Go core, transfers, resume, pairing by code | **Local Network permission prompt** (not enforced in the simulator) |
| Bonjour discovery, since it shares the Mac's network, so it sees other LAN devices | Real **background** behaviour and `BGContinuedProcessingTask` |
| Share Extension flow, Files app integration | Share Extension **memory limit** (~120 MB) |
| Face ID / Touch ID (Features → Face ID → Matching / Non-matching) | Real Wi‑Fi throughput, Wi‑Fi switching, sleep/resume |
| Notifications, clipboard, drag-and-drop (iPad) | Battery/thermal behaviour |

**Borrowed iPhone (free):** enable **Developer Mode**, connect it to your Mac once (wireless afterwards), and run from Xcode with a free Apple ID. The app expires after **7 days**. Use it at each milestone and before every release.

> [!WARNING]
> A free Apple ID most likely **can't provision App Groups**, so the **Share Extension can only be tested in the Simulator** until you join the paid program. Everything else works on a real iPhone with a free Apple ID.

### 12.3 Android emulator caveat (Dev B)
The emulator sits behind its own NAT (`10.0.2.x`), so **mDNS doesn't reach the LAN**. Use a **real Android phone** for discovery and LAN tests. The emulator is fine for UI work, and `adb forward` handles manual-IP tests.

### 12.4 Cross-platform testing when the two devs are in different places
| Scenario | How |
|---|---|
| Dev A alone | Mac app ↔ iOS Simulator on the same Mac (dynamic ports make this work). Optionally Mac ↔ Android phone. |
| Dev B alone | Windows ↔ Android phone on home Wi‑Fi |
| Apple ↔ Windows/Android, remote | Both join a free **Tailscale** network and connect by **manual IP** (mDNS doesn't cross Tailscale, but transfers, pairing, and resume do) |
| Full LAN behaviour | Meet in person or borrow devices for milestone and release testing |
| Automated | CI runs two `crosharing-cli` instances on Linux, macOS, and Windows runners (loopback transfers, disconnect injection, resume, hash checks) |

### 12.5 Test layers
`go test` + fuzzing (CBOR, path sanitizer, bitmap math) · Flutter widget/integration tests · CLI loopback e2e in CI · network edge cases (client isolation, hotspot, VPN, IPv6-only, Windows Public profile, iOS permission denied) · manual release matrix (Mac, iPhone, iPad, Windows 11, Pixel + Samsung).

---

## 13. Non-Functional Targets
Discovery < 3 s · connect < 500 ms · ≥ 80% link speed desktop↔desktop · ≥ 40 MB/s phone↔laptop (Wi‑Fi 6) · unlimited file size (tested at 50 GB) · < 150 MB RAM during transfer · app < 35 MB · 100% offline.

---

## 14. CI (GitHub Actions — free for public repos)
| Job | Runner | Does |
|---|---|---|
| core | ubuntu, macos, windows | `go vet`, `go test`, CLI e2e |
| app-checks | ubuntu | `flutter analyze`, `flutter test` |
| build-apple | macos | xcframework + iOS (unsigned) + macOS app |
| build-android | ubuntu | `.so` × 3 ABIs + APK |
| build-windows | windows | DLL + Inno Setup installer / zip |
| build-linux | ubuntu | AppImage |

---

## 15. Feature-by-Feature Roadmap

We build **one feature at a time**: implement → test on all 4 platforms (macOS, iOS Simulator/device, Android, Windows) → pass the done checklist → move to the next feature.

```mermaid
flowchart LR
    F0["F0 Scaffold & Bridge"] --> F1["F1 Nearby Discovery"]
    F1 --> F2["F2 Single-File Transfer + E2EE"]
    F2 --> F3["F3 Multi-File, Folders & Resume"]
    F3 --> F4["F4 QR & 6-Digit Code Pairing"]
    F4 --> F5["F5 Clipboard & Text Sharing"]
    F5 --> F6["F6 Local Browser Link"]
    F6 --> F7["F7 Biometric Lock & Trust Import"]
    F7 --> F8["F8 OS Integrations (Tray, Share, BG)"]
    F8 --> F9["F9 Polish, Packaging & v1.0"]
    F9 --> P2["Phase 2 Opt-in Internet Mode"]
```

| Feature | Scope | Done Checklist |
|---|---|---|
| **F0** Scaffold & Bridge | Monorepo, Go core `crosharing.h` skeleton, Dart FFI + `NativeCallable.listener`, FVM pin, CI, build-hooks spike (or Makefile scripts) | Flutter app calls `cs_init` / `cs_call` / receives an event from Go on macOS, iOS Simulator, Android, and Windows |
| **F1** Nearby Discovery | `bonsoir` mDNS advertise/browse, `ACCESS_LOCAL_NETWORK` (Android 17) & Local Network onboarding (iOS), dynamic port SRV, visibility setting, manual IP fallback | Devices on the same LAN see each other in < 3 s across Mac, iOS Sim, Android, and Windows |
| **F2** Single-File Transfer + E2EE | QUIC (`quic-go`) + mutual TLS 1.3 with pinned/TOFU Ed25519 certs, CBOR `HELLO`/`OFFER`/`ACCEPT`, 4-emoji SAS, Accept/Decline prompt, streaming to disk | Send & receive a 1 GB file across all 4 platforms with verified SHA/BLAKE3 hash and SAS match |
| **F3** Multi-File, Folders & Resume | 4 MiB blocks + BLAKE3 per block, SQLite (`mattn/go-sqlite3`) bitmaps, `.crosharing-partial`, SAF fd (Android) & security-scoped URLs (Apple), pause/cancel/history | Interrupt Wi‑Fi or kill app mid-2 GB folder transfer; reconnect resumes with ≤ 4 MiB re-sent and matching hashes |
| **F4** QR & 6-Digit Code Pairing | QR show/scan (+ image import for iOS Simulator), SPAKE2 (`gospake2`) 6-digit code pairing, Trusted Devices list, "Mine" auto-accept, key-mismatch hard block | Pair via QR and 6-digit code; paired devices auto-accept if "Mine"; MITM key swap is blocked |
| **F5** Clipboard & Text Sharing | Text/URLs ≤ 1 MB, clipboard images as files, auto-copy on Desktop/Android ("Mine"), Copy/Open banner on iOS | Share text, URLs, and screenshots across all 4 platforms |
| **F6** Local Browser Link | Temporary Go `net/http` share server, 128-bit token + QR, optional PIN, upload + download modes, explicit "not encrypted" label | Any browser on the same Wi‑Fi downloads and uploads a file without installing the app |
| **F7** Biometric Lock & Trust Import | Face ID / Touch ID / Windows Hello / fingerprint lock (`local_auth`), signed trusted-list import when pairing a new "Mine" device | Biometric prompt gates app/untrusted accepts; new paired device inherits trusted list |
| **F8** OS Integrations | macOS menu bar + Finder share; iOS Share Extension (App Group + hand-off spike) & `BGContinuedProcessingTask`; Android `dataSync`/receive foreground service + QS tile; Windows tray + classic context menu + firewall check | Share from OS Photos/Files/Explorer into CroSharing; background/tray receive works per platform rules |
| **F9** Polish & Packaging | Light/dark theme, i18n, accessibility, network diagnostics screen, DMG / Inno Setup / APK / IPA builds -> **v1.0** | Release artifacts built by CI and verified on real Mac, iPhone, Android, and Windows devices |
| **Phase 2** | Opt-in internet send-by-code (`wormhole-william` via free public Magic Wormhole relays) | Remote transfer works across two separate networks |

---

## 16. Open Decisions
1. **Day-1 identifiers (decided):** bundle ID / package name `com.crosharing`, GitHub repo `https://github.com/mibatman1/crossharing.git`.
2. **Go core package split (decided):** Dev A (`transport`, `engine`), Dev B (`pairing`, `store`, `webshare`, `netif`).
3. **Apple Developer Program:** decide before F8/F9 whether to pay \$99/yr (needed for TestFlight/App Store, notarized macOS DMG/Homebrew, and testing the iOS Share Extension on a real device).
4. **Phase 2:** OK to use the free public Magic Wormhole relays as an opt-in?
