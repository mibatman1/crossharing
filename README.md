# CroSharing

Serverless, end-to-end encrypted cross-platform file sharing for **Windows, macOS, iOS/iPadOS, Android, and Linux** from one **Flutter + Go** codebase. Local-first by default — no servers, no accounts, no running costs.

## Features

### Local-First Core (v1.0)
- **Nearby Discovery:** Bonjour/mDNS (`_crosharing._udp` via `bonsoir`) + UDP multicast + manual IP fallback, with visibility modes (`Everyone nearby`, `Only trusted`, `Hidden`).
- **E2EE QUIC Transfers:** Mutual TLS 1.3 with persistent Ed25519 device keys, 4-emoji Short Authentication String (SAS), and BLAKE3 integrity verification.
- **Multi-File, Folders & Resume:** 4 MiB chunking and block bitmaps persisted in SQLite (`mattn/go-sqlite3`) with live MB/s + ETA readouts and cancel support.
- **QR & 6-Digit Code Pairing:** QR pairing + SPAKE2 (`gospake2`) 6-digit codes, key pinning, **"Mine"** auto-accept, key-mismatch hard block, and signed trust-list sync (`TRUST_SYNC`).
- **Clipboard & Text Sharing:** End-to-end encrypted text/URL sharing (up to 1 MB) with auto-copy for **"Mine"** devices.
- **Local Browser Link:** Temporary Wi-Fi HTTP share (`core/webshare`) for downloading or uploading from any browser without installing the app, with optional PIN and explicit unencrypted HTTP notice.
- **Biometric App Lock & OS Integrations:** Face ID / Touch ID / Windows Hello / Android biometrics (`local_auth`), desktop menu bar / tray (`tray_manager` + `window_manager`), Android/iOS OS share-in, and network diagnostics.

### Phase 2 & Recent Updates (v1.1.0-phase2)
- **Opt-in Internet Mode (Magic Wormhole):** Send/receive files, folders, and text across separate networks via `wormhole-william` using spoken wormhole codes (disabled by default; enable in **Settings** or **Send**).
- **Custom Device Name & Receive Folder:** Rename your device and choose any receive directory (with reset to default) in **Settings**, persisted in SQLite.
- **In-App Changelog & Polished UI:** Animated scanning radar (`PulseBeacon`), smooth tab transitions, interactive card feedback, multi-platform app icons, and an in-app **Changelog & release notes** viewer in **Settings → About**.

## Release Packaging & CI
- **CI Workflow:** [.github/workflows/ci.yml](.github/workflows/ci.yml) tests Go (`ubuntu-latest`, `macos-latest`, `windows-latest`), runs Flutter analyze/tests (`app-checks`), and builds release artifacts for macOS/iOS (`package-apple`), Android (`package-android`), and Windows (`package-windows`).
- **Windows Installer:** [packaging/windows/crosharing.iss](packaging/windows/crosharing.iss) (Inno Setup + Windows Private firewall rules for UDP `47771` & TCP `47772`).

## Development
See [CHANGELOG.md](CHANGELOG.md), [docs/SPEC.md](docs/SPEC.md), and [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

```zsh
# Go core tests
cd core && go test -v ./...

# Flutter analyze & tests
cd app && flutter analyze --no-fatal-infos && flutter test
```
