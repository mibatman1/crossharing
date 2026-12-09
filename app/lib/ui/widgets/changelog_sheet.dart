import 'package:flutter/material.dart';

import 'status_pill.dart';

/// Structured release entry shown in the in-app Changelog viewer.
class ChangelogRelease {
  const ChangelogRelease({
    required this.version,
    required this.date,
    required this.tag,
    required this.added,
    required this.fixed,
  });

  final String version;
  final String date;
  final String tag;
  final List<String> added;
  final List<String> fixed;
}

const List<ChangelogRelease> kCroSharingChangelog = [
  ChangelogRelease(
    version: '1.1.0-phase2',
    date: '2026-12-09',
    tag: 'Latest',
    added: [
      'Opt-in Internet Mode (Magic Wormhole) for E2EE transfers across separate networks.',
      'CroSharing app icons across iOS, macOS, Android, and Windows.',
      'UI animations: scanning radar pulse, smooth tab transitions, and card micro-interactions.',
      'Custom device name and custom receive save folder in Settings (persisted in SQLite).',
      'In-app Changelog viewer in Settings → About.',
    ],
    fixed: [
      'Android biometric prompt (MainActivity now extends FlutterFragmentActivity).',
      'Responsive Nearby status card and single-line SegmentedButton labels on narrow phones.',
      'Centered QR Pair card layout in Devices tab.',
      'Safe tab-switch animations and rename dialog controller lifecycle (_dependents.isEmpty).',
      'Windows relative path slash normalization and CI packaging for Android & Windows.',
    ],
  ),
  ChangelogRelease(
    version: '1.0.0',
    date: '2026-12-07',
    tag: 'v1.0',
    added: [
      'F0–F1: Go core FFI bridge + Bonjour/mDNS & UDP discovery + manual IP fallback.',
      'F2–F3: QUIC mutual-TLS E2EE transfers, 4-emoji SAS, 4 MiB block resume, and BLAKE3 checks.',
      'F4–F5: QR & 6-digit SPAKE2 pairing, "Mine" auto-accept, and clipboard/text sharing.',
      'F6–F7: Local Browser Link (download/upload + optional PIN), biometric lock, and trust sync.',
      'F8–F9: Desktop tray/menu bar, OS share-in, diagnostics, light/dark theme, and release installers.',
    ],
    fixed: [],
  ),
];

/// Opens a scrollable modal sheet displaying CroSharing's version changelog.
Future<void> showChangelogSheet(BuildContext context) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    showDragHandle: true,
    builder: (ctx) {
      final scheme = Theme.of(ctx).colorScheme;
      return DraggableScrollableSheet(
        expand: false,
        initialChildSize: 0.72,
        minChildSize: 0.45,
        maxChildSize: 0.92,
        builder: (context, scrollController) => ListView(
          controller: scrollController,
          padding: const EdgeInsets.fromLTRB(20, 4, 20, 24),
          children: [
            Row(
              children: [
                Icon(Icons.history_edu_rounded, color: scheme.primary, size: 22),
                const SizedBox(width: 10),
                const Expanded(
                  child: Text(
                    'Changelog',
                    style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700),
                  ),
                ),
                IconButton(
                  tooltip: 'Close',
                  onPressed: () => Navigator.of(ctx).pop(),
                  icon: const Icon(Icons.close_rounded),
                ),
              ],
            ),
            const SizedBox(height: 12),
            for (final release in kCroSharingChangelog)
              Card(
                margin: const EdgeInsets.only(bottom: 12),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Text(
                            'v${release.version}',
                            style: const TextStyle(
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          const SizedBox(width: 8),
                          StatusPill(
                            label: release.tag,
                            color: release.tag == 'Latest'
                                ? const Color(0xFF059669)
                                : scheme.primary,
                            showDot: false,
                          ),
                          const Spacer(),
                          Text(
                            release.date,
                            style: TextStyle(
                              fontSize: 12,
                              color: scheme.onSurfaceVariant,
                              fontFamily: 'monospace',
                            ),
                          ),
                        ],
                      ),
                      if (release.added.isNotEmpty) ...[
                        const SizedBox(height: 12),
                        Text(
                          'Added',
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                            color: scheme.primary,
                          ),
                        ),
                        const SizedBox(height: 6),
                        for (final item in release.added)
                          _BulletLine(text: item),
                      ],
                      if (release.fixed.isNotEmpty) ...[
                        const SizedBox(height: 10),
                        const Text(
                          'Fixed',
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                            color: Color(0xFF059669),
                          ),
                        ),
                        const SizedBox(height: 6),
                        for (final item in release.fixed)
                          _BulletLine(text: item),
                      ],
                    ],
                  ),
                ),
              ),
          ],
        ),
      );
    },
  );
}

class _BulletLine extends StatelessWidget {
  const _BulletLine({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '• ',
            style: TextStyle(
              fontSize: 12.5,
              color: scheme.onSurfaceVariant,
              fontWeight: FontWeight.w600,
            ),
          ),
          Expanded(
            child: Text(
              text,
              style: TextStyle(
                fontSize: 12.5,
                height: 1.35,
                color: scheme.onSurface,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
