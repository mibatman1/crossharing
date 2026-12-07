import 'package:flutter/material.dart';

import '../../discovery/peer.dart';
import 'status_pill.dart';

/// Crisp card representing one nearby CroSharing device.
class DeviceCard extends StatelessWidget {
  const DeviceCard({
    super.key,
    required this.peer,
    required this.onTap,
    this.isTrusted = false,
    this.isMine = false,
    this.actionLabel,
  });

  final Peer peer;
  final VoidCallback onTap;
  final bool isTrusted;
  final bool isMine;
  final String? actionLabel;

  IconData _iconForType(String type) {
    switch (type) {
      case 'phone':
        return Icons.smartphone_rounded;
      case 'tablet':
        return Icons.tablet_mac_rounded;
      case 'desktop':
        return Icons.desktop_windows_rounded;
      default:
        return Icons.laptop_mac_rounded;
    }
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final trusted = isTrusted || peer.isTrusted;

    return Semantics(
      button: true,
      label: 'Send to ${peer.name} at ${peer.ip}',
      child: Card(
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
          child: Row(
            children: [
              Container(
                width: 42,
                height: 42,
                decoration: BoxDecoration(
                  color: scheme.primary.withValues(alpha: 0.09),
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Icon(
                  _iconForType(peer.type),
                  color: scheme.primary,
                  size: 21,
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            peer.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w600,
                              color: scheme.onSurface,
                            ),
                          ),
                        ),
                        if (isMine) ...[
                          const SizedBox(width: 8),
                          const StatusPill(
                            label: 'Mine',
                            color: Color(0xFF059669),
                            showDot: false,
                          ),
                        ] else if (trusted) ...[
                          const SizedBox(width: 8),
                          StatusPill(
                            label: 'Trusted',
                            color: scheme.primary,
                            showDot: false,
                          ),
                        ],
                      ],
                    ),
                    const SizedBox(height: 4),
                    Text(
                      '${peer.ip}:${peer.port}  •  ${peer.source.toUpperCase()}',
                      style: TextStyle(
                        fontSize: 12,
                        color: scheme.onSurfaceVariant,
                        fontFamily: 'monospace',
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 12),
              if (actionLabel != null)
                FilledButton.tonal(
                  onPressed: onTap,
                  child: Text(actionLabel!),
                )
              else
                Icon(
                  Icons.arrow_forward_ios_rounded,
                  size: 14,
                  color: scheme.onSurfaceVariant,
                ),
            ],
          ),
        ),
      ),
    ),
    );
  }
}
