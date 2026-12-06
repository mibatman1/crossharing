.PHONY: test cli macos ios android windows linux clean

HOST_OS := $(shell uname -s)

test:
	go test -v ./...

cli:
	go build -o build/crosharing-cli ./cmd/crosharing-cli

# macOS universal static archive (or host-arch dylib for local dev)
macos:
	mkdir -p build/macos
	CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -buildmode=c-archive -o build/macos/libcrosharing_arm64.a ./cmd/libcrosharing
	CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 go build -buildmode=c-archive -o build/macos/libcrosharing_amd64.a ./cmd/libcrosharing
	lipo -create build/macos/libcrosharing_arm64.a build/macos/libcrosharing_amd64.a -output build/macos/libcrosharing.a
	CGO_ENABLED=1 go build -buildmode=c-shared -o build/macos/libcrosharing.dylib ./cmd/libcrosharing

# iOS device + simulator XCFramework
ios:
	mkdir -p build/ios/device build/ios/sim-arm64 build/ios/sim-amd64 build/ios/sim
	CGO_ENABLED=1 GOOS=ios GOARCH=arm64 SDK=iphoneos \
		CC="xcrun --sdk iphoneos clang -arch arm64 -miphoneos-version-min=15.0" \
		go build -buildmode=c-archive -o build/ios/device/libcrosharing.a ./cmd/libcrosharing
	CGO_ENABLED=1 GOOS=ios GOARCH=arm64 SDK=iphonesimulator \
		CC="xcrun --sdk iphonesimulator clang -arch arm64 -mios-simulator-version-min=15.0" \
		go build -buildmode=c-archive -o build/ios/sim-arm64/libcrosharing.a ./cmd/libcrosharing
	CGO_ENABLED=1 GOOS=ios GOARCH=amd64 SDK=iphonesimulator \
		CC="xcrun --sdk iphonesimulator clang -arch x86_64 -mios-simulator-version-min=15.0" \
		go build -buildmode=c-archive -o build/ios/sim-amd64/libcrosharing.a ./cmd/libcrosharing
	lipo -create build/ios/sim-arm64/libcrosharing.a build/ios/sim-amd64/libcrosharing.a -output build/ios/sim/libcrosharing.a
	rm -rf build/ios/Crosharing.xcframework
	xcodebuild -create-xcframework \
		-library build/ios/device/libcrosharing.a -headers include \
		-library build/ios/sim/libcrosharing.a -headers include \
		-output build/ios/Crosharing.xcframework

# Android shared libraries (requires ANDROID_NDK_HOME)
android:
	@test -n "$(ANDROID_NDK_HOME)" || (echo "ANDROID_NDK_HOME is not set" && exit 1)
	mkdir -p build/android/arm64-v8a build/android/armeabi-v7a build/android/x86_64
	CGO_ENABLED=1 GOOS=android GOARCH=arm64 \
		CC="$(ANDROID_NDK_HOME)/toolchains/llvm/prebuilt/$(HOST_OS_LOWER)-x86_64/bin/aarch64-linux-android26-clang" \
		go build -buildmode=c-shared -o build/android/arm64-v8a/libcrosharing.so ./cmd/libcrosharing
	CGO_ENABLED=1 GOOS=android GOARCH=arm \
		CC="$(ANDROID_NDK_HOME)/toolchains/llvm/prebuilt/$(HOST_OS_LOWER)-x86_64/bin/armv7a-linux-androideabi26-clang" \
		go build -buildmode=c-shared -o build/android/armeabi-v7a/libcrosharing.so ./cmd/libcrosharing
	CGO_ENABLED=1 GOOS=android GOARCH=amd64 \
		CC="$(ANDROID_NDK_HOME)/toolchains/llvm/prebuilt/$(HOST_OS_LOWER)-x86_64/bin/x86_64-linux-android26-clang" \
		go build -buildmode=c-shared -o build/android/x86_64/libcrosharing.so ./cmd/libcrosharing

windows:
	mkdir -p build/windows
	CGO_ENABLED=1 GOOS=windows GOARCH=amd64 go build -buildmode=c-shared -o build/windows/crosharing.dll ./cmd/libcrosharing

linux:
	mkdir -p build/linux
	CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -buildmode=c-shared -o build/linux/libcrosharing.so ./cmd/libcrosharing

clean:
	rm -rf build
