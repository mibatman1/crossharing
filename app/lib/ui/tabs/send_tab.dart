import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../discovery/discovery_repository.dart';
import '../../discovery/peer.dart';
import '../../internet/internet_repository.dart';
import '../../pairing/pairing_models.dart';
import '../../platform/share_in_service.dart';
import '../../transfer/transfer_repository.dart';
import '../../webshare/browser_share_repository.dart';
import '../widgets/browser_share_card.dart';
import '../widgets/device_card.dart';
import '../widgets/empty_state_card.dart';
import '../widgets/internet_share_card.dart';
import '../widgets/section_header.dart';

/// Dedicated "Stage & Send" view (LocalSend workflow):
/// 1. Pick files, a folder, or text/clipboard content first.
/// 2. Tap any nearby device below to send the staged items immediately.
class SendTab extends StatefulWidget {
  const SendTab({
    super.key,
    required this.discovery,
    required this.transfers,
    this.browserShare,
    this.internet,
    this.shareIn,
    this.trustedDevices = const [],
  });

  final DiscoveryRepository discovery;
  final TransferRepository? transfers;
  final BrowserShareRepository? browserShare;
  final InternetRepository? internet;
  final ShareInService? shareIn;
  final List<TrustedDevice> trustedDevices;

  @override
  State<SendTab> createState() => _SendTabState();
}

class _SendTabState extends State<SendTab> {
  final List<String> _stagedPaths = [];
  final TextEditingController _textCtrl = TextEditingController();
  final TextEditingController _pinCtrl = TextEditingController();
  bool _textMode = false;

  @override
  void initState() {
    super.initState();
    widget.shareIn?.addListener(_consumeSharedIn);
    _consumeSharedIn();
  }

