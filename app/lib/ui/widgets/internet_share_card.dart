import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../internet/internet_repository.dart';
import 'status_pill.dart';

/// Opt-in Phase 2 widget for sending and receiving across separate networks
/// via Magic Wormhole relays (E2EE PAKE + secretbox).
class InternetShareCard extends StatefulWidget {
  const InternetShareCard({
    super.key,
    required this.internet,
    required this.stagedPaths,
    required this.stagedText,
    required this.textMode,
  });

  final InternetRepository internet;
  final List<String> stagedPaths;
  final String stagedText;
  final bool textMode;

  @override
  State<InternetShareCard> createState() => _InternetShareCardState();
}

class _InternetShareCardState extends State<InternetShareCard> {
  final TextEditingController _codeCtrl = TextEditingController();
  String? _localError;

  @override
  void dispose() {
    _codeCtrl.dispose();
    super.dispose();
  }

  void _sendOverInternet() {
    setState(() => _localError = null);
    final resp = widget.textMode
        ? widget.internet.send(text: widget.stagedText)
        : widget.internet.send(paths: widget.stagedPaths);
    if (resp['ok'] != true) {
      setState(
        () => _localError = (resp['error'] ?? 'Internet send failed').toString(),
      );
    }
  }

  void _receiveOverInternet() {
    setState(() => _localError = null);
    final code = _codeCtrl.text.trim();
    if (code.isEmpty) {
      setState(() => _localError = 'Enter a wormhole code first.');
      return;
    }
    final resp = widget.internet.receive(code);
    if (resp['ok'] == true) {
      _codeCtrl.clear();
    } else {
      setState(
        () => _localError =
            (resp['error'] ?? 'Internet receive failed').toString(),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final hasStaged = widget.textMode
        ? widget.stagedText.trim().isNotEmpty
        : widget.stagedPaths.isNotEmpty;

    return ListenableBuilder(
      listenable: widget.internet,
      builder: (context, _) {
        final enabled = widget.internet.enabled;
        final sessions = widget.internet.sessions.take(3).toList();

        return Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Icon(Icons.public_rounded, size: 20),
                    const SizedBox(width: 8),
                    const Expanded(
                      child: Text(
                        'Internet Mode (Magic Wormhole)',
                        style: TextStyle(
                          fontSize: 14,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    StatusPill(
                      label: enabled ? 'E2EE Relay' : 'Off',
                      color: enabled
                          ? const Color(0xFF16A34A)
                          : scheme.onSurfaceVariant,
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Text(
                  enabled
                      ? 'Send or receive across separate networks via free public Magic Wormhole relays (end-to-end encrypted).'
                      : 'Opt-in remote transfer across separate networks via Magic Wormhole relays. Disabled by default so CroSharing stays 100% local.',
                  style: TextStyle(
                    fontSize: 12,
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 12),
                if (!enabled)
                  FilledButton.tonalIcon(
                    onPressed: () => widget.internet.setEnabled(true),
                    icon: const Icon(Icons.cloud_done_outlined, size: 18),
                    label: const Text('Enable Internet Mode'),
                  )
                else ...[
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      FilledButton.icon(
                        onPressed: hasStaged ? _sendOverInternet : null,
                        icon: const Icon(Icons.send_rounded, size: 18),
                        label: const Text('Generate Wormhole Code'),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      Expanded(
                        child: TextField(
                          controller: _codeCtrl,
                          decoration: const InputDecoration(
                            isDense: true,
                            hintText: 'Enter code (e.g. 7-guitar-sunset)',
                            border: OutlineInputBorder(),
                          ),
                          onSubmitted: (_) => _receiveOverInternet(),
                        ),
                      ),
                      const SizedBox(width: 8),
                      OutlinedButton.icon(
                        onPressed: _receiveOverInternet,
                        icon: const Icon(Icons.download_rounded, size: 18),
                        label: const Text('Receive'),
                      ),
                    ],
                  ),
                  if (_localError != null) ...[
                    const SizedBox(height: 8),
                    Text(
                      _localError!,
                      style: TextStyle(fontSize: 12, color: scheme.error),
                    ),
                  ],
                  if (sessions.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    for (final s in sessions) _SessionTile(
                      session: s,
                      onCancel: () => widget.internet.cancel(s.sessionId),
                    ),
                  ],
                ],
              ],
            ),
          ),
        );
      },
    );
  }
}

class _SessionTile extends StatelessWidget {
  const _SessionTile({required this.session, required this.onCancel});

  final WormholeSession session;
  final VoidCallback onCancel;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final active =
        session.state == 'waiting' || session.state == 'transferring';
    final statusColor = switch (session.state) {
      'done' => const Color(0xFF16A34A),
      'error' => scheme.error,
      'cancelled' => scheme.onSurfaceVariant,
      _ => scheme.primary,
    };

    return Container(
      margin: const EdgeInsets.only(top: 8),
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHighest.withValues(alpha: 0.4),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: scheme.outlineVariant),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                session.direction == 'send'
                    ? Icons.upload_rounded
                    : Icons.download_rounded,
                size: 16,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  session.name.isNotEmpty
                      ? session.name
                      : '${session.direction} (${session.code})',
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              StatusPill(label: session.state, color: statusColor),
              if (active)
                IconButton(
                  tooltip: 'Cancel',
                  visualDensity: VisualDensity.compact,
                  onPressed: onCancel,
                  icon: const Icon(Icons.close, size: 16),
                ),
            ],
          ),
          if (session.code.isNotEmpty) ...[
            const SizedBox(height: 6),
            Row(
              children: [
                Text(
                  'Code: ',
                  style: TextStyle(
                    fontSize: 12,
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                SelectableText(
                  session.code,
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w700,
                    fontFamily: 'monospace',
                  ),
                ),
                const SizedBox(width: 6),
                IconButton(
                  tooltip: 'Copy code',
                  visualDensity: VisualDensity.compact,
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: session.code));
                    ScaffoldMessenger.of(context).showSnackBar(
                      const SnackBar(content: Text('Wormhole code copied')),
                    );
                  },
                  icon: const Icon(Icons.copy_rounded, size: 15),
                ),
              ],
            ),
          ],
          if (session.state == 'transferring') ...[
            const SizedBox(height: 6),
            LinearProgressIndicator(value: session.progress),
          ],
          if (session.savedPath.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text(
              'Saved: ${session.savedPath}',
              style: TextStyle(fontSize: 11, color: scheme.onSurfaceVariant),
            ),
          ],
          if (session.text.isNotEmpty) ...[
            const SizedBox(height: 6),
            SelectableText(
              session.text,
              style: const TextStyle(fontSize: 12),
            ),
          ],
          if (session.error.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text(
              session.error,
              style: TextStyle(fontSize: 11, color: scheme.error),
            ),
          ],
        ],
      ),
    );
  }
}
