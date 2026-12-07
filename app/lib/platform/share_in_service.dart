import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// Receives files shared into CroSharing from the OS (Android Share menu,
/// iOS "Open in CroSharing", etc.) and holds them for the Send tab.
class ShareInService extends ChangeNotifier {
  ShareInService() {
    _channel.setMethodCallHandler(_handleCall);
  }

  static const _channel = MethodChannel('com.crosharing/share_in');

  final List<String> _pendingPaths = [];
  List<String> get pendingPaths => List.unmodifiable(_pendingPaths);

  Future<void> checkInitial() async {
    try {
      final initial = await _channel
          .invokeListMethod<String>('getInitialSharedFiles')
          .timeout(const Duration(milliseconds: 400), onTimeout: () => null);
      if (initial != null && initial.isNotEmpty) {
        _addPaths(initial);
      }
    } catch (_) {
      // Unsupported on desktop/headless tests.
    }
  }

  Future<dynamic> _handleCall(MethodCall call) async {
    if (call.method == 'onSharedFiles' && call.arguments is List) {
      final paths = (call.arguments as List).whereType<String>().toList();
      _addPaths(paths);
    }
  }

  void _addPaths(List<String> paths) {
    var added = false;
    for (final p in paths) {
      if (p.isNotEmpty && !_pendingPaths.contains(p)) {
        _pendingPaths.add(p);
        added = true;
      }
    }
    if (added) {
      notifyListeners();
    }
  }

  /// Takes and clears any queued shared-in file paths.
  List<String> consumePending() {
    if (_pendingPaths.isEmpty) return const [];
    final copy = List<String>.of(_pendingPaths);
    _pendingPaths.clear();
    return copy;
  }
}
