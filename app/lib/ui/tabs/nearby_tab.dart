import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../discovery/discovery_repository.dart';
import '../../discovery/peer.dart';
import '../../pairing/pairing_models.dart';
import '../../transfer/transfer_repository.dart';
import '../../webshare/browser_share_repository.dart';
import '../widgets/browser_share_card.dart';
import '../widgets/device_card.dart';
import '../widgets/empty_state_card.dart';
import '../widgets/section_header.dart';
import '../widgets/status_pill.dart';
import '../widgets/transfer_card.dart';

/// Callback used when the user adds a peer manually by IP address.
typedef AddManualPeerFn = Map<String, dynamic> Function({
  required String ip,
  int port,
  String name,
});

/// Primary Receive / Radar view: shows this device's status on the Wi-Fi,
/// any live transfers in progress, and all discovered nearby devices.
class NearbyTab extends StatelessWidget {
  const NearbyTab({
    super.key,
    required this.deviceName,
    required this.discovery,
    this.transfers,
    this.browserShare,
    this.trustedDevices = const [],
    this.onAddManualPeer,
  });

  final String deviceName;
  final DiscoveryRepository discovery;
  final TransferRepository? transfers;
  final BrowserShareRepository? browserShare;
  final List<TrustedDevice> trustedDevices;
  final AddManualPeerFn? onAddManualPeer;

