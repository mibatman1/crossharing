import 'package:flutter/material.dart';

import '../../transfer/transfer_models.dart';
import 'status_pill.dart';

/// Displays one file transfer with a clean progress bar, live MB/s speed,
/// remaining ETA, 4-emoji SAS badge, and cancel button.
class TransferCard extends StatelessWidget {
  const TransferCard({
    super.key,
    required this.item,
    this.onCancel,
  });

  final TransferItem item;
  final VoidCallback? onCancel;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final isSend = item.direction == 'send';
    final peerPrefix = isSend ? 'To' : 'From';
    final percent = (item.progress * 100).round();

    final speedLabel = formatSpeed(item.bytesPerSec);
    final etaLabel = formatEta(item.etaSeconds);
    final liveThroughput = [
      if (speedLabel.isNotEmpty) speedLabel,
      if (etaLabel.isNotEmpty) etaLabel,
    ].join('  •  ');

    final (badgeText, badgeColor) = switch (item.status) {
      TransferStatus.waitingAccept => ('Waiting', const Color(0xFFD97706)),
      TransferStatus.transferring => ('$percent%', scheme.primary),
      TransferStatus.complete => ('Done', const Color(0xFF059669)),
      TransferStatus.error => ('Failed', scheme.error),
    };

    final subtitleText = switch (item.status) {
      TransferStatus.waitingAccept =>
        'Waiting for ${item.peerName} to accept...',
      TransferStatus.transferring =>
        '${formatBytes(item.bytesDone)} of ${formatBytes(item.totalBytes)}'
            '${liveThroughput.isNotEmpty ? "   •   $liveThroughput" : ""}',
      TransferStatus.complete => item.savedPath != null
          ? '${formatBytes(item.totalBytes)}  •  Saved to ${item.savedPath}'
          : 'Sent ${formatBytes(item.totalBytes)}',
      TransferStatus.error => item.error ?? 'Transfer failed',
    };

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 34,
                  height: 34,
                  decoration: BoxDecoration(
                    color: scheme.surfaceContainerLow,
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: Icon(
                    isSend
                        ? Icons.arrow_upward_rounded
                        : Icons.arrow_downward_rounded,
                    size: 18,
                    color: scheme.primary,
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        item.fileName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 13.5,
                          fontWeight: FontWeight.w600,
                          color: scheme.onSurface,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '$peerPrefix ${item.peerName}',
                        style: TextStyle(
                          fontSize: 12,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
                if (item.sasEmojis.isNotEmpty && item.isActive) ...[
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 8,
                      vertical: 4,
                    ),
                    decoration: BoxDecoration(
                      color: scheme.surfaceContainerLow,
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Text(
                      item.sasEmojis,
                      style: const TextStyle(fontSize: 13),
                    ),
                  ),
                  const SizedBox(width: 8),
                ],
                AnimatedSwitcher(
                  duration: const Duration(milliseconds: 200),
                  child: StatusPill(
                    key: ValueKey(badgeText),
                    label: badgeText,
                    color: badgeColor,
                    showDot: item.isActive,
                  ),
                ),
                if (onCancel != null) ...[
                  const SizedBox(width: 4),
                  IconButton(
                    tooltip: 'Cancel transfer',
                    visualDensity: VisualDensity.compact,
                    icon: const Icon(Icons.close_rounded, size: 18),
                    onPressed: onCancel,
                  ),
                ],
              ],
            ),
            const SizedBox(height: 12),
            ClipRRect(
              borderRadius: BorderRadius.circular(999),
              child: item.status == TransferStatus.waitingAccept
                  ? LinearProgressIndicator(
                      minHeight: 5,
                      value: null,
                      backgroundColor: scheme.surfaceContainerLow,
                      color: badgeColor,
                    )
                  : TweenAnimationBuilder<double>(
                      tween: Tween<double>(end: item.progress.clamp(0.0, 1.0)),
                      duration: const Duration(milliseconds: 220),
                      curve: Curves.easeOutCubic,
                      builder: (context, value, _) => LinearProgressIndicator(
                        minHeight: 5,
                        value: value,
                        backgroundColor: scheme.surfaceContainerLow,
                        color: badgeColor,
                      ),
                    ),
            ),
            const SizedBox(height: 8),
            Text(
              subtitleText,
              style: TextStyle(
                fontSize: 12,
                color: item.status == TransferStatus.error
                    ? scheme.error
                    : scheme.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
