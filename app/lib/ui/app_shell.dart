import 'package:flutter/material.dart';

import '../discovery/discovery_repository.dart';
import '../internet/internet_repository.dart';
import '../pairing/pairing_repository.dart';
import '../platform/share_in_service.dart';
import '../security/security_repository.dart';
import '../transfer/transfer_models.dart';
import '../transfer/transfer_repository.dart';
import '../webshare/browser_share_repository.dart';
import 'tabs/activity_tab.dart';
import 'tabs/devices_tab.dart';
import 'tabs/nearby_tab.dart';
import 'tabs/send_tab.dart';
import 'tabs/settings_tab.dart';
import 'widgets/lock_screen.dart';

/// Adaptive navigation shell:
/// - Wide screens (>= 720 px, Mac / Windows / iPad landscape): left sidebar rail
/// - Narrow screens (< 720 px, iPhone / Android): bottom navigation bar
/// Also presents the incoming file-offer dialog with the 4-emoji SAS check.
class AppShell extends StatefulWidget {
  const AppShell({
    super.key,
    required this.deviceName,
    required this.saveDir,
    this.defaultSaveDir = '',
    required this.discovery,
    required this.transfers,
    required this.pairing,
    this.browserShare,
    this.internet,
    this.security,
    this.shareIn,
    this.trayActive = false,
    required this.themeMode,
    required this.onThemeModeChanged,
    this.onDeviceNameChanged,
    this.onSaveDirChanged,
    this.superSpeed = false,
    this.onSuperSpeedChanged,
    this.onAddManualPeer,
    this.coreError,
  });

