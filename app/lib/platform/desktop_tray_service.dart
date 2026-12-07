import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:tray_manager/legacy.dart';
import 'package:window_manager/legacy.dart';

/// Sets up the macOS menu bar / Windows & Linux system tray icon and keeps
/// CroSharing running in the background when the user closes the window.
class DesktopTrayService with TrayListener, WindowListener {
  VoidCallback? _onQuit;
  bool _initialized = false;

  bool get isSupported =>
      !kIsWeb && (Platform.isMacOS || Platform.isWindows || Platform.isLinux);

  bool get isActive => _initialized;

  Future<void> init({VoidCallback? onQuit}) async {
    if (!isSupported || _initialized) return;
    _onQuit = onQuit;
    try {
      await windowManager.ensureInitialized();
      await windowManager.setPreventClose(true);
      windowManager.addListener(this);

      final iconPath = Platform.isWindows
          ? 'assets/tray_icon.ico'
          : 'assets/tray_icon.png';
      await trayManager.setIcon(iconPath);
      await trayManager.setToolTip('CroSharing — Ready on local Wi-Fi');
      await trayManager.setContextMenu(
        Menu(
          items: [
            MenuItem(key: 'show', label: 'Show CroSharing'),
            MenuItem(key: 'hide', label: 'Hide to tray'),
            MenuItem.separator(),
            MenuItem(key: 'quit', label: 'Quit CroSharing'),
          ],
        ),
      );
      trayManager.addListener(this);
      _initialized = true;
    } catch (_) {
      // Headless or unsupported desktop environment: continue without tray.
    }
  }

  @override
  void onWindowClose() async {
    // Hide to the menu bar / tray instead of quitting so incoming transfers keep listening.
    await windowManager.hide();
  }

  @override
  void onTrayIconMouseDown() async {
    await windowManager.show();
    await windowManager.focus();
  }

  @override
  void onTrayIconRightMouseDown() async {
    await trayManager.popUpContextMenu();
  }

  @override
  void onTrayMenuItemClick(MenuItem menuItem) async {
    switch (menuItem.key) {
      case 'show':
        await windowManager.show();
        await windowManager.focus();
        break;
      case 'hide':
        await windowManager.hide();
        break;
      case 'quit':
        _onQuit?.call();
        await windowManager.setPreventClose(false);
        await windowManager.close();
        exit(0);
    }
  }

  void dispose() {
    if (!_initialized) return;
    trayManager.removeListener(this);
    windowManager.removeListener(this);
    _initialized = false;
  }
}
