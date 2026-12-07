import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../transfer/transfer_models.dart';
import '../../transfer/transfer_repository.dart';
import '../widgets/empty_state_card.dart';
import '../widgets/section_header.dart';
import '../widgets/status_pill.dart';
import '../widgets/transfer_card.dart';

/// Shows live & completed file transfers (with MB/s speed and ETA) alongside
/// received clipboard/text snippets.
class ActivityTab extends StatelessWidget {
  const ActivityTab({
    super.key,
    required this.transfers,
  });

  final TransferRepository? transfers;

  @override
  Widget build(BuildContext context) {
    final repo = transfers;
    final items = repo?.transfers ?? const [];
    final texts = repo?.receivedTexts ?? const [];
    final hasFinished = items.any((t) => !t.isActive);

    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        SectionHeader(
          title: 'Transfers',
          count: items.length,
          trailing: hasFinished
              ? TextButton(
                  onPressed: repo?.clearFinished,
                  child: const Text('Clear finished'),
                )
              : null,
        ),
        const SizedBox(height: 10),
        if (items.isEmpty)
          const EmptyStateCard(
            icon: Icons.swap_vert_rounded,
            title: 'No file transfers yet',
            subtitle:
                'Active transfers show live progress, MB/s speed, ETA, and 4-emoji verification codes here.',
          )
        else
          ...items.map(
            (item) => Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: TransferCard(
                item: item,
                onCancel: item.isActive
                    ? () => repo?.cancel(item.transferId)
                    : null,
              ),
            ),
          ),
        const SizedBox(height: 24),
        SectionHeader(
          title: 'Clipboard & text',
          count: texts.length,
        ),
        const SizedBox(height: 10),
        if (texts.isEmpty)
          const EmptyStateCard(
            icon: Icons.content_paste_rounded,
            title: 'No shared text yet',
            subtitle:
                'Text and links sent from other devices appear here for quick copying.',
          )
        else
          ...texts.map(
            (t) => Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: _ReceivedTextCard(item: t),
            ),
          ),
      ],
    );
  }
}

class _ReceivedTextCard extends StatelessWidget {
  const _ReceivedTextCard({required this.item});

  final ReceivedTextItem item;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: 34,
              height: 34,
              decoration: BoxDecoration(
                color: scheme.surfaceContainerLow,
                borderRadius: BorderRadius.circular(8),
              ),
              child: Icon(
                item.isUrl ? Icons.link_rounded : Icons.notes_rounded,
                size: 18,
                color: scheme.primary,
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SelectableText(
                    item.text,
                    maxLines: 4,
                    style: TextStyle(
                      fontSize: 13,
                      color: scheme.onSurface,
                    ),
                  ),
                  const SizedBox(height: 6),
                  Row(
                    children: [
                      Text(
                        'From ${item.peerName}',
                        style: TextStyle(
                          fontSize: 11.5,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                      if (item.isMine) ...[
                        const SizedBox(width: 8),
                        const StatusPill(
                          label: 'Auto-copied',
                          color: Color(0xFF059669),
                          showDot: false,
                        ),
                      ],
                    ],
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            OutlinedButton.icon(
              icon: const Icon(Icons.copy_rounded, size: 15),
              label: const Text('Copy'),
              onPressed: () {
                Clipboard.setData(ClipboardData(text: item.text));
                ScaffoldMessenger.of(context).showSnackBar(
                  const SnackBar(content: Text('Copied to clipboard')),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}
