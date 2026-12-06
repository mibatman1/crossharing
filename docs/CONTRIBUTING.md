# Contributing to CroSharing

## Team & Ownership
- **Dev A (macOS + iOS):** `app/lib/platform/apple/`, `app/ios/`, `app/macos/`, Go `transport/` & `engine/`
- **Dev B (Android + Windows):** `app/lib/platform/android/`, `app/lib/platform/windows/`, `app/android/`, `app/windows/`, Go `pairing/`, `store/`, `webshare/`, `netif/`
- **Shared contracts (both must approve):** `core/include/crosharing.h`, `docs/protocol.md`

## Local Setup

### Go core
```zsh
cd core
go test -v ./...
make macos   # or make android / make windows / make linux
```

### Flutter app
```zsh
cd app
flutter pub get
flutter analyze
flutter test
```
