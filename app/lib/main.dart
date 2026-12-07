import 'dart:io';

import 'package:flutter/material.dart';
import 'package:path_provider/path_provider.dart';

import 'core_bridge/core_client.dart';
import 'core_bridge/crosharing_bridge.dart';
import 'discovery/bonsoir_discovery_provider.dart';
import 'discovery/discovery_provider.dart';
import 'discovery/discovery_repository.dart';
import 'discovery/go_discovery_provider.dart';
import 'internet/internet_repository.dart';
import 'pairing/pairing_repository.dart';
import 'platform/desktop_tray_service.dart';
import 'platform/share_in_service.dart';
import 'security/security_repository.dart';
import 'transfer/transfer_repository.dart';
import 'ui/app_shell.dart';
import 'ui/theme/app_theme.dart';
import 'webshare/browser_share_repository.dart';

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
  TransferRepository? _transferRepository;
  PairingRepository? _pairingRepository;
  BrowserShareRepository? _browserShareRepository;
  InternetRepository? _internetRepository;
  SecurityRepository? _securityRepository;
  DesktopTrayService? _trayService;
  ShareInService? _shareInService;
  String? _coreError;
  String _saveDir = '';
  ThemeMode _themeMode = ThemeMode.system;
  late final String _deviceName;

  @override
  void initState() {
    super.initState();
    _deviceName = _defaultDeviceName();
    _setup();
  }

  Future<void> _setup() async {
    try {
      final saveDir = await _resolveSaveDir();
      final dataDir = await _resolveDataDir();
      _saveDir = saveDir;
      final core = widget.coreClient ?? CroSharingBridge();
      _core = core;
      final rc = core.init(
        dataDir: dataDir,
        saveDir: saveDir,
        deviceName: _deviceName,
      );
      if (rc != 0) {
        if (mounted) {
          setState(() {
            _coreError = 'Failed to initialize CroSharing core (rc=$rc).';
          });
        }
        return;
      }

      final goProvider = GoDiscoveryProvider(core);
      _goProvider = goProvider;
      final transferRepo = TransferRepository(core);
      _transferRepository = transferRepo;
      final pairingRepo = PairingRepository(core)..load();
      _pairingRepository = pairingRepo;
      final browserShareRepo = BrowserShareRepository(core);
      _browserShareRepository = browserShareRepo;
      final internetRepo = InternetRepository(core);
      _internetRepository = internetRepo;
      final securityRepo = SecurityRepository(core);
      _securityRepository = securityRepo;
      if (widget.coreClient == null) {
        await securityRepo.load();
        final tray = DesktopTrayService();
        _trayService = tray;
        await tray.init(onQuit: () => core.dispose());
        final shareIn = ShareInService();
        _shareInService = shareIn;
        await shareIn.checkInitial();
      }

      final providers = <DiscoveryProvider>[goProvider];
      // Add native Bonjour/NSD/DNS-SD discovery when running the real app.
      if (widget.coreClient == null) {
        final ping = core.call('ping');
        final result = ping['result'];
        final deviceId =
            (result is Map ? result['device_id'] : null) as String? ?? '';
        final listenPort =
            (result is Map ? result['listen_port'] as num? : null)?.toInt() ??
                47771;
        providers.add(
          BonsoirDiscoveryProvider(
            deviceId: deviceId,
            deviceName: _deviceName,
            deviceType:
                Platform.isIOS || Platform.isAndroid ? 'phone' : 'laptop',
            port: listenPort,
          ),
        );
      }

      final repo = DiscoveryRepository(core: core, providers: providers);
      _repository = repo;
      await repo.start();
      if (mounted) {
        setState(() {});
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _coreError = 'Could not load CroSharing core: $e';
        });
      }
    }
  }

  Future<String> _resolveDataDir() async {
    if (widget.coreClient != null) return '';
    try {
      final support = await getApplicationSupportDirectory();
      await support.create(recursive: true);
      return support.path;
    } catch (_) {
      return '';
    }
  }

  Future<String> _resolveSaveDir() async {
    if (widget.coreClient != null) return '';
    try {
      if (Platform.isIOS) {
        final docs = await getApplicationDocumentsDirectory();
        return docs.path;
      }
      final downloads = await getDownloadsDirectory();
      if (downloads != null) {
        return '${downloads.path}${Platform.pathSeparator}CroSharing';
      }
      final docs = await getApplicationDocumentsDirectory();
      return '${docs.path}${Platform.pathSeparator}CroSharing';
    } catch (_) {
      return '';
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
    _trayService?.dispose();
    _shareInService?.dispose();
    _securityRepository?.dispose();
    _internetRepository?.dispose();
    _browserShareRepository?.dispose();
    _pairingRepository?.dispose();
    _transferRepository?.dispose();
    _repository?.dispose();
    if (widget.coreClient == null) {
      _core?.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'CroSharing',
      debugShowCheckedModeBanner: false,
      theme: AppTheme.light(),
      darkTheme: AppTheme.dark(),
      themeMode: _themeMode,
      home: AppShell(
        deviceName: _deviceName,
        saveDir: _saveDir,
        discovery: _repository,
        transfers: _transferRepository,
        pairing: _pairingRepository,
        browserShare: _browserShareRepository,
        internet: _internetRepository,
        security: _securityRepository,
        shareIn: _shareInService,
        trayActive: _trayService?.isActive ?? false,
        themeMode: _themeMode,
        onThemeModeChanged: (mode) => setState(() => _themeMode = mode),
        onAddManualPeer: _goProvider?.addManualPeer,
        coreError: _coreError,
      ),
    );
  }
}
