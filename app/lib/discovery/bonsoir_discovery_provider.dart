import 'dart:async';
import 'dart:io';

import 'package:bonsoir/bonsoir.dart';

import 'discovery_provider.dart';
import 'peer.dart';

/// DiscoveryProvider that uses Apple Bonjour / Android NSD / Windows DNS-SD
/// via the `bonsoir` plugin to advertise and find `_crosharing._udp` services.
class BonsoirDiscoveryProvider implements DiscoveryProvider {
  BonsoirDiscoveryProvider({
    required this.deviceId,
    required this.deviceName,
    required this.deviceType,
    required this.port,
  });

  static const String serviceType = '_crosharing._udp';

  final String deviceId;
  String deviceName;
  final String deviceType;
  final int port;

  final StreamController<Peer> _foundCtrl = StreamController<Peer>.broadcast();
  final StreamController<String> _lostCtrl = StreamController<String>.broadcast();

  BonsoirBroadcast? _broadcast;
  BonsoirDiscovery? _discovery;
  StreamSubscription<BonsoirDiscoveryEvent>? _discoverySub;
  bool _running = false;

  @override
  Stream<Peer> get onPeerFound => _foundCtrl.stream;

  @override
  Stream<String> get onPeerLost => _lostCtrl.stream;

  @override
  Future<void> start() async {
    if (_running) return;
    _running = true;

    try {
      // 1. Advertise this device on the local network via mDNS/Bonjour.
      // Including a short ID suffix in the service name prevents Bonjour name
      // collisions when two devices share a hostname (e.g. Mac + iOS Simulator).
      final shortId = deviceId.length > 6 ? deviceId.substring(0, 6) : deviceId;
      final service = BonsoirService(
        name: '$deviceName ($shortId)',
        type: serviceType,
        port: port,
        attributes: {
          'v': '1',
          'id': deviceId,
          'name': deviceName,
          'type': deviceType,
        },
      );
      _broadcast = BonsoirBroadcast(service: service);
      await _broadcast!.initialize();
      await _broadcast!.start();

      // 2. Browse for other CroSharing devices advertising `_crosharing._udp`.
      _discovery = BonsoirDiscovery(type: serviceType);
      await _discovery!.initialize();
      _discoverySub = _discovery!.eventStream?.listen(_onDiscoveryEvent);
      await _discovery!.start();
    } catch (_) {
      // On environments without mDNS (e.g. headless test runners), stay quiet;
      // manual IP and multicast fallbacks remain active.
      _running = false;
    }
  }

  /// Updates the advertised mDNS device name by restarting the broadcast.
  Future<void> updateDeviceName(String newName) async {
    final trimmed = newName.trim();
    if (trimmed.isEmpty || trimmed == deviceName) return;
    deviceName = trimmed;
    if (!_running) return;
    try {
      await _broadcast?.stop();
      final shortId = deviceId.length > 6 ? deviceId.substring(0, 6) : deviceId;
      final service = BonsoirService(
        name: '$deviceName ($shortId)',
        type: serviceType,
        port: port,
        attributes: {
          'v': '1',
          'id': deviceId,
          'name': deviceName,
          'type': deviceType,
        },
      );
      _broadcast = BonsoirBroadcast(service: service);
      await _broadcast!.initialize();
      await _broadcast!.start();
    } catch (_) {}
  }

  void _onDiscoveryEvent(BonsoirDiscoveryEvent event) {
    if (event is BonsoirDiscoveryServiceFoundEvent) {
      // Ask Bonjour to resolve the IP address and TXT attributes.
      final resolver = _discovery?.serviceResolver;
      if (resolver != null) {
        event.service.resolve(resolver);
      }
      return;
    }

    if (event is BonsoirDiscoveryServiceResolvedEvent ||
        event is BonsoirDiscoveryServiceUpdatedEvent) {
      final service = event.service;
      if (service == null) return;
      final peer = _peerFromService(service);
      if (peer != null) {
        _foundCtrl.add(peer);
      }
      return;
    }

    if (event is BonsoirDiscoveryServiceLostEvent) {
      final id = event.service.attributes['id'];
      if (id != null && id.isNotEmpty && id != deviceId) {
        _lostCtrl.add(id);
      }
    }
  }

  Peer? _peerFromService(BonsoirService service) {
    final attrs = service.attributes;
    final id = attrs['id'] ?? '';
    // Ignore our own advertisement.
    if (id.isEmpty || id == deviceId) return null;

    // Prefer an IPv4 address if Bonjour gave us one, otherwise use the first
    // resolved address or the `.local` hostname.
    final ip = _pickBestAddress(service);
    if (ip.isEmpty) return null;

    return Peer(
      deviceId: id,
      name: attrs['name'] ?? service.name,
      type: attrs['type'] ?? 'unknown',
      ip: ip,
      port: service.port > 0 ? service.port : 47771,
      source: 'mdns',
    );
  }

  String _pickBestAddress(BonsoirService service) {
    for (final addr in service.hostAddresses) {
      final parsed = InternetAddress.tryParse(addr);
      if (parsed != null && parsed.type == InternetAddressType.IPv4) {
        return addr;
      }
    }
    if (service.hostAddresses.isNotEmpty) {
      return service.hostAddresses.first;
    }
    return service.hostname ?? '';
  }

  @override
  Future<void> stop() async {
    _running = false;
    await _discoverySub?.cancel();
    _discoverySub = null;
    await _discovery?.stop();
    _discovery = null;
    await _broadcast?.stop();
    _broadcast = null;
  }

  @override
  void dispose() {
    stop();
    _foundCtrl.close();
    _lostCtrl.close();
  }
}
