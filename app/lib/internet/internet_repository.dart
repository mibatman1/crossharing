import 'dart:async';

import 'package:flutter/foundation.dart';

import '../core_bridge/core_client.dart';

/// Immutable snapshot of a Phase 2 Magic Wormhole internet transfer session.
class WormholeSession {
  const WormholeSession({
    required this.sessionId,
    required this.direction,
    this.kind = '',
    this.name = '',
    this.code = '',
    this.state = 'waiting',
    this.bytesDone = 0,
    this.totalBytes = 0,
    this.savedPath = '',
    this.text = '',
    this.error = '',
  });

  final String sessionId;
  final String direction; // "send" | "receive"
  final String kind; // "file" | "dir" | "text"
  final String name;
  final String code;
  final String state; // "waiting" | "transferring" | "done" | "error" | "cancelled"
  final int bytesDone;
  final int totalBytes;
  final String savedPath;
  final String text;
  final String error;

  double? get progress =>
      totalBytes > 0 ? (bytesDone / totalBytes).clamp(0.0, 1.0) : null;

  factory WormholeSession.fromJson(Map<String, dynamic> json) {
    return WormholeSession(
      sessionId: (json['session_id'] ?? '') as String,
      direction: (json['direction'] ?? 'send') as String,
      kind: (json['kind'] ?? '') as String,
      name: (json['name'] ?? '') as String,
      code: (json['code'] ?? '') as String,
      state: (json['state'] ?? 'waiting') as String,
      bytesDone: (json['bytes_done'] as num?)?.toInt() ?? 0,
      totalBytes: (json['total_bytes'] as num?)?.toInt() ?? 0,
      savedPath: (json['saved_path'] ?? '') as String,
      text: (json['text'] ?? '') as String,
      error: (json['error'] ?? '') as String,
    );
  }
}

/// Manages opt-in internet send/receive transfers via Magic Wormhole relays.
class InternetRepository extends ChangeNotifier {
  InternetRepository(this._core) {
    _sub = _core.events.listen(_onEvent);
    loadStatus();
  }

  final CoreClient _core;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  bool _enabled = false;
  bool get enabled => _enabled;

  final Map<String, WormholeSession> _sessions = {};
  List<WormholeSession> get sessions =>
      _sessions.values.toList().reversed.toList();

  void _onEvent(Map<String, dynamic> event) {
    final type = event['type'];
    final payload = event['payload'];
    if (payload is! Map<String, dynamic>) return;

    if (type == 'wormhole_code' ||
        type == 'wormhole_progress' ||
        type == 'wormhole_done' ||
        type == 'wormhole_error') {
      final session = WormholeSession.fromJson(payload);
      if (session.sessionId.isNotEmpty) {
        _sessions[session.sessionId] = session;
        notifyListeners();
      }
    } else if (type == 'wormhole_text') {
      final id = (payload['session_id'] ?? '') as String;
      final text = (payload['text'] ?? '') as String;
      final existing = _sessions[id];
      if (existing != null) {
        _sessions[id] = WormholeSession(
          sessionId: existing.sessionId,
          direction: existing.direction,
          kind: 'text',
          name: existing.name,
          code: existing.code,
          state: 'done',
          bytesDone: existing.bytesDone,
          totalBytes: existing.totalBytes,
          text: text,
        );
        notifyListeners();
      }
    }
  }

  /// Syncs opt-in state and existing sessions from Go core.
  void loadStatus() {
    final resp = _core.call('internet_status');
    if (resp['ok'] == true && resp['result'] is Map<String, dynamic>) {
      final res = resp['result'] as Map<String, dynamic>;
      _enabled = (res['enabled'] as bool?) ?? false;
      final list = res['sessions'];
      if (list is List) {
        for (final item in list) {
          if (item is Map<String, dynamic>) {
            final s = WormholeSession.fromJson(item);
            if (s.sessionId.isNotEmpty) {
              _sessions[s.sessionId] = s;
            }
          }
        }
      }
      notifyListeners();
    }
  }

  /// Enables or disables opt-in internet mode (persisted in SQLite settings).
  bool setEnabled(bool value) {
    final resp = _core.call('set_internet_mode', {'enabled': value});
    if (resp['ok'] == true) {
      _enabled = value;
      notifyListeners();
      return true;
    }
    return false;
  }

  /// Starts an internet send for [paths] or [text].
  Map<String, dynamic> send({
    List<String> paths = const [],
    String text = '',
  }) {
    final resp = _core.call('internet_send', {
      'paths': paths,
      if (text.trim().isNotEmpty) 'text': text.trim(),
    });
    if (resp['ok'] == true && resp['result'] is Map<String, dynamic>) {
      final session = WormholeSession.fromJson(
        resp['result'] as Map<String, dynamic>,
      );
      if (session.sessionId.isNotEmpty) {
        _sessions[session.sessionId] = session;
        notifyListeners();
      }
    }
    return resp;
  }

  /// Starts receiving an internet transfer using a Magic Wormhole [code].
  Map<String, dynamic> receive(String code) {
    final resp = _core.call('internet_receive', {'code': code.trim()});
    if (resp['ok'] == true && resp['result'] is Map<String, dynamic>) {
      final session = WormholeSession.fromJson(
        resp['result'] as Map<String, dynamic>,
      );
      if (session.sessionId.isNotEmpty) {
        _sessions[session.sessionId] = session;
        notifyListeners();
      }
    }
    return resp;
  }

  /// Cancels an active wormhole session.
  void cancel(String sessionId) {
    _core.call('internet_cancel', {'session_id': sessionId});
    final existing = _sessions[sessionId];
    if (existing != null) {
      _sessions[sessionId] = WormholeSession(
        sessionId: existing.sessionId,
        direction: existing.direction,
        kind: existing.kind,
        name: existing.name,
        code: existing.code,
        state: 'cancelled',
        bytesDone: existing.bytesDone,
        totalBytes: existing.totalBytes,
      );
      notifyListeners();
    }
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
}
