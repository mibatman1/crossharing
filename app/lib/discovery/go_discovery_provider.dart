import 'dart:async';
import 'dart:io';

import '../core_bridge/core_client.dart';
import 'discovery_provider.dart';
import 'peer.dart';

/// DiscoveryProvider that uses the Go core's UDP multicast & manual-IP engine.
class GoDiscoveryProvider implements DiscoveryProvider {
  GoDiscoveryProvider(this._core) {
    _sub = _core.events.listen(_handleCoreEvent);
  }

  final CoreClient _core;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  final StreamController<Peer> _foundCtrl = StreamController<Peer>.broadcast();
  final StreamController<String> _lostCtrl = StreamController<String>.broadcast();

  @override
  Stream<Peer> get onPeerFound => _foundCtrl.stream;

  @override
  Stream<String> get onPeerLost => _lostCtrl.stream;

  void _handleCoreEvent(Map<String, dynamic> event) {
    final type = event['type'];
    final payload = event['payload'];
    if (payload is! Map<String, dynamic>) return;

    if (type == 'peer_found') {
      final peer = Peer.fromJson(payload);
      if (peer.deviceId.isNotEmpty) {
        _foundCtrl.add(peer);
      }
    } else if (type == 'peer_lost') {
      final id = payload['device_id'];
      if (id is String && id.isNotEmpty) {
        _lostCtrl.add(id);
      }
    }
  }

  @override
  Future<void> start() async {
    // iOS blocks raw UDP multicast unless Apple grants a special entitlement,
    // so we disable multicast on iOS and rely on Bonjour + manual IP/QR there.
    final enableMulticast = !Platform.isIOS;
    _core.call('start_discovery', {'enable_multicast': enableMulticast});
  }

  @override
  Future<void> stop() async {
    _core.call('stop_discovery');
  }

  /// Adds a peer manually by IP and port (fallback when discovery is blocked).
  Map<String, dynamic> addManualPeer({
    required String ip,
    int port = 47771,
    String name = '',
  }) {
    return _core.call('add_manual_peer', {
      'ip': ip.trim(),
      'port': port,
      if (name.trim().isNotEmpty) 'name': name.trim(),
    });
  }

  @override
  void dispose() {
    _sub.cancel();
    _foundCtrl.close();
    _lostCtrl.close();
  }
}
