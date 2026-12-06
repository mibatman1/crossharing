import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../discovery/discovery_repository.dart';
import '../discovery/peer.dart';
import '../pairing/pairing_repository.dart';
import '../transfer/transfer_models.dart';
import '../transfer/transfer_repository.dart';
import 'pairing_screen.dart';

/// Callback used when the user adds a peer manually by IP address.
typedef AddManualPeerFn = Map<String, dynamic> Function({
  required String ip,
  int port,
  String name,
});

/// Main screen: shows this device's status, nearby devices, active transfers,
/// and prompts for incoming file offers with a 4-emoji SAS verification code.
class HomeScreen extends StatefulWidget {
  const HomeScreen({
    super.key,
    required this.deviceName,
    required this.repository,
    required this.transferRepository,
    this.pairingRepository,
    this.onAddManualPeer,
    this.coreError,
  });

  final String deviceName;
  final DiscoveryRepository? repository;
  final TransferRepository? transferRepository;
  final PairingRepository? pairingRepository;
  final AddManualPeerFn? onAddManualPeer;
  final String? coreError;

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  String? _shownDialogTransferId;

  @override
  void initState() {
    super.initState();
    widget.transferRepository?.addListener(_checkIncomingOffer);
  }

  @override
  void didUpdateWidget(covariant HomeScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.transferRepository != widget.transferRepository) {
      oldWidget.transferRepository?.removeListener(_checkIncomingOffer);
      widget.transferRepository?.addListener(_checkIncomingOffer);
    }
  }

  @override
  void dispose() {
    widget.transferRepository?.removeListener(_checkIncomingOffer);
    super.dispose();
  }

  void _checkIncomingOffer() {
    final incoming = widget.transferRepository?.nextIncoming;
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
    final accept = await showDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (ctx) => AlertDialog(
        title: Text(
          req.fileCount > 1
              ? '${req.peerName} wants to send ${req.fileCount} files'
              : '${req.peerName} wants to send a file',
        ),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('${req.fileName} (${formatBytes(req.fileSize)})'),
            const SizedBox(height: 12),
            if (req.sasEmojis.isNotEmpty) ...[
              Text(
                'Verification code (SAS):',
                style: Theme.of(ctx).textTheme.bodySmall,
              ),
              const SizedBox(height: 4),
              Text(
                req.sasEmojis,
                style: const TextStyle(fontSize: 28, letterSpacing: 4),
              ),
            ],
          ],
        ),
        actions: [
          TextButton(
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
    widget.transferRepository?.respond(
      transferId: req.transferId,
      accept: accept ?? false,
    );
  }

  Future<void> _pickAndSendFile(Peer peer) async {
    final transferRepo = widget.transferRepository;
    if (transferRepo == null) return;

    final choice = await showModalBottomSheet<String>(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.insert_drive_file),
              title: const Text('Send files'),
              onTap: () => Navigator.of(ctx).pop('files'),
            ),
            ListTile(
              leading: const Icon(Icons.folder),
              title: const Text('Send folder'),
              onTap: () => Navigator.of(ctx).pop('folder'),
            ),
            ListTile(
              leading: const Icon(Icons.content_paste),
              title: const Text('Send text / clipboard'),
              onTap: () => Navigator.of(ctx).pop('text'),
            ),
          ],
        ),
      ),
    );
    if (choice == null) return;

    if (choice == 'text') {
      await _showSendTextDialog(peer, transferRepo);
      return;
    }

    List<String> paths = const [];
    if (choice == 'files') {
      final files = await FilePicker.pickFiles();
      paths = files.map((f) => f.path).whereType<String>().where((p) => p.isNotEmpty).toList();
    } else if (choice == 'folder') {
      final dir = await FilePicker.getDirectoryPath();
      if (dir != null && dir.isNotEmpty) {
        paths = [dir];
      }
    }
    if (paths.isEmpty) return;

    final resp = transferRepo.sendItems(peer: peer, paths: paths);
    if (mounted && resp['ok'] != true) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Send failed: ${resp['error']}')),
      );
    }
  }

  Future<void> _showSendTextDialog(Peer peer, TransferRepository repo) async {
    final clip = await Clipboard.getData('text/plain');
    if (!mounted) return;
    final controller = TextEditingController(text: clip?.text ?? '');

    final send = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Send text to ${peer.name}'),
        content: TextField(
          controller: controller,
          maxLines: 5,
          decoration: const InputDecoration(
            hintText: 'Paste or type text / URL...',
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
    if (mounted && resp['ok'] != true) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Send failed: ${resp['error']}')),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final repo = widget.repository;
    if (repo == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('CroSharing')),
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Text(
              widget.coreError ?? 'Initializing CroSharing...',
              textAlign: TextAlign.center,
            ),
          ),
        ),
      );
    }

    final listenable = widget.transferRepository != null
        ? Listenable.merge([repo, widget.transferRepository!])
        : repo;

    return AnimatedBuilder(
      animation: listenable,
      builder: (context, _) {
        final peers = repo.peers;
        final transfers = widget.transferRepository?.transfers ?? const [];
        final texts = widget.transferRepository?.receivedTexts ?? const [];
        return Scaffold(
          appBar: AppBar(
            title: const Text('CroSharing'),
            actions: [
              IconButton(
                tooltip: 'Refresh local IPs',
                icon: const Icon(Icons.refresh),
                onPressed: repo.refreshLocalIps,
              ),
              if (widget.pairingRepository != null)
                IconButton(
                  tooltip: 'Pair & Trusted Devices',
                  icon: const Icon(Icons.qr_code_2),
                  onPressed: () {
                    Navigator.of(context).push(
                      MaterialPageRoute(
                        builder: (_) => PairingScreen(
                          pairingRepository: widget.pairingRepository!,
                          nearbyPeers: repo.peers,
                        ),
                      ),
                    );
                  },
                ),
              if (widget.onAddManualPeer != null)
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
                deviceName: widget.deviceName,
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
                ...peers.map(
                  (peer) => _PeerTile(
                    peer: peer,
                    onTap: () => _pickAndSendFile(peer),
                  ),
                ),
              if (texts.isNotEmpty) ...[
                const SizedBox(height: 20),
                Text(
                  'Received text (${texts.length})',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                ...texts.map((t) => _ReceivedTextTile(item: t)),
              ],
              if (transfers.isNotEmpty) ...[
                const SizedBox(height: 20),
                Text(
                  'Transfers (${transfers.length})',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                ...transfers.map(
                  (item) => _TransferTile(
                    item: item,
                    onCancel: item.status == TransferStatus.waitingAccept ||
                            item.status == TransferStatus.transferring
                        ? () => widget.transferRepository?.cancel(item.transferId)
                        : null,
                  ),
                ),
              ],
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

    if (submitted != true || widget.onAddManualPeer == null) return;
    final port = int.tryParse(portController.text.trim()) ?? 47771;
    final resp = widget.onAddManualPeer!(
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
  const _PeerTile({required this.peer, required this.onTap});

  final Peer peer;
  final VoidCallback onTap;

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
        trailing: peer.isTrusted
            ? const Icon(Icons.verified_user)
            : const Icon(Icons.send),
        onTap: onTap,
      ),
    );
  }
}

class _ReceivedTextTile extends StatelessWidget {
  const _ReceivedTextTile({required this.item});

  final ReceivedTextItem item;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: ListTile(
        leading: Icon(item.isUrl ? Icons.link : Icons.notes),
        title: Text(item.text, maxLines: 3, overflow: TextOverflow.ellipsis),
        subtitle: Text('From ${item.peerName}${item.isMine ? " • auto-copied" : ""}'),
        trailing: TextButton.icon(
          icon: const Icon(Icons.copy, size: 16),
          label: const Text('Copy'),
          onPressed: () {
            Clipboard.setData(ClipboardData(text: item.text));
            ScaffoldMessenger.of(context).showSnackBar(
              const SnackBar(content: Text('Copied to clipboard')),
            );
          },
        ),
      ),
    );
  }
}

class _TransferTile extends StatelessWidget {
  const _TransferTile({required this.item, this.onCancel});

  final TransferItem item;
  final VoidCallback? onCancel;

  @override
  Widget build(BuildContext context) {
    final isSend = item.direction == 'send';
    final arrow = isSend ? 'To' : 'From';
    final statusText = switch (item.status) {
      TransferStatus.waitingAccept => 'Waiting for ${item.peerName} to accept... ${item.sasEmojis}',
      TransferStatus.transferring =>
        '${formatBytes(item.bytesDone)} / ${formatBytes(item.totalBytes)} ${item.sasEmojis}',
      TransferStatus.complete => item.savedPath != null
          ? 'Saved: ${item.savedPath}'
          : 'Sent (${formatBytes(item.totalBytes)})',
      TransferStatus.error => 'Failed: ${item.error}',
    };

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(isSend ? Icons.upload_file : Icons.download),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '${item.fileName} ($arrow ${item.peerName})',
                    style: Theme.of(context).textTheme.titleSmall,
                  ),
                ),
                if (onCancel != null)
                  IconButton(
                    tooltip: 'Cancel transfer',
                    icon: const Icon(Icons.close, size: 18),
                    onPressed: onCancel,
                  ),
              ],
            ),
            const SizedBox(height: 6),
            LinearProgressIndicator(value: item.progress),
            const SizedBox(height: 6),
            Text(statusText, style: Theme.of(context).textTheme.bodySmall),
          ],
        ),
      ),
    );
  }
}
