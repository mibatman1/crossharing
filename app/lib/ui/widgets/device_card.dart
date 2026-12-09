import 'package:flutter/material.dart';

import '../../discovery/peer.dart';
import 'status_pill.dart';

/// Crisp card representing one nearby CroSharing device with hover & press animations.
class DeviceCard extends StatefulWidget {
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

  @override
  State<DeviceCard> createState() => _DeviceCardState();
}

class _DeviceCardState extends State<DeviceCard> {
  bool _hovered = false;
  bool _pressed = false;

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
    final peer = widget.peer;
    final trusted = widget.isTrusted || peer.isTrusted;

    return TweenAnimationBuilder<double>(
      tween: Tween<double>(begin: 0, end: 1),
      duration: const Duration(milliseconds: 240),
      curve: Curves.easeOutCubic,
      builder: (context, t, child) => Opacity(
        opacity: t,
        child: Transform.translate(
          offset: Offset(0, (1 - t) * 10),
          child: child,
        ),
      ),
      child: Semantics(
        button: true,
        label: 'Send to ${peer.name} at ${peer.ip}',
        child: MouseRegion(
          onEnter: (_) => setState(() => _hovered = true),
          onExit: (_) => setState(() => _hovered = false),
          child: AnimatedScale(
            scale: _pressed ? 0.985 : 1.0,
            duration: const Duration(milliseconds: 110),
            curve: Curves.easeOutCubic,
            child: Card(
              clipBehavior: Clip.antiAlias,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(14),
                side: BorderSide(
                  color: _hovered
                      ? scheme.primary.withValues(alpha: 0.45)
                      : scheme.outlineVariant,
                ),
              ),
              child: InkWell(
                onTap: widget.onTap,
                onHighlightChanged: (v) => setState(() => _pressed = v),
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
                        if (widget.isMine) ...[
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
              if (widget.actionLabel != null)
                FilledButton.tonal(
                  onPressed: widget.onTap,
                  child: Text(widget.actionLabel!),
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
    ),
    ),
    ),
    );
  }
}