  final String deviceName;
  final String saveDir;
  final String defaultSaveDir;
  final DiscoveryRepository? discovery;
  final TransferRepository? transfers;
  final PairingRepository? pairing;
  final BrowserShareRepository? browserShare;
  final InternetRepository? internet;
  final SecurityRepository? security;
  final ShareInService? shareIn;
  final bool trayActive;
  final ThemeMode themeMode;
  final ValueChanged<ThemeMode> onThemeModeChanged;
  final ValueChanged<String>? onDeviceNameChanged;
  final ValueChanged<String>? onSaveDirChanged;
  final bool superSpeed;
  final ValueChanged<bool>? onSuperSpeedChanged;
  final AddManualPeerFn? onAddManualPeer;
  final String? coreError;

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> with SingleTickerProviderStateMixin {
  int _selectedIndex = 0;
  String? _shownDialogTransferId;
  late final AnimationController _tabController;

  static const _tabTitles = [
    'CroSharing',
    'Send',
    'Activity',
    'Devices',
    'Settings',
  ];

  @override
  void initState() {
    super.initState();
    _tabController = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 200),
      value: 1.0,
    );
    widget.transfers?.addListener(_checkIncomingOffer);
    widget.shareIn?.addListener(_onSharedFilesArrived);
  }

  @override
  void didUpdateWidget(covariant AppShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.transfers != widget.transfers) {
      oldWidget.transfers?.removeListener(_checkIncomingOffer);
      widget.transfers?.addListener(_checkIncomingOffer);
    }
    if (oldWidget.shareIn != widget.shareIn) {
      oldWidget.shareIn?.removeListener(_onSharedFilesArrived);
      widget.shareIn?.addListener(_onSharedFilesArrived);
    }
  }

  @override
  void dispose() {
    _tabController.dispose();
    widget.shareIn?.removeListener(_onSharedFilesArrived);
    widget.transfers?.removeListener(_checkIncomingOffer);
    super.dispose();
  }

  void _selectTab(int index) {
    if (index == _selectedIndex) return;
    setState(() => _selectedIndex = index);
    _tabController.forward(from: 0);
  }

  void _onSharedFilesArrived() {
    if ((widget.shareIn?.pendingPaths.isNotEmpty ?? false) && mounted) {
      // Jump straight to the Send tab when files arrive from the OS share sheet.
      _selectTab(1);
    }
  }

  void _checkIncomingOffer() {
    final incoming = widget.transfers?.nextIncoming;
    if (incoming == null || incoming.transferId == _shownDialogTransferId) {
      return;
    }
    _shownDialogTransferId = incoming.transferId;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        _showIncomingDialog(incoming);
      }
    });
  }

  Future<void> _showIncomingDialog(IncomingTransferRequest req) async {
    final scheme = Theme.of(context).colorScheme;
    final accept = await showDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (ctx) => AlertDialog(
        title: Text(
          req.fileCount > 1
              ? '${req.peerName} wants to send ${req.fileCount} files'
              : '${req.peerName} wants to send a file',
          style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
        ),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${req.fileName}  •  ${formatBytes(req.fileSize)}',
              style: const TextStyle(fontSize: 13.5),
            ),
            if (req.sasEmojis.isNotEmpty) ...[
              const SizedBox(height: 16),
              Text(
                'Confirm matching emojis on both screens:',
                style: TextStyle(fontSize: 12, color: scheme.onSurfaceVariant),
              ),
              const SizedBox(height: 8),
              Container(
                width: double.infinity,
                padding: const EdgeInsets.symmetric(vertical: 10),
                decoration: BoxDecoration(
                  color: scheme.surfaceContainerLow,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: scheme.outlineVariant),
                ),
                child: Text(
                  req.sasEmojis,
                  textAlign: TextAlign.center,
                  style: const TextStyle(fontSize: 26, letterSpacing: 6),
                ),
              ),
            ],
          ],
        ),
        actions: [
          OutlinedButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('Decline'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Accept'),
          ),
        ],
      ),
    );

    _shownDialogTransferId = null;
    widget.transfers?.respond(
      transferId: req.transferId,
      accept: accept ?? false,
    );
  }

  Widget _activityIcon(IconData icon, int activeCount) {
    if (activeCount <= 0) return Icon(icon);
    return Badge.count(count: activeCount, child: Icon(icon));
  }

  @override
  Widget build(BuildContext context) {
    final discovery = widget.discovery;
    if (discovery == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('CroSharing')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Text(
              widget.coreError ?? 'Starting CroSharing...',
              textAlign: TextAlign.center,
            ),
          ),
        ),
      );
    }

    final listenables = <Listenable>[
      discovery,
      if (widget.transfers != null) widget.transfers!,
      if (widget.pairing != null) widget.pairing!,
      if (widget.browserShare != null) widget.browserShare!,
      if (widget.security != null) widget.security!,
    ];

    return AnimatedBuilder(
      animation: Listenable.merge(listenables),
      builder: (context, _) {
        if (widget.security?.locked == true) {
          return LockScreen(onUnlock: () => widget.security!.unlock());
        }
        final activeCount = widget.transfers?.activeCount ?? 0;
        final trusted = widget.pairing?.trusted ?? const [];

        final pages = [
          NearbyTab(
            deviceName: widget.deviceName,
            discovery: discovery,
            transfers: widget.transfers,
            browserShare: widget.browserShare,
            trustedDevices: trusted,
            onAddManualPeer: widget.onAddManualPeer,
          ),
          SendTab(
            discovery: discovery,
            transfers: widget.transfers,
            browserShare: widget.browserShare,
            internet: widget.internet,
            shareIn: widget.shareIn,
            trustedDevices: trusted,
          ),
          ActivityTab(transfers: widget.transfers),
          DevicesTab(
            pairing: widget.pairing,
            nearbyPeers: discovery.peers,
          ),
          SettingsTab(
            deviceName: widget.deviceName,
            fingerprint: widget.pairing?.fingerprint ?? '',
            saveDir: widget.saveDir,
            defaultSaveDir: widget.defaultSaveDir,
            discovery: discovery,
            security: widget.security,
            internet: widget.internet,
            trayActive: widget.trayActive,
            themeMode: widget.themeMode,
            onThemeModeChanged: widget.onThemeModeChanged,
            onDeviceNameChanged: widget.onDeviceNameChanged,
            onSaveDirChanged: widget.onSaveDirChanged,
            superSpeed: widget.superSpeed,
            onSuperSpeedChanged: widget.onSuperSpeedChanged,
          ),
        ];

        final content = Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 960),
            child: AnimatedBuilder(
              animation: _tabController,
              builder: (context, child) {
                final t = Curves.easeOutCubic.transform(_tabController.value);
                return Opacity(
                  opacity: t,
                  child: Transform.translate(
                    offset: Offset(0, (1 - t) * 8),
                    child: child,
                  ),
                );
              },
              child: IndexedStack(
                index: _selectedIndex,
                children: pages,
              ),
            ),
          ),
        );

        return LayoutBuilder(
          builder: (context, constraints) {
            final isDesktopWide = constraints.maxWidth >= 720;
            final scheme = Theme.of(context).colorScheme;

            if (isDesktopWide) {
              return Scaffold(
                body: Row(
                  children: [
                    SafeArea(
                      child: SizedBox(
                        width: 216,
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Padding(
                              padding: const EdgeInsets.fromLTRB(20, 20, 16, 12),
                              child: Row(
                                children: [
                                  Icon(
                                    Icons.bolt_rounded,
                                    color: scheme.primary,
                                    size: 22,
                                  ),
                                  const SizedBox(width: 8),
                                  const Flexible(
                                    child: Text(
                                      'CroSharing',
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: TextStyle(
                                        fontSize: 16,
                                        fontWeight: FontWeight.w700,
                                        letterSpacing: -0.3,
                                      ),
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            Expanded(
                              child: NavigationRail(
                                extended: true,
                                minExtendedWidth: 216,
                                selectedIndex: _selectedIndex,
                                onDestinationSelected: _selectTab,
                                destinations: [
                                  const NavigationRailDestination(
                                    icon: Icon(Icons.radar_outlined),
                                    selectedIcon: Icon(Icons.radar_rounded),
                                    label: Text('Nearby'),
                                  ),
                                  const NavigationRailDestination(
                                    icon: Icon(Icons.send_outlined),
                                    selectedIcon: Icon(Icons.send_rounded),
                                    label: Text('Send'),
                                  ),
                                  NavigationRailDestination(
                                    icon: _activityIcon(
                                      Icons.swap_vert_rounded,
                                      activeCount,
                                    ),
                                    selectedIcon: _activityIcon(
                                      Icons.swap_vert_rounded,
                                      activeCount,
                                    ),
                                    label: const Text('Activity'),
                                  ),
                                  const NavigationRailDestination(
                                    icon: Icon(Icons.devices_outlined),
                                    selectedIcon: Icon(Icons.devices_rounded),
                                    label: Text('Devices'),
                                  ),
                                  const NavigationRailDestination(
                                    icon: Icon(Icons.tune_rounded),
                                    selectedIcon: Icon(Icons.tune_rounded),
                                    label: Text('Settings'),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(
                      child: SafeArea(child: content),
                    ),
                  ],
                ),
              );
            }

            // Mobile / narrow window layout: clean top bar + bottom NavigationBar.
            return Scaffold(
              appBar: AppBar(
                title: Text(_tabTitles[_selectedIndex]),
              ),
              body: content,
              bottomNavigationBar: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Divider(height: 1),
                  NavigationBar(
                    selectedIndex: _selectedIndex,
                    onDestinationSelected: _selectTab,
                    destinations: [
                      const NavigationDestination(
                        icon: Icon(Icons.radar_outlined),
                        selectedIcon: Icon(Icons.radar_rounded),
                        label: 'Nearby',
                      ),
                      const NavigationDestination(
                        icon: Icon(Icons.send_outlined),
                        selectedIcon: Icon(Icons.send_rounded),
                        label: 'Send',
                      ),
                      NavigationDestination(
                        icon: _activityIcon(
                          Icons.swap_vert_rounded,
                          activeCount,
                        ),
                        selectedIcon: _activityIcon(
                          Icons.swap_vert_rounded,
                          activeCount,
                        ),
                        label: 'Activity',
                      ),
                      const NavigationDestination(
                        icon: Icon(Icons.devices_outlined),
                        selectedIcon: Icon(Icons.devices_rounded),
                        label: 'Devices',
                      ),
                      const NavigationDestination(
                        icon: Icon(Icons.tune_rounded),
                        selectedIcon: Icon(Icons.tune_rounded),
                        label: 'Settings',
                      ),
                    ],
                  ),
                ],
              ),
            );
          },
        );
      },
    );
  }
}
