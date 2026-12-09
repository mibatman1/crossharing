# Changelog

All notable changes, feature releases, UI updates, and bug fixes for **CroSharing** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## [1.1.0-phase2] — 2026-12-09 (branch `feat/phase2-internet-wormhole`)

### Added
- **Opt-in Internet Mode (Phase 2):**
  - Added Go `wormhole` package (`core/wormhole/service.go`) powered by `wormhole-william` (`v1.0.8`) for end-to-end encrypted transfers across separate networks via public Magic Wormhole relays.
  - Supports sending/receiving single files, directories/multi-file bundles (with Zip Slip path protection), and text messages via spoken wormhole codes.
  - Disabled by default (`internet_mode_enabled` persisted in SQLite settings) to preserve CroSharing's 100% local-only default.
  - Wired `set_internet_mode`, `internet_send`, `internet_receive`, `internet_cancel`, and `internet_status` in Go core (`core/internal/core/core.go`).
  - Added `InternetRepository` (`app/lib/internet/internet_repository.dart`), `InternetShareCard` on the **Send** tab, and the **Internet Mode (Magic Wormhole)** toggle in **Settings**.
- **App Icons:**
  - Generated and installed CroSharing app icons across iOS (`AppIcon.appiconset`), macOS (`AppIcon.appiconset`), Android (`mipmap-mdpi` through `mipmap-xxxhdpi`), and Windows (`app_icon.ico`), with master asset at `app/assets/icon.png`.
- **UI Animations & In-App Changelog:**
  - Added `PulseBeacon` scanning radar ring for empty scanning states (`NearbyTab`, `SendTab`).
  - Added smooth fade + slide tab transitions in `AppShell`, hover/press/entrance micro-interactions on `DeviceCard`, and interpolated progress bars + `AnimatedSwitcher` status pills on `TransferCard` and `StatusPill`.
  - Added an in-app **Changelog & release notes** viewer (`changelog_sheet.dart`) in **Settings → About**.
- **Custom Device Name & Save Folder:**
  - Added **Rename this device** in **Settings** (`set_device_name`), persisted in SQLite and propagated live to `TransferEngine`, `pairing.Manager`, UDP multicast, and `BonsoirDiscoveryProvider`.
  - Added **Choose receive folder** & **Reset to default** in **Settings** (`set_save_dir`), persisted in SQLite and applied to both LAN QUIC and Magic Wormhole transfers.

### Fixed
- **Android Biometric Auth:** Changed `MainActivity` (`app/android/app/src/main/kotlin/com/crosharing/MainActivity.kt`) from `FlutterActivity` to `FlutterFragmentActivity` so `local_auth`'s `BiometricPrompt` works without failing with `no_fragment_activity`.
- **Mobile Responsive Layout:**
  - Fixed `_StatusHeroCard` in `NearbyTab` so device name and local IP truncate cleanly on a single line and the status pill wraps below the IP on compact widths (`< 420 px`).
  - Wrapped `SegmentedButton` labels in `FittedBox(fit: BoxFit.scaleDown)` across `NearbyTab`, `DevicesTab`, and `SettingsTab` so segment labels never wrap onto two lines on narrow phones.
  - Centered the **QR Pair** card contents in `DevicesTab`.
- **Tab & Dialog Lifecycle:** Fixed `_dependents.isEmpty` assertion by animating `AppShell` tab transitions via `AnimationController` without unmounting `IndexedStack`, and disposing `_RenameDeviceDialog`'s `TextEditingController` in its `State.dispose()`.
- **CI & Cross-Platform Tests:**
  - Normalized `SanitizeRelativePath` in `core/proto/proto.go` to always return forward slashes (`/`) on Windows.
  - Fixed `TestBrowserDownloadWithPINAndUpload` keep-alive race on macOS by disabling HTTP keep-alives in `core/webshare/webshare_test.go`.
  - Updated `.github/workflows/ci.yml` to install Linux GTK/X11 dev packages for `app-checks`, detect pre-installed Android NDK on Ubuntu runners, pass `_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS` for `local_auth_windows` on MSVC, and upload `app-release.apk` from `app/build/app/outputs/flutter-apk/app-release.apk`.

---

## [1.0.0] — 2026-12-07 (`feat/f9-packaging-v1` / F0–F9)

### Added
- **F0 — Scaffold & Bridge:** Monorepo (`core/` Go + `app/` Flutter), C-shared/XCFramework FFI bridge (`crosharing.h`), and async event stream via `NativeCallable.listener`.
- **F1 — Nearby Discovery:** Bonjour/mDNS (`_crosharing._udp` via `bonsoir`), UDP multicast discovery, visibility modes (`Everyone nearby`, `Only trusted`, `Hidden`), and manual IP fallback.
- **F2 — Single-File Transfer + E2EE:** QUIC (`quic-go`) with mutual TLS 1.3, Ed25519 device keys, 4-emoji Short Authentication String (SAS), Accept/Decline prompt, and BLAKE3 integrity verification.
- **F3 — Multi-File, Folders & Resume:** 4 MiB chunking, per-block BLAKE3 verification, SQLite (`mattn/go-sqlite3`) resume bitmaps, `.crosharing-partial` staging, and pause/cancel/history.
- **F4 — QR & 6-Digit Code Pairing:** QR link generation/scanning, SPAKE2 (`gospake2`) 6-digit code pairing, Trusted Devices list, **"Mine"** auto-accept toggle, and key-mismatch hard block.
- **F5 — Clipboard & Text Sharing:** End-to-end encrypted text/URL sharing (up to 1 MB) with auto-copy for **"Mine"** devices.
- **F6 — Local Browser Link:** Temporary Wi-Fi HTTP server (`core/webshare`) with 128-bit token, 30-minute TTL, optional PIN, download/upload modes, and explicit unencrypted HTTP notice.
- **F7 — Biometric Lock & Trust Import:** Face ID / Touch ID / Windows Hello / Android biometrics (`local_auth`) via `SecurityRepository` & `LockScreen`, plus signed trusted-list sync (`TRUST_SYNC`).
- **F8 — OS Integrations:** Desktop menu bar / system tray (`tray_manager` + `window_manager`), Android/iOS OS share-in (`ShareInService`), and network diagnostics in **Settings**.
- **UI Redesign:** Minimal Linear/LocalSend-inspired light & dark themes (`AppTheme`), adaptive `AppShell` (`NavigationRail` / `NavigationBar`), 5-tab layout (`Nearby`, `Send`, `Activity`, `Devices`, `Settings`), and live MB/s + ETA readouts.
- **F9 — Polish & Packaging (v1.0.0):**
  - Core & app version `1.0.0` with **About** card in **Settings**.
  - Accessibility `Semantics` labels on `DeviceCard`.
  - MIT `LICENSE`, `README.md`, Windows Inno Setup installer script (`packaging/windows/crosharing.iss`), and GitHub Actions release packaging (`package-apple`, `package-android`, `package-windows`).
