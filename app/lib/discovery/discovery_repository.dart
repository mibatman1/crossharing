import 'dart:async';

import 'package:flutter/foundation.dart';

import '../core_bridge/core_client.dart';
import 'discovery_provider.dart';
import 'peer.dart';

/// Combines peers from multiple DiscoveryProviders into one clean list
/// for the UI (Facade + Observer patterns).
class DiscoveryRepository extends ChangeNotifier {
  DiscoveryRepository({
    required CoreClient core,
    required List<DiscoveryProvider> providers,
  }) : _core = core,
       _providers = providers {
    for (final provider in _providers) {
      _subs.add(provider.onPeerFound.listen(_onPeerFound));
      _subs.add(provider.onPeerLost.listen(_onPeerLost));
    }
  }

  final CoreClient _core;
  final List<DiscoveryProvider> _providers;
  final List<StreamSubscription<dynamic>> _subs = [];
  final Map<String, Peer> _peers = {};

  VisibilityMode _visibility = VisibilityMode.everyone;
  List<String> _localIps = const [];

  VisibilityMode get visibility => _visibility;
  List<String> get localIps => _localIps;

  /// Returns visible peers sorted alphabetically by name.
  List<Peer> get peers {
    final visible = _peers.values.where((peer) {
      if (_visibility == VisibilityMode.hidden) return false;
      if (_visibility == VisibilityMode.trusted) return peer.isTrusted;
      return true;
    }).toList();

    visible.sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));
    return visible;
  }

  Future<void> start() async {
    refreshLocalIps();
    for (final provider in _providers) {
      await provider.start();
    }
  }

  Future<void> stop() async {
    for (final provider in _providers) {
      await provider.stop();
    }
  }

  void refreshLocalIps() {
    final resp = _core.call('get_local_ips');
    if (resp['ok'] == true && resp['result'] is Map) {
      final raw = (resp['result'] as Map)['ips'];
      if (raw is List) {
        _localIps = raw.whereType<String>().toList();
        notifyListeners();
      }
    }
  }

  Future<void> setVisibility(VisibilityMode mode) async {
    _visibility = mode;
    _core.call('set_visibility', {'visibility': mode.wireValue});
    if (mode == VisibilityMode.hidden) {
      await stop();
    } else {
      await start();
    }
    notifyListeners();
  }

  void _onPeerFound(Peer peer) {
    _peers[peer.deviceId] = peer;
    notifyListeners();
  }

  void _onPeerLost(String deviceId) {
    if (_peers.remove(deviceId) != null) {
      notifyListeners();
    }
  }

  @override
  void dispose() {
    for (final sub in _subs) {
      sub.cancel();
    }
    for (final provider in _providers) {
      provider.dispose();
    }
    super.dispose();
  }
}
