import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../discovery/peer.dart';
import '../pairing/pairing_repository.dart';

/// Screen for pairing devices (QR or 6-digit SPAKE2 code) and managing
/// already-trusted devices.
class PairingScreen extends StatefulWidget {
  const PairingScreen({
    super.key,
    required this.pairingRepository,
    required this.nearbyPeers,
  });

  final PairingRepository pairingRepository;
  final List<Peer> nearbyPeers;

  @override
  State<PairingScreen> createState() => _PairingScreenState();
}

class _PairingScreenState extends State<PairingScreen> {
  final _qrInput = TextEditingController();
  final _codeInput = TextEditingController();
  Peer? _selectedPeer;
  bool _isMine = true;

  @override
  void initState() {
    super.initState();
    widget.pairingRepository.load();
    if (widget.nearbyPeers.isNotEmpty) {
      _selectedPeer = widget.nearbyPeers.first;
    }
  }

  @override
  void dispose() {
    _qrInput.dispose();
    _codeInput.dispose();
    super.dispose();
  }

  void _showMsg(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
  }

  @override
  Widget build(BuildContext context) {
    final repo = widget.pairingRepository;
    return DefaultTabController(
      length: 3,
      child: Scaffold(
        appBar: AppBar(
          title: const Text('Pair & Trusted Devices'),
          bottom: const TabBar(
            tabs: [
              Tab(icon: Icon(Icons.qr_code), text: 'QR'),
              Tab(icon: Icon(Icons.pin), text: '6-Digit Code'),
              Tab(icon: Icon(Icons.verified_user), text: 'Trusted'),
            ],
          ),
        ),
        body: AnimatedBuilder(
          animation: repo,
          builder: (context, _) {
            return TabBarView(
              children: [
                _buildQRTab(context, repo),
                _buildCodeTab(context, repo),
                _buildTrustedTab(context, repo),
              ],
            );
          },
        ),
      ),
    );
  }

  Widget _buildQRTab(BuildContext context, PairingRepository repo) {
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              children: [
                Text(
                  'Show this QR on the other device',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 12),
                if (repo.qrUri.isNotEmpty)
                  Container(
                    color: Colors.white,
                    padding: const EdgeInsets.all(12),
                    child: QrImageView(
                      data: repo.qrUri,
                      size: 180,
                    ),
                  ),
                const SizedBox(height: 12),
                SelectableText(
                  'Fingerprint: ${repo.fingerprint}',
                  style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                ),
                const SizedBox(height: 8),
                OutlinedButton.icon(
                  icon: const Icon(Icons.copy),
                  label: const Text('Copy pairing link'),
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: repo.qrUri));
                    _showMsg('Pairing link copied');
                  },
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Or paste a pairing QR link',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                TextField(
                  controller: _qrInput,
                  decoration: const InputDecoration(
                    hintText: 'crosharing://pair?ip=...',
                  ),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Mark as "Mine" (auto-accept files)'),
                  value: _isMine,
                  onChanged: (v) => setState(() => _isMine = v),
                ),
                FilledButton(
                  onPressed: () {
                    final resp = repo.pairByQR(_qrInput.text, isMine: _isMine);
                    if (resp['ok'] == true) {
                      _qrInput.clear();
                      _showMsg('Device paired and key pinned!');
                    } else {
                      _showMsg('Pairing failed: ${resp['error']}');
                    }
                  },
                  child: const Text('Pair via QR link'),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildCodeTab(BuildContext context, PairingRepository repo) {
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              children: [
                Text(
                  'Receive pairing (show code)',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 12),
                if (repo.activeCode != null)
                  SelectableText(
                    repo.activeCode!,
                    style: const TextStyle(
                      fontSize: 36,
                      fontWeight: FontWeight.bold,
                      letterSpacing: 8,
                    ),
                  )
                else
                  const Text('Generate a one-time 6-digit code (valid 2 min).'),
                const SizedBox(height: 12),
                FilledButton(
                  onPressed: repo.startCodePairing,
                  child: Text(
                    repo.activeCode == null ? 'Generate 6-digit code' : 'New code',
                  ),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Enter code shown on another device',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                if (widget.nearbyPeers.isEmpty)
                  const Text('No nearby devices discovered yet.')
                else
                  DropdownButtonFormField<Peer>(
                    initialValue: _selectedPeer,
                    decoration: const InputDecoration(labelText: 'Target device'),
                    items: widget.nearbyPeers
                        .map(
                          (p) => DropdownMenuItem(
                            value: p,
                            child: Text('${p.name} (${p.ip})'),
                          ),
                        )
                        .toList(),
                    onChanged: (p) => setState(() => _selectedPeer = p),
                  ),
                TextField(
                  controller: _codeInput,
                  decoration: const InputDecoration(
                    labelText: '6-digit code',
                    hintText: '482910',
                  ),
                  keyboardType: TextInputType.number,
                  maxLength: 6,
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Mark as "Mine" (auto-accept files)'),
                  value: _isMine,
                  onChanged: (v) => setState(() => _isMine = v),
                ),
                FilledButton(
                  onPressed: _selectedPeer == null
                      ? null
                      : () {
                          final peer = _selectedPeer!;
                          final resp = repo.pairWithCode(
                            ip: peer.ip,
                            port: peer.port,
                            code: _codeInput.text,
                            isMine: _isMine,
                          );
                          if (resp['ok'] == true) {
                            _codeInput.clear();
                            _showMsg('Paired with ${peer.name}!');
                          } else {
                            _showMsg('Code pairing failed: ${resp['error']}');
                          }
                        },
                  child: const Text('Pair with code'),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildTrustedTab(BuildContext context, PairingRepository repo) {
    if (repo.trusted.isEmpty) {
      return const Center(
        child: Padding(
          padding: EdgeInsets.all(24),
          child: Text('No paired devices yet. Use QR or 6-Digit Code to pair.'),
        ),
      );
    }
    return ListView.builder(
      padding: const EdgeInsets.all(16),
      itemCount: repo.trusted.length,
      itemBuilder: (context, index) {
        final dev = repo.trusted[index];
        return Card(
          child: ListTile(
            leading: Icon(dev.isMine ? Icons.devices : Icons.verified_user),
            title: Text(dev.name),
            subtitle: Text('${dev.fingerprint}\n${dev.isMine ? "Mine (auto-accept)" : "Trusted contact"}'),
            isThreeLine: true,
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Switch(
                  value: dev.isMine,
                  onChanged: (v) => repo.setDeviceMine(dev.deviceId, v),
                ),
                IconButton(
                  tooltip: 'Remove trusted device',
                  icon: const Icon(Icons.delete_outline),
                  onPressed: () => repo.removeTrusted(dev.deviceId),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}
