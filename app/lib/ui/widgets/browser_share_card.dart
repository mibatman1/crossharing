import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../webshare/browser_share_repository.dart';
import 'status_pill.dart';

/// Displays an active local browser-link session with its QR code, copyable
/// URL, explicit "not encrypted" notice, and Stop button.
class BrowserShareCard extends StatelessWidget {
  const BrowserShareCard({
    super.key,
    required this.status,
    required this.onStop,
  });

  final BrowserShareStatus status;
  final VoidCallback onStop;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final isUpload = status.mode == 'upload';

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.language_rounded, size: 20),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    isUpload
                        ? 'Receive from any browser'
                        : 'Share via browser link',
                    style: const TextStyle(
                      fontSize: 14,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                StatusPill(
                  label: status.hasPin ? 'PIN protected' : 'Active',
                  color: const Color(0xFFD97706),
                ),
              ],
            ),
            const SizedBox(height: 10),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: const Color(0xFFFEF3C7),
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: const Color(0xFFFCD34D)),
              ),
              child: const Text(
                'Local Wi-Fi HTTP only (not end-to-end encrypted). Expires in 30 min.',
                style: TextStyle(fontSize: 12, color: Color(0xFF92400E)),
              ),
            ),
            const SizedBox(height: 14),
            Center(
              child: Container(
                padding: const EdgeInsets.all(10),
                decoration: BoxDecoration(
                  color: Colors.white,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: scheme.outlineVariant),
                ),
                child: QrImageView(data: status.url, size: 148),
              ),
            ),
            const SizedBox(height: 12),
            SelectableText(
              status.url,
              style: TextStyle(
                fontFamily: 'monospace',
                fontSize: 12,
                color: scheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 12),
            Row(
              children: [
                OutlinedButton.icon(
                  icon: const Icon(Icons.copy_rounded, size: 15),
                  label: const Text('Copy link'),
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: status.url));
                    ScaffoldMessenger.of(context).showSnackBar(
                      const SnackBar(content: Text('Browser link copied')),
                    );
                  },
                ),
                const Spacer(),
                FilledButton.tonal(
                  onPressed: onStop,
                  child: const Text('Stop sharing'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