  @override
  Widget build(BuildContext context) {
    final peers = discovery.peers;
    final activeTransfers =
        (transfers?.transfers ?? const []).where((t) => t.isActive).toList();
    final trustedById = {for (final d in trustedDevices) d.deviceId: d};

    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        _StatusHeroCard(
          deviceName: deviceName,
          localIps: discovery.localIps,
          visibility: discovery.visibility,
          onVisibilityChanged: discovery.setVisibility,
          onRefreshIps: discovery.refreshLocalIps,
        ),
        if (browserShare != null &&
            browserShare!.status.active &&
            browserShare!.status.mode == 'upload') ...[
          const SizedBox(height: 16),
          BrowserShareCard(
            status: browserShare!.status,
            onStop: browserShare!.stop,
          ),
        ],
        if (activeTransfers.isNotEmpty) ...[
          const SizedBox(height: 24),
          SectionHeader(
            title: 'Active transfers',
            count: activeTransfers.length,
          ),
          const SizedBox(height: 10),
          ...activeTransfers.map(
            (item) => Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: TransferCard(
                item: item,
                onCancel: () => transfers?.cancel(item.transferId),
              ),
            ),
          ),
        ],
        const SizedBox(height: 24),
        SectionHeader(
          title: 'Nearby devices',
          count: peers.length,
        ),
        if (browserShare != null || onAddManualPeer != null) ...[
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              if (browserShare != null)
                OutlinedButton.icon(
                  icon: const Icon(Icons.language_rounded, size: 16),
                  label: const Text('Receive from browser'),
                  onPressed: () {
                    final resp = browserShare!.start(mode: 'upload');
                    if (resp['ok'] != true && context.mounted) {
                      ScaffoldMessenger.of(context).showSnackBar(
                        SnackBar(
                          content: Text(
                            'Browser receive failed: ${resp['error']}',
                          ),
                        ),
                      );
                    }
                  },
                ),
              if (onAddManualPeer != null)
                OutlinedButton.icon(
                  icon: const Icon(Icons.add_link_rounded, size: 16),
                  label: const Text('Connect by IP'),
                  onPressed: () => _showManualIpDialog(context),
                ),
            ],
          ),
        ],
        const SizedBox(height: 10),
        if (discovery.visibility == VisibilityMode.hidden)
          EmptyStateCard(
            icon: Icons.visibility_off_outlined,
            title: 'You are hidden on this network',
            subtitle:
                'Switch visibility to "Everyone nearby" or "Only trusted" to discover and receive from other devices.',
            action: FilledButton(
              onPressed: () =>
                  discovery.setVisibility(VisibilityMode.everyone),
              child: const Text('Go visible'),
            ),
          )
        else if (peers.isEmpty)
          EmptyStateCard(
            icon: Icons.wifi_tethering_rounded,
            animate: true,
            title: 'Scanning local Wi-Fi...',
            subtitle:
                'Open CroSharing on another device on the same network.\nIf your router isolates devices, connect directly by IP.',
            action: onAddManualPeer != null
                ? OutlinedButton.icon(
                    icon: const Icon(Icons.add_link_rounded, size: 16),
                    label: const Text('Add device by IP'),
                    onPressed: () => _showManualIpDialog(context),
                  )
                : null,
          )
        else
          LayoutBuilder(
            builder: (context, constraints) {
              final twoCols = constraints.maxWidth >= 680;
              if (!twoCols) {
                return Column(
                  children: peers
                      .map(
                        (peer) => Padding(
                          padding: const EdgeInsets.only(bottom: 10),
                          child: _buildPeerCard(context, peer, trustedById),
                        ),
                      )
                      .toList(),
                );
              }
              // Responsive 2-column grid on wide desktop/tablet windows.
              final colWidth = (constraints.maxWidth - 12) / 2;
              return Wrap(
                spacing: 12,
                runSpacing: 12,
                children: peers
                    .map(
                      (peer) => SizedBox(
                        width: colWidth,
                        child: _buildPeerCard(context, peer, trustedById),
                      ),
                    )
                    .toList(),
              );
            },
          ),
      ],
    );
  }

  Widget _buildPeerCard(
    BuildContext context,
    Peer peer,
    Map<String, TrustedDevice> trustedById,
  ) {
    final trusted = trustedById[peer.deviceId];
    return DeviceCard(
      peer: peer,
      isTrusted: trusted != null || peer.isTrusted,
      isMine: trusted?.isMine ?? false,
      onTap: () => _showQuickSendSheet(context, peer),
    );
  }

  Future<void> _showQuickSendSheet(BuildContext context, Peer peer) async {
    final repo = transfers;
    if (repo == null) return;

    final choice = await showModalBottomSheet<String>(
      context: context,
      showDragHandle: true,
      builder: (ctx) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(8, 0, 8, 12),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              ListTile(
                title: Text(
                  'Send to ${peer.name}',
                  style: const TextStyle(fontWeight: FontWeight.w600),
                ),
                subtitle: Text('${peer.ip}:${peer.port}'),
              ),
              const Divider(),
              ListTile(
                leading: const Icon(Icons.insert_drive_file_outlined),
                title: const Text('Send files'),
                onTap: () => Navigator.of(ctx).pop('files'),
              ),
              ListTile(
                leading: const Icon(Icons.folder_outlined),
                title: const Text('Send folder'),
                onTap: () => Navigator.of(ctx).pop('folder'),
              ),
              ListTile(
                leading: const Icon(Icons.notes_rounded),
                title: const Text('Send text / clipboard'),
                onTap: () => Navigator.of(ctx).pop('text'),
              ),
            ],
          ),
        ),
      ),
    );
    if (choice == null || !context.mounted) return;

    if (choice == 'text') {
      await _showSendTextDialog(context, peer, repo);
      return;
    }

    List<String> paths = const [];
    if (choice == 'files') {
      final files = await FilePicker.pickFiles();
      paths = files
          .map((f) => f.path)
          .whereType<String>()
          .where((p) => p.isNotEmpty)
          .toList();
    } else if (choice == 'folder') {
      final dir = await FilePicker.getDirectoryPath();
      if (dir != null && dir.isNotEmpty) {
        paths = [dir];
      }
    }
    if (paths.isEmpty) return;

    final resp = repo.sendItems(peer: peer, paths: paths);
    if (context.mounted && resp['ok'] != true) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Send failed: ${resp['error']}')),
      );
    }
  }

  Future<void> _showSendTextDialog(
    BuildContext context,
    Peer peer,
    TransferRepository repo,
  ) async {
    final clip = await Clipboard.getData('text/plain');
    if (!context.mounted) return;
    final controller = TextEditingController(text: clip?.text ?? '');

    final send = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Send text to ${peer.name}'),
        content: SizedBox(
          width: 400,
          child: TextField(
            controller: controller,
            maxLines: 5,
            decoration: const InputDecoration(
              hintText: 'Paste or type text / URL...',
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Send'),
          ),
        ],
      ),
    );

    if (send != true) return;
    final resp = repo.sendText(peer: peer, text: controller.text);
    if (context.mounted && resp['ok'] != true) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Send failed: ${resp['error']}')),
      );
    }
  }

  Future<void> _showManualIpDialog(BuildContext context) async {
    final ipController = TextEditingController();
    final portController = TextEditingController(text: '47771');
    final nameController = TextEditingController();

    final submitted = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Connect by IP'),
        content: SizedBox(
          width: 360,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              TextField(
                controller: ipController,
                decoration: const InputDecoration(
                  labelText: 'IP address',
                  hintText: '192.168.1.25',
                ),
                keyboardType: TextInputType.number,
              ),
              const SizedBox(height: 12),
              TextField(
                controller: portController,
                decoration: const InputDecoration(labelText: 'Port'),
                keyboardType: TextInputType.number,
              ),
              const SizedBox(height: 12),
              TextField(
                controller: nameController,
                decoration: const InputDecoration(
                  labelText: 'Device name (optional)',
                ),
              ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Add device'),
          ),
        ],
      ),
    );

    if (submitted != true || onAddManualPeer == null) return;
    final port = int.tryParse(portController.text.trim()) ?? 47771;
    final resp = onAddManualPeer!(
      ip: ipController.text,
      port: port,
      name: nameController.text,
    );
    if (context.mounted && resp['ok'] != true) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Could not add peer: ${resp['error']}')),
      );
    }
  }
}

