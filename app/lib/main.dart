import 'dart:io';

import 'package:flutter/material.dart';

import 'core_bridge/core_client.dart';
import 'core_bridge/crosharing_bridge.dart';
import 'discovery/bonsoir_discovery_provider.dart';
import 'discovery/discovery_provider.dart';
import 'discovery/discovery_repository.dart';
import 'discovery/go_discovery_provider.dart';
import 'ui/home_screen.dart';

void main() {
  runApp(const CroSharingApp());
}

class CroSharingApp extends StatefulWidget {
  const CroSharingApp({super.key, this.coreClient});

  /// Optional override so tests can inject a fake CoreClient.
  final CoreClient? coreClient;

  @override
  State<CroSharingApp> createState() => _CroSharingAppState();
}

class _CroSharingAppState extends State<CroSharingApp> {
  CoreClient? _core;
  GoDiscoveryProvider? _goProvider;
  DiscoveryRepository? _repository;
  String? _coreError;
  late final String _deviceName;

  @override
  void initState() {
    super.initState();
    _deviceName = _defaultDeviceName();
    _setup();
  }

  void _setup() {
    try {
      final core = widget.coreClient ?? CroSharingBridge();
      _core = core;
      final rc = core.init(deviceName: _deviceName);
      if (rc != 0) {
        _coreError = 'Failed to initialize CroSharing core (rc=$rc).';
        return;
      }

      final goProvider = GoDiscoveryProvider(core);
      _goProvider = goProvider;

      final providers = <DiscoveryProvider>[goProvider];
      // Add native Bonjour/NSD/DNS-SD discovery when running the real app.
      if (widget.coreClient == null) {
        final ping = core.call('ping');
        final result = ping['result'];
        final deviceId = (result is Map ? result['device_id'] : null) as String? ?? '';
        providers.add(
          BonsoirDiscoveryProvider(
            deviceId: deviceId,
            deviceName: _deviceName,
            deviceType: Platform.isIOS || Platform.isAndroid ? 'phone' : 'laptop',
            port: 47771,
          ),
        );
      }

      _repository = DiscoveryRepository(
        core: core,
        providers: providers,
      )..start();
    } catch (e) {
      _coreError = 'Could not load CroSharing core: $e';
    }
  }

  String _defaultDeviceName() {
    try {
      final host = Platform.localHostname;
      if (host.isNotEmpty) {
        if (Platform.isIOS) return 'iPhone ($host)';
        return host;
      }
    } catch (_) {}
    return Platform.isIOS ? 'iPhone' : 'CroSharing Device';
  }

  @override
  void dispose() {
    _repository?.dispose();
    // Only dispose the core if we created it ourselves.
    if (widget.coreClient == null) {
      _core?.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'CroSharing',
      theme: ThemeData(
        colorScheme: ColorScheme.fromSeed(seedColor: Colors.indigo),
        useMaterial3: true,
      ),
      darkTheme: ThemeData(
        colorScheme: ColorScheme.fromSeed(
          seedColor: Colors.indigo,
          brightness: Brightness.dark,
        ),
        useMaterial3: true,
      ),
      home: HomeScreen(
        deviceName: _deviceName,
        repository: _repository,
        onAddManualPeer: _goProvider?.addManualPeer,
        coreError: _coreError,
      ),
    );
  }
}
