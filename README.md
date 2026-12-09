# CroSharing

Serverless, end-to-end encrypted local file sharing for **Windows, macOS, iOS/iPadOS, Android, and Linux** from one **Flutter + Go** codebase. No servers, no accounts, no running costs.

## Features (v1.0)
- **Nearby Discovery:** Bonjour/mDNS (`_crosharing._udp`) + UDP multicast + manual IP fallback.
- **E2EE QUIC Transfers:** mutual TLS 1.3 with Ed25519 device keys, 4-emoji SAS verification, and BLAKE3 integrity.
- **Multi-File, Folders & Resume:** 4 MiB block bitmaps persisted in SQLite (`mattn/go-sqlite3`).
- **QR & 6-Digit Code Pairing:** SPAKE2 (`gospake2`), key pinning, **"Mine"** auto-accept, and signed trust-list import.
- **Clipboard & Text Sharing:** instant text/URL sharing with auto-copy for "Mine" devices.
- **Local Browser Link:** temporary Wi-Fi HTTP share (download or upload) with optional PIN.
- **Biometric App Lock & OS Integrations:** Face ID / Touch ID / Windows Hello (`local_auth`), desktop menu bar / tray, and Android/iOS share-in.

## Development
See [CHANGELOG.md](CHANGELOG.md), [docs/SPEC.md](docs/SPEC.md), and [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

```zsh
# Go core
cd core && go test -v ./...

# Flutter app
cd app && flutter test
```
