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
  BonsoirDiscoveryProvider? _bonsoirProvider;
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
  String _defaultSaveDir = '';
  bool _superSpeed = false;
  ThemeMode _themeMode = ThemeMode.system;
  late String _deviceName;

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
      _defaultSaveDir = saveDir;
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

      // Restore any custom device_name or save_dir persisted in SQLite.
      final pingResp = core.call('ping');
      final pingRes = pingResp['result'];
      if (pingRes is Map) {
        final savedName = pingRes['device_name'] as String?;
        final savedDir = pingRes['save_dir'] as String?;
        if (savedName != null && savedName.isNotEmpty) {
          _deviceName = savedName;
        }
        if (savedDir != null && savedDir.isNotEmpty) {
          _saveDir = savedDir;
        }
        _superSpeed = (pingRes['super_speed'] as bool?) ?? false;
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
        final bonsoir = BonsoirDiscoveryProvider(
          deviceId: deviceId,
          deviceName: _deviceName,
          deviceType:
              Platform.isIOS || Platform.isAndroid ? 'phone' : 'laptop',
          port: listenPort,
        );
        _bonsoirProvider = bonsoir;
        providers.add(bonsoir);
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

  void _updateDeviceName(String newName) {
    final core = _core;
    if (core == null) return;
    final resp = core.call('set_device_name', {'device_name': newName});
    if (resp['ok'] == true && resp['result'] is Map) {
      final updated = (resp['result'] as Map)['device_name'] as String?;
      if (updated != null && updated.isNotEmpty) {
        _bonsoirProvider?.updateDeviceName(updated);
        if (mounted) setState(() => _deviceName = updated);
      }
    }
  }

  void _updateSaveDir(String newDir) {
    final core = _core;
    if (core == null) return;
    final resp = core.call('set_save_dir', {'save_dir': newDir});
    if (resp['ok'] == true && resp['result'] is Map) {
      final updated = (resp['result'] as Map)['save_dir'] as String?;
      if (updated != null && updated.isNotEmpty && mounted) {
        setState(() => _saveDir = updated);
      }
    }
  }

  void _updateSuperSpeed(bool enabled) {
    final core = _core;
    if (core == null) return;
    final resp = core.call('set_super_speed', {'enabled': enabled});
    if (resp['ok'] == true && mounted) {
      setState(() => _superSpeed = enabled);
    }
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
        defaultSaveDir: _defaultSaveDir,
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
        onDeviceNameChanged: _updateDeviceName,
        onSaveDirChanged: _updateSaveDir,
        superSpeed: _superSpeed,
        onSuperSpeedChanged: _updateSuperSpeed,
        onAddManualPeer: _goProvider?.addManualPeer,
        coreError: _coreError,
      ),
    );
  }
}
