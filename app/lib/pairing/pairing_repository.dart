import 'dart:async';

import 'package:flutter/foundation.dart';

import '../core_bridge/core_client.dart';
import 'pairing_models.dart';

/// Manages QR pairing, 6-digit SPAKE2 code pairing, and the trusted devices list.
class PairingRepository extends ChangeNotifier {
  PairingRepository(this._core) {
    _sub = _core.events.listen((event) {
      if (event['type'] == 'peer_paired') {
        refreshTrusted();
      }
    });
  }

  final CoreClient _core;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  List<TrustedDevice> _trusted = const [];
  String _qrUri = '';
  String _fingerprint = '';
  String? _activeCode;

  List<TrustedDevice> get trusted => _trusted;
  String get qrUri => _qrUri;
  String get fingerprint => _fingerprint;
  String? get activeCode => _activeCode;

  /// Loads the QR URI, this device's fingerprint, and the trusted device list.
  void load() {
    final qr = _core.call('get_pairing_qr');
    if (qr['ok'] == true && qr['result'] is Map) {
      final res = qr['result'] as Map;
      _qrUri = (res['uri'] ?? '') as String;
      _fingerprint = (res['fingerprint'] ?? '') as String;
    }
    refreshTrusted();
  }

  void refreshTrusted() {
    final resp = _core.call('list_trusted');
    if (resp['ok'] == true && resp['result'] is Map) {
      final raw = (resp['result'] as Map)['devices'];
      if (raw is List) {
        _trusted = raw
            .whereType<Map<String, dynamic>>()
            .map(TrustedDevice.fromJson)
            .toList();
        notifyListeners();
      }
    }
  }

  String? startCodePairing() {
    final resp = _core.call('start_code_pairing');
    if (resp['ok'] == true && resp['result'] is Map) {
      _activeCode = (resp['result'] as Map)['code'] as String?;
      notifyListeners();
      return _activeCode;
    }
    return null;
  }

  Map<String, dynamic> pairByQR(String uri, {bool isMine = false}) {
    final resp = _core.call('pair_by_qr', {'uri': uri.trim(), 'is_mine': isMine});
    if (resp['ok'] == true) refreshTrusted();
    return resp;
  }

  Map<String, dynamic> pairWithCode({
    required String ip,
    required int port,
    required String code,
    bool isMine = false,
  }) {
    final resp = _core.call('pair_with_code', {
      'ip': ip.trim(),
      'port': port,
      'code': code.trim(),
      'is_mine': isMine,
    });
    if (resp['ok'] == true) refreshTrusted();
    return resp;
  }

  void setDeviceMine(String deviceId, bool isMine) {
    _core.call('set_device_mine', {'device_id': deviceId, 'is_mine': isMine});
    refreshTrusted();
  }

  void removeTrusted(String deviceId) {
    _core.call('remove_trusted', {'device_id': deviceId});
    refreshTrusted();
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
}