  @override
  void didUpdateWidget(covariant SendTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.shareIn != widget.shareIn) {
      oldWidget.shareIn?.removeListener(_consumeSharedIn);
      widget.shareIn?.addListener(_consumeSharedIn);
      _consumeSharedIn();
    }
  }

  void _consumeSharedIn() {
    final incoming = widget.shareIn?.consumePending() ?? const [];
    if (incoming.isEmpty) return;
    setState(() {
      _textMode = false;
      for (final p in incoming) {
        if (!_stagedPaths.contains(p)) {
          _stagedPaths.add(p);
        }
      }
    });
  }

  @override
  void dispose() {
    widget.shareIn?.removeListener(_consumeSharedIn);
    _textCtrl.dispose();
    _pinCtrl.dispose();
    super.dispose();
  }

  Future<void> _pickFiles() async {
    final files = await FilePicker.pickFiles();
    final paths = files
        .map((f) => f.path)
        .whereType<String>()
        .where((p) => p.isNotEmpty);
    if (paths.isEmpty) return;
    setState(() {
      _textMode = false;
      for (final p in paths) {
        if (!_stagedPaths.contains(p)) {
          _stagedPaths.add(p);
        }
      }
    });
  }

  Future<void> _pickFolder() async {
    final dir = await FilePicker.getDirectoryPath();
    if (dir == null || dir.isEmpty) return;
    setState(() {
      _textMode = false;
      if (!_stagedPaths.contains(dir)) {
        _stagedPaths.add(dir);
      }
    });
  }

  Future<void> _pasteClipboard() async {
    final clip = await Clipboard.getData('text/plain');
    setState(() {
      _textMode = true;
      if (clip?.text != null && clip!.text!.isNotEmpty) {
        _textCtrl.text = clip.text!;
      }
    });
  }

  void _sendToPeer(Peer peer) {
    final repo = widget.transfers;
    if (repo == null) return;

    if (_textMode) {
      final text = _textCtrl.text.trim();
      if (text.isEmpty) {
        _notify('Type or paste some text to send first.');
        return;
      }
      final resp = repo.sendText(peer: peer, text: text);
      if (resp['ok'] == true) {
        _notify('Sent text to ${peer.name}');
      } else {
        _notify('Send failed: ${resp['error']}');
      }
      return;
    }

    if (_stagedPaths.isEmpty) {
      _notify('Select files or a folder above before choosing a recipient.');
      return;
    }
    final resp = repo.sendItems(peer: peer, paths: List.of(_stagedPaths));
    if (resp['ok'] == true) {
      _notify('Sending ${_stagedPaths.length} item(s) to ${peer.name}...');
    } else {
      _notify('Send failed: ${resp['error']}');
    }
  }

  void _notify(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
  }

  String _basename(String fullPath) {
    final norm = fullPath.replaceAll('\\', '/');
    final idx = norm.lastIndexOf('/');
    return idx >= 0 ? norm.substring(idx + 1) : norm;
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final peers = widget.discovery.peers;
    final trustedById = {for (final d in widget.trustedDevices) d.deviceId: d};

    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        const SectionHeader(title: '1. Choose what to share'),
        const SizedBox(height: 10),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Wrap(
                  spacing: 10,
                  runSpacing: 10,
                  children: [
                    FilledButton.icon(
                      icon: const Icon(Icons.insert_drive_file_outlined, size: 17),
                      label: const Text('Files'),
                      onPressed: _pickFiles,
                    ),
                    OutlinedButton.icon(
                      icon: const Icon(Icons.folder_outlined, size: 17),
                      label: const Text('Folder'),
                      onPressed: _pickFolder,
                    ),
                    OutlinedButton.icon(
                      icon: const Icon(Icons.content_paste_rounded, size: 17),
                      label: const Text('Text / Clipboard'),
                      onPressed: _pasteClipboard,
                    ),
                  ],
                ),
                const SizedBox(height: 14),
                if (_textMode) ...[
                  TextField(
                    controller: _textCtrl,
                    maxLines: 4,
                    decoration: const InputDecoration(
                      hintText: 'Type or paste text / URL (up to 1 MB)...',
                    ),
                  ),
                  const SizedBox(height: 8),
                  Align(
                    alignment: Alignment.centerRight,
                    child: TextButton(
                      onPressed: () => setState(() {
                        _textCtrl.clear();
                        _textMode = false;
                      }),
                      child: const Text('Clear text'),
                    ),
                  ),
                ] else if (_stagedPaths.isEmpty)
                  Text(
                    'No items selected yet. Pick one or more files, a folder, or paste clipboard text.',
                    style: TextStyle(
                      fontSize: 12.5,
                      color: scheme.onSurfaceVariant,
                    ),
                  )
                else ...[
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: _stagedPaths
                        .map(
                          (p) => InputChip(
                            label: Text(
                              _basename(p),
                              style: const TextStyle(fontSize: 12),
                            ),
                            onDeleted: () =>
                                setState(() => _stagedPaths.remove(p)),
                          ),
                        )
                        .toList(),
                  ),
                  const SizedBox(height: 6),
                  Align(
                    alignment: Alignment.centerRight,
                    child: TextButton(
                      onPressed: () => setState(_stagedPaths.clear),
                      child: const Text('Clear selection'),
                    ),
                  ),
                ],
                if (widget.browserShare != null && !_textMode && _stagedPaths.isNotEmpty) ...[
                  const Divider(),
                  const SizedBox(height: 10),
                  Row(
                    children: [
                      Expanded(
                        child: TextField(
                          controller: _pinCtrl,
                          decoration: const InputDecoration(
                            labelText: 'Optional PIN for browser link',
                            hintText: 'e.g. 1234',
                          ),
                          keyboardType: TextInputType.number,
                        ),
                      ),
                      const SizedBox(width: 10),
                      OutlinedButton.icon(
                        icon: const Icon(Icons.language_rounded, size: 16),
                        label: const Text('Browser link'),
                        onPressed: () {
                          final resp = widget.browserShare!.start(
                            mode: 'download',
                            paths: List.of(_stagedPaths),
                            pin: _pinCtrl.text,
                          );
                          if (resp['ok'] != true) {
                            _notify('Browser share failed: ${resp['error']}');
                          }
                        },
                      ),
                    ],
                  ),
                ],
              ],
            ),
          ),
        ),
        if (widget.browserShare != null &&
            widget.browserShare!.status.active &&
            widget.browserShare!.status.mode == 'download') ...[
          const SizedBox(height: 16),
          BrowserShareCard(
            status: widget.browserShare!.status,
            onStop: widget.browserShare!.stop,
          ),
        ],
        if (widget.internet != null) ...[
          const SizedBox(height: 16),
          InternetShareCard(
            internet: widget.internet!,
            stagedPaths: List.of(_stagedPaths),
            stagedText: _textCtrl.text,
            textMode: _textMode,
          ),
        ],
        const SizedBox(height: 24),
        SectionHeader(
          title: '2. Tap a recipient',
          count: peers.length,
        ),
        const SizedBox(height: 10),
        if (peers.isEmpty)
          const EmptyStateCard(
            icon: Icons.devices_other_rounded,
            animate: true,
            title: 'No nearby recipients yet',
            subtitle:
                'Devices on the same Wi-Fi will appear here automatically.',
          )
        else
          ...peers.map((peer) {
            final trusted = trustedById[peer.deviceId];
            return Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: DeviceCard(
                peer: peer,
                isTrusted: trusted != null || peer.isTrusted,
                isMine: trusted?.isMine ?? false,
                actionLabel: 'Send',
                onTap: () => _sendToPeer(peer),
              ),
            );
          }),
      ],
    );
  }
}
