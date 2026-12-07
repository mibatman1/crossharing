import 'dart:async';

import 'package:flutter/foundation.dart';

import '../core_bridge/core_client.dart';

/// Snapshot of the temporary local HTTP share server.
class BrowserShareStatus {
  const BrowserShareStatus({
    required this.active,
    this.url = '',
    this.mode = 'download',
    this.port = 0,
    this.hasPin = false,
  });

  final bool active;
  final String url;
  final String mode; // "download" | "upload"
  final int port;
  final bool hasPin;

  factory BrowserShareStatus.fromJson(Map<String, dynamic> json) {
    return BrowserShareStatus(
      active: (json['active'] as bool?) ?? false,
      url: (json['url'] ?? '') as String,
      mode: (json['mode'] ?? 'download') as String,
      port: (json['port'] as num?)?.toInt() ?? 0,
      hasPin: (json['has_pin'] as bool?) ?? false,
    );
  }
}

/// Manages starting and stopping the temporary local HTTP browser share server.
class BrowserShareRepository extends ChangeNotifier {
  BrowserShareRepository(this._core) {
    _sub = _core.events.listen((event) {
      final type = event['type'];
      final payload = event['payload'];
      if (type == 'browser_share_started' && payload is Map<String, dynamic>) {
        _status = BrowserShareStatus.fromJson(payload);
        notifyListeners();
      } else if (type == 'browser_share_stopped') {
        _status = const BrowserShareStatus(active: false);
        notifyListeners();
      }
    });
  }

  final CoreClient _core;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  BrowserShareStatus _status = const BrowserShareStatus(active: false);
  BrowserShareStatus get status => _status;

  /// Starts sharing [paths] for download, or starts an upload page if mode == "upload".
  Map<String, dynamic> start({
    required String mode,
    List<String> paths = const [],
    String pin = '',
  }) {
    final resp = _core.call('start_browser_share', {
      'mode': mode,
      'paths': paths,
      if (pin.trim().isNotEmpty) 'pin': pin.trim(),
    });
    if (resp['ok'] == true && resp['result'] is Map<String, dynamic>) {
      _status = BrowserShareStatus.fromJson(
        resp['result'] as Map<String, dynamic>,
      );
      notifyListeners();
    }
    return resp;
  }

  void stop() {
    _core.call('stop_browser_share');
    _status = const BrowserShareStatus(active: false);
    notifyListeners();
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
}
