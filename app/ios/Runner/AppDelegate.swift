import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  private var shareChannel: FlutterMethodChannel?
  private var pendingPaths: [String] = []

  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    // Keep Go core C symbols linked so Dart's DynamicLibrary.process() can find them.
    _ = (cs_init, cs_set_event_callback, cs_call, cs_free, cs_shutdown)
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)

    let channel = FlutterMethodChannel(
      name: "com.crosharing/share_in",
      binaryMessenger: engineBridge.applicationRegistrar.messenger()
    )
    channel.setMethodCallHandler { [weak self] call, result in
      if call.method == "getInitialSharedFiles" {
        result(self?.pendingPaths ?? [])
        self?.pendingPaths = []
      } else {
        result(FlutterMethodNotImplemented)
      }
    }
    self.shareChannel = channel
  }

  override func application(
    _ app: UIApplication,
    open url: URL,
    options: [UIApplication.OpenURLOptionsKey: Any] = [:]
  ) -> Bool {
    guard url.isFileURL else {
      return super.application(app, open: url, options: options)
    }
    let accessed = url.startAccessingSecurityScopedResource()
    defer {
      if accessed { url.stopAccessingSecurityScopedResource() }
    }
    let tmpDir = FileManager.default.temporaryDirectory.appendingPathComponent("shared_in", isDirectory: true)
    try? FileManager.default.createDirectory(at: tmpDir, withIntermediateDirectories: true)
    let dest = tmpDir.appendingPathComponent(url.lastPathComponent)
    try? FileManager.default.removeItem(at: dest)
    if (try? FileManager.default.copyItem(at: url, to: dest)) != nil {
      pendingPaths = [dest.path]
      shareChannel?.invokeMethod("onSharedFiles", arguments: [dest.path])
      return true
    }
    return super.application(app, open: url, options: options)
  }
}
