import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../discovery/peer.dart';
import '../../pairing/pairing_repository.dart';
import '../widgets/empty_state_card.dart';
import '../widgets/section_header.dart';
import '../widgets/status_pill.dart';

enum _DevicesSection { trusted, qr, code }

/// Manages already-paired trusted devices, QR pairing, and 6-digit SPAKE2 code pairing.
class DevicesTab extends StatefulWidget {
  const DevicesTab({
    super.key,
    required this.pairing,
    required this.nearbyPeers,
  });

  final PairingRepository? pairing;
  final List<Peer> nearbyPeers;

  @override
  State<DevicesTab> createState() => _DevicesTabState();
}

class _DevicesTabState extends State<DevicesTab> {
  _DevicesSection _section = _DevicesSection.trusted;
  final _qrInput = TextEditingController();
  final _codeInput = TextEditingController();
  Peer? _selectedPeer;
  bool _isMine = true;

  @override
  void initState() {
    super.initState();
    if (widget.nearbyPeers.isNotEmpty) {
      _selectedPeer = widget.nearbyPeers.first;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        widget.pairing?.load();
      }
    });
  }

  @override
  void didUpdateWidget(covariant DevicesTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_selectedPeer == null && widget.nearbyPeers.isNotEmpty) {
      _selectedPeer = widget.nearbyPeers.first;
    } else if (_selectedPeer != null &&
        !widget.nearbyPeers.any((p) => p.deviceId == _selectedPeer!.deviceId)) {
      _selectedPeer =
          widget.nearbyPeers.isEmpty ? null : widget.nearbyPeers.first;
    }
  }

  @override
  void dispose() {
    _qrInput.dispose();
    _codeInput.dispose();
    super.dispose();
  }

  void _notify(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
  }

  @override
  Widget build(BuildContext context) {
    final repo = widget.pairing;
    if (repo == null) {
      return const Center(child: Text('Pairing service unavailable.'));
    }

    return AnimatedBuilder(
      animation: repo,
      builder: (context, _) {
        return ListView(
          padding: const EdgeInsets.all(20),
          children: [
            LayoutBuilder(
              builder: (context, constraints) {
                final compact = constraints.maxWidth < 420;
                return SegmentedButton<_DevicesSection>(
                  showSelectedIcon: false,
                  style: const ButtonStyle(
                    padding: WidgetStatePropertyAll(
                      EdgeInsets.symmetric(horizontal: 8),
                    ),
                  ),
                  segments: [
                    ButtonSegment(
                      value: _DevicesSection.trusted,
                      icon: compact
                          ? null
                          : const Icon(Icons.verified_user_outlined, size: 17),
                      label: FittedBox(
                        fit: BoxFit.scaleDown,
                        child: Text(
                          'Trusted (${repo.trusted.length})',
                          maxLines: 1,
                          softWrap: false,
                          style: const TextStyle(fontSize: 12),
                        ),
                      ),
                    ),
                    ButtonSegment(
                      value: _DevicesSection.qr,
                      icon: compact
                          ? null
                          : const Icon(Icons.qr_code_rounded, size: 17),
                      label: const FittedBox(
                        fit: BoxFit.scaleDown,
                        child: Text(
                          'QR Pair',
                          maxLines: 1,
                          softWrap: false,
                          style: TextStyle(fontSize: 12),
                        ),
                      ),
                    ),
                    ButtonSegment(
                      value: _DevicesSection.code,
                      icon: compact
                          ? null
                          : const Icon(Icons.pin_outlined, size: 17),
                      label: const FittedBox(
                        fit: BoxFit.scaleDown,
                        child: Text(
                          '6-Digit Code',
                          maxLines: 1,
                          softWrap: false,
                          style: TextStyle(fontSize: 12),
                        ),
                      ),
                    ),
                  ],
                  selected: {_section},
                  onSelectionChanged: (s) {
                    if (s.isNotEmpty) setState(() => _section = s.first);
                  },
                );
              },
            ),
            const SizedBox(height: 20),
            switch (_section) {
              _DevicesSection.trusted => _buildTrustedList(context, repo),
              _DevicesSection.qr => _buildQrSection(context, repo),
              _DevicesSection.code => _buildCodeSection(context, repo),
            },
          ],
        );
      },
    );
  }

  Widget _buildTrustedList(BuildContext context, PairingRepository repo) {
    final scheme = Theme.of(context).colorScheme;
    if (repo.trusted.isEmpty) {
      return EmptyStateCard(
        icon: Icons.shield_outlined,
        title: 'No paired devices yet',
        subtitle:
            'Pair your own devices as "Mine" to auto-accept transfers and pin their identity keys against tampering.',
        action: Wrap(
          spacing: 10,
          children: [
            FilledButton.icon(
              icon: const Icon(Icons.qr_code_rounded, size: 16),
              label: const Text('Pair with QR'),
              onPressed: () => setState(() => _section = _DevicesSection.qr),
            ),
            OutlinedButton.icon(
              icon: const Icon(Icons.pin_outlined, size: 16),
              label: const Text('Use 6-digit code'),
              onPressed: () => setState(() => _section = _DevicesSection.code),
            ),
          ],
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SectionHeader(title: 'Pinned devices', count: repo.trusted.length),
        const SizedBox(height: 10),
        ...repo.trusted.map(
          (dev) => Padding(
            padding: const EdgeInsets.only(bottom: 10),
            child: Card(
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Row(
                  children: [
                    Container(
                      width: 40,
                      height: 40,
                      decoration: BoxDecoration(
                        color: scheme.primary.withValues(alpha: 0.09),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: Icon(
                        dev.isMine
                            ? Icons.devices_rounded
                            : Icons.verified_user_outlined,
                        color: scheme.primary,
                        size: 20,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Flexible(
                                child: Text(
                                  dev.name,
                                  style: const TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                              const SizedBox(width: 8),
                              StatusPill(
                                label: dev.isMine ? 'Mine' : 'Trusted',
                                color: dev.isMine
                                    ? const Color(0xFF059669)
                                    : scheme.primary,
                                showDot: false,
                              ),
                            ],
                          ),
                          const SizedBox(height: 4),
                          SelectableText(
                            dev.fingerprint,
                            style: TextStyle(
                              fontSize: 11.5,
                              fontFamily: 'monospace',
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ),
                    ),
                    Tooltip(
                      message: 'Auto-accept transfers ("Mine")',
                      child: Switch(
                        value: dev.isMine,
                        onChanged: (v) => repo.setDeviceMine(dev.deviceId, v),
                      ),
                    ),
                    IconButton(
                      tooltip: 'Revoke trust',
                      icon: const Icon(Icons.delete_outline_rounded, size: 19),
                      onPressed: () => repo.removeTrusted(dev.deviceId),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildQrSection(BuildContext context, PairingRepository repo) {
    final scheme = Theme.of(context).colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Card(
          child: SizedBox(
            width: double.infinity,
            child: Padding(
              padding: const EdgeInsets.all(20),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  const Text(
                    'Scan or copy this device\'s QR link',
                    textAlign: TextAlign.center,
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                  ),
                  const SizedBox(height: 14),
                  if (repo.qrUri.isNotEmpty)
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: Colors.white,
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: scheme.outlineVariant),
                      ),
                      child: QrImageView(data: repo.qrUri, size: 176),
                    ),
                  const SizedBox(height: 12),
                  SelectableText(
                    repo.fingerprint,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 12,
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                  const SizedBox(height: 12),
                  OutlinedButton.icon(
                    icon: const Icon(Icons.copy_rounded, size: 16),
                    label: const Text('Copy pairing link'),
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: repo.qrUri));
                      _notify('Pairing link copied to clipboard');
                    },
                  ),
                ],
              ),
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
                const Text(
                  'Paste another device\'s QR link',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _qrInput,
                  decoration: const InputDecoration(
                    hintText: 'crosharing://pair?ip=...',
                  ),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text(
                    'Mark as "Mine" (auto-accept transfers)',
                    style: TextStyle(fontSize: 13),
                  ),
                  value: _isMine,
                  onChanged: (v) => setState(() => _isMine = v),
                ),
                FilledButton(
                  onPressed: () {
                    final resp = repo.pairByQR(_qrInput.text, isMine: _isMine);
                    if (resp['ok'] == true) {
                      _qrInput.clear();
                      setState(() => _section = _DevicesSection.trusted);
                      _notify('Device paired and fingerprint pinned!');
                    } else {
                      _notify('Pairing failed: ${resp['error']}');
                    }
                  },
                  child: const Text('Pair via link'),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _buildCodeSection(BuildContext context, PairingRepository repo) {
    final scheme = Theme.of(context).colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Card(
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              children: [
                const Text(
                  'Show a one-time 6-digit code',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 6),
                Text(
                  'Uses SPAKE2 so nobody on the Wi-Fi can guess or intercept it. Valid for 2 minutes.',
                  textAlign: TextAlign.center,
                  style: TextStyle(
                    fontSize: 12,
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 16),
                if (repo.activeCode != null)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 20,
                      vertical: 10,
                    ),
                    decoration: BoxDecoration(
                      color: scheme.surfaceContainerLow,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: scheme.outlineVariant),
                    ),
                    child: SelectableText(
                      repo.activeCode!,
                      style: const TextStyle(
                        fontSize: 32,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 8,
                        fontFamily: 'monospace',
                      ),
                    ),
                  ),
                const SizedBox(height: 14),
                FilledButton.tonal(
                  onPressed: repo.startCodePairing,
                  child: Text(
                    repo.activeCode == null
                        ? 'Generate 6-digit code'
                        : 'Generate new code',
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
                const Text(
                  'Enter code shown on another device',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 12),
                if (widget.nearbyPeers.isEmpty)
                  Text(
                    'No nearby devices discovered yet. Make sure the other device is visible on Wi-Fi.',
                    style: TextStyle(
                      fontSize: 12.5,
                      color: scheme.onSurfaceVariant,
                    ),
                  )
                else
                  DropdownButtonFormField<Peer>(
                    initialValue: _selectedPeer,
                    decoration: const InputDecoration(
                      labelText: 'Target device',
                    ),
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
                const SizedBox(height: 12),
                TextField(
                  controller: _codeInput,
                  decoration: const InputDecoration(
                    labelText: '6-digit code',
                    hintText: '482910',
                    counterText: '',
                  ),
                  keyboardType: TextInputType.number,
                  maxLength: 6,
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text(
                    'Mark as "Mine" (auto-accept transfers)',
                    style: TextStyle(fontSize: 13),
                  ),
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
                            setState(() => _section = _DevicesSection.trusted);
                            _notify('Paired with ${peer.name}!');
                          } else {
                            _notify('Code pairing failed: ${resp['error']}');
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
}