class _StatusHeroCard extends StatelessWidget {
  const _StatusHeroCard({
    required this.deviceName,
    required this.localIps,
    required this.visibility,
    required this.onVisibilityChanged,
    required this.onRefreshIps,
  });

  final String deviceName;
  final List<String> localIps;
  final VisibilityMode visibility;
  final ValueChanged<VisibilityMode> onVisibilityChanged;
  final VoidCallback onRefreshIps;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final ipsText =
        localIps.isEmpty ? 'No LAN IP detected' : localIps.join('  •  ');

    final (pillText, pillColor) = switch (visibility) {
      VisibilityMode.everyone => ('Ready to receive', const Color(0xFF059669)),
      VisibilityMode.trusted => ('Trusted only', scheme.primary),
      VisibilityMode.hidden => ('Hidden', scheme.onSurfaceVariant),
    };

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: LayoutBuilder(
          builder: (context, constraints) {
            final compact = constraints.maxWidth < 420;
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.center,
                  children: [
                    Container(
                      width: 40,
                      height: 40,
                      decoration: BoxDecoration(
                        color: scheme.primary.withValues(alpha: 0.10),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: Icon(
                        Icons.radar_rounded,
                        color: scheme.primary,
                        size: 22,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            deviceName,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 15.5,
                              fontWeight: FontWeight.w600,
                              color: scheme.onSurface,
                              letterSpacing: -0.2,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            'Local IP: $ipsText',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 12,
                              color: scheme.onSurfaceVariant,
                              fontFamily: 'monospace',
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (!compact) ...[
                      const SizedBox(width: 8),
                      StatusPill(label: pillText, color: pillColor),
                    ],
                    const SizedBox(width: 4),
                    IconButton(
                      tooltip: 'Refresh local IPs',
                      visualDensity: VisualDensity.compact,
                      icon: const Icon(Icons.refresh_rounded, size: 18),
                      onPressed: onRefreshIps,
                    ),
                  ],
                ),
                if (compact) ...[
                  const SizedBox(height: 10),
                  StatusPill(label: pillText, color: pillColor),
                ],
                const SizedBox(height: 14),
                SizedBox(
                  width: double.infinity,
                  child: SegmentedButton<VisibilityMode>(
                    showSelectedIcon: false,
                    style: const ButtonStyle(
                      padding: WidgetStatePropertyAll(
                        EdgeInsets.symmetric(horizontal: 8),
                      ),
                    ),
                    segments: VisibilityMode.values
                        .map(
                          (mode) => ButtonSegment(
                            value: mode,
                            label: FittedBox(
                              fit: BoxFit.scaleDown,
                              child: Text(
                                mode.label,
                                maxLines: 1,
                                softWrap: false,
                                style: const TextStyle(fontSize: 12),
                              ),
                            ),
                          ),
                        )
                        .toList(),
                    selected: {visibility},
                    onSelectionChanged: (s) {
                      if (s.isNotEmpty) onVisibilityChanged(s.first);
                    },
                  ),
                ),
              ],
            );
          },
        ),
      ),
    );
  }
}
