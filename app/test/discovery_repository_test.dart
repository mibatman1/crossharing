import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/discovery/discovery_repository.dart';
import 'package:crosharing/discovery/go_discovery_provider.dart';
import 'package:crosharing/discovery/peer.dart';

/// Simple fake CoreClient for testing discovery without native libraries.
class _FakeCoreClient implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  final List<String> calls = [];

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) => 0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    calls.add(method);
    if (method == 'get_local_ips') {
      return {
        'ok': true,
        'result': {
          'ips': ['192.168.1.10'],
        },
      };
    }
    return {'ok': true};
  }

  void emitPeerFound(Map<String, dynamic> peerJson) {
    _events.add({'type': 'peer_found', 'payload': peerJson});
  }

  void emitPeerLost(String deviceId) {
    _events.add({
      'type': 'peer_lost',
      'payload': {'device_id': deviceId},
    });
  }

  @override
  void dispose() {
    _events.close();
  }
}

void main() {
  test('DiscoveryRepository merges, filters by visibility, and removes peers', () async {
    final fakeCore = _FakeCoreClient();
    final provider = GoDiscoveryProvider(fakeCore);
    final repo = DiscoveryRepository(core: fakeCore, providers: [provider]);
    addTearDown(() {
      repo.dispose();
      fakeCore.dispose();
    });

    await repo.start();
    expect(repo.localIps, ['192.168.1.10']);

    fakeCore.emitPeerFound({
      'device_id': 'p1',
      'name': 'Zebra Phone',
      'type': 'phone',
      'ip': '192.168.1.20',
      'port': 47771,
      'source': 'multicast',
      'is_trusted': false,
    });
    fakeCore.emitPeerFound({
      'device_id': 'p2',
      'name': 'Alpha Mac',
      'type': 'laptop',
      'ip': '192.168.1.21',
      'port': 47771,
      'source': 'mdns',
      'is_trusted': true,
    });
    await Future<void>.delayed(Duration.zero);

    // Sorted alphabetically by name.
    expect(repo.peers.map((p) => p.name).toList(), ['Alpha Mac', 'Zebra Phone']);

    // Trusted mode hides untrusted peers.
    await repo.setVisibility(VisibilityMode.trusted);
    expect(repo.peers.map((p) => p.name).toList(), ['Alpha Mac']);

    // Hidden mode hides everyone.
    await repo.setVisibility(VisibilityMode.hidden);
    expect(repo.peers, isEmpty);

    // Back to everyone, then lose p1.
    await repo.setVisibility(VisibilityMode.everyone);
    fakeCore.emitPeerLost('p1');
    await Future<void>.delayed(Duration.zero);
    expect(repo.peers.map((p) => p.name).toList(), ['Alpha Mac']);
  });
}
