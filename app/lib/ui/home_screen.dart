import 'package:flutter/material.dart';

import '../discovery/discovery_repository.dart';
import '../discovery/peer.dart';

/// Callback used when the user adds a peer manually by IP address.
typedef AddManualPeerFn = Map<String, dynamic> Function({
  required String ip,
  int port,
  String name,
});

/// Main F1 screen: shows this device's status, visibility control,
/// and all nearby CroSharing devices found on the local network.
class HomeScreen extends StatelessWidget {
  const HomeScreen({
    super.key,
    required this.deviceName,
    required this.repository,
    this.onAddManualPeer,
    this.coreError,
  });

  final String deviceName;
  final DiscoveryRepository? repository;
  final AddManualPeerFn? onAddManualPeer;
  final String? coreError;

  @override
  Widget build(BuildContext context) {
    final repo = repository;
    if (repo == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('CroSharing')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Text(
              coreError ?? 'Core library is not loaded on this platform.',
              textAlign: TextAlign.center,
            ),
          ),
        ),
      );
    }

    return AnimatedBuilder(
      animation: repo,
      builder: (context, _) {
        final peers = repo.peers;
        return Scaffold(
          appBar: AppBar(
            title: const Text('CroSharing'),
            actions: [
              IconButton(
                tooltip: 'Refresh local IPs',
                icon: const Icon(Icons.refresh),
                onPressed: repo.refreshLocalIps,
              ),
              if (onAddManualPeer != null)
                IconButton(
                  tooltip: 'Connect by IP',
                  icon: const Icon(Icons.add_link),
                  onPressed: () => _showManualIpDialog(context),
                ),
            ],
          ),
          body: ListView(
            padding: const EdgeInsets.all(16),
            children: [
              _ThisDeviceCard(
                deviceName: deviceName,
                localIps: repo.localIps,
                visibility: repo.visibility,
                onVisibilityChanged: repo.setVisibility,
              ),
              const SizedBox(height: 16),
              Text(
                'Nearby devices (${peers.length})',
                style: Theme.of(context).textTheme.titleMedium,
              ),
              const SizedBox(height: 8),
              if (repo.visibility == VisibilityMode.hidden)
                const Card(
                  child: Padding(
                    padding: EdgeInsets.all(16),
                    child: Text(
                      'Visibility is set to Hidden. Switch to Everyone nearby to discover devices.',
                    ),
                  ),
                )
              else if (peers.isEmpty)
                const Card(
                  child: Padding(
                    padding: EdgeInsets.all(16),
                    child: Text(
                      'Looking for CroSharing devices on your Wi-Fi...\n'
                      'Tip: If your Wi-Fi blocks discovery, tap + in the top bar to connect by IP.',
                    ),
                  ),
                )
              else
                ...peers.map((peer) => _PeerTile(peer: peer)),
            ],
          ),
        );
      },
    );
  }

  Future<void> _showManualIpDialog(BuildContext context) async {
    final ipController = TextEditingController();
    final portController = TextEditingController(text: '47771');
    final nameController = TextEditingController();

    final submitted = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Connect by IP'),
        content: Column(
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
            TextField(
              controller: portController,
              decoration: const InputDecoration(labelText: 'Port'),
              keyboardType: TextInputType.number,
            ),
            TextField(
              controller: nameController,
              decoration: const InputDecoration(
                labelText: 'Device name (optional)',
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Add'),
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

class _ThisDeviceCard extends StatelessWidget {
  const _ThisDeviceCard({
    required this.deviceName,
    required this.localIps,
    required this.visibility,
    required this.onVisibilityChanged,
  });

  final String deviceName;
  final List<String> localIps;
  final VisibilityMode visibility;
  final ValueChanged<VisibilityMode> onVisibilityChanged;

  @override
  Widget build(BuildContext context) {
    final ipsText = localIps.isEmpty ? 'No LAN IP detected' : localIps.join(', ');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(deviceName, style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 4),
            Text('Local IP: $ipsText', style: Theme.of(context).textTheme.bodySmall),
            const SizedBox(height: 12),
            SegmentedButton<VisibilityMode>(
              segments: VisibilityMode.values
                  .map(
                    (mode) => ButtonSegment(
                      value: mode,
                      label: Text(mode.label),
                    ),
                  )
                  .toList(),
              selected: {visibility},
              onSelectionChanged: (selection) {
                if (selection.isNotEmpty) {
                  onVisibilityChanged(selection.first);
                }
              },
            ),
          ],
        ),
      ),
    );
  }
}

class _PeerTile extends StatelessWidget {
  const _PeerTile({required this.peer});

  final Peer peer;

  IconData _iconForType(String type) {
    switch (type) {
      case 'phone':
        return Icons.smartphone;
      case 'tablet':
        return Icons.tablet_mac;
      case 'desktop':
        return Icons.desktop_mac;
      default:
        return Icons.laptop_mac;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Card(
      child: ListTile(
        leading: Icon(_iconForType(peer.type)),
        title: Text(peer.name),
        subtitle: Text('${peer.ip}:${peer.port} • ${peer.source}'),
        trailing: peer.isTrusted ? const Icon(Icons.verified_user) : null,
        onTap: () {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(
              content: Text(
                'Selected ${peer.name} (${peer.ip}:${peer.port}). File transfer comes in F2.',
              ),
            ),
          );
        },
      ),
    );
  }
}
