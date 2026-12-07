import 'dart:async';
import 'dart:collection';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../core_bridge/core_client.dart';
import '../discovery/peer.dart';
import 'transfer_models.dart';

/// Internal helper that smooths transfer speed (MB/s) using a moving average
/// so the live speed & ETA readout doesn't jump wildly between chunks.
class _SpeedSample {
  _SpeedSample({required this.time, required this.bytes});

  DateTime time;
  int bytes;
  double smoothedBps = 0;
}

/// Manages sending files/text, responding to incoming offers, and tracking
/// live transfer progress, MB/s speed, and ETA from the Go core.
class TransferRepository extends ChangeNotifier {
  TransferRepository(this._core, {DateTime Function()? clock})
    : _clock = clock ?? DateTime.now {
    _sub = _core.events.listen(_handleEvent);
  }

  final CoreClient _core;
  final DateTime Function() _clock;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  final Map<String, TransferItem> _transfers = {};
  final Map<String, _SpeedSample> _speedSamples = {};
  final Queue<IncomingTransferRequest> _incomingQueue = Queue();
  final List<ReceivedTextItem> _receivedTexts = [];

  List<TransferItem> get transfers => _transfers.values.toList().reversed.toList();
  List<ReceivedTextItem> get receivedTexts => List.unmodifiable(_receivedTexts);

  /// Count of currently active (waiting or transferring) items for UI badges.
  int get activeCount => _transfers.values.where((t) => t.isActive).length;

  IncomingTransferRequest? get nextIncoming =>
      _incomingQueue.isEmpty ? null : _incomingQueue.first;

  /// Starts sending a single file to the selected peer.
  Map<String, dynamic> sendFile({
    required Peer peer,
    required String filePath,
  }) {
    return sendItems(peer: peer, paths: [filePath]);
  }

  /// Starts sending multiple files and/or folders (optionally resuming by ID).
  Map<String, dynamic> sendItems({
    required Peer peer,
    required List<String> paths,
    String? transferId,
  }) {
    return _core.call('send_items', {
      'ip': peer.ip,
      'port': peer.port,
      'paths': paths,
      if (transferId != null && transferId.isNotEmpty) 'transfer_id': transferId,
    });
  }

  /// Cancels an active or waiting transfer.
  Map<String, dynamic> cancel(String transferId) {
    return _core.call('cancel_transfer', {'transfer_id': transferId});
  }

  /// Sends clipboard or text content (up to 1 MB) to the selected peer.
  Map<String, dynamic> sendText({
    required Peer peer,
    required String text,
  }) {
    return _core.call('send_text', {
      'ip': peer.ip,
      'port': peer.port,
      'text': text,
    });
  }

  /// Clears finished or errored transfers from the local session view.
  void clearFinished() {
    _transfers.removeWhere((_, item) => !item.isActive);
    notifyListeners();
  }

  /// Accepts or declines the current incoming transfer offer.
  Map<String, dynamic> respond({
    required String transferId,
    required bool accept,
  }) {
    _incomingQueue.removeWhere((req) => req.transferId == transferId);
    notifyListeners();
    return _core.call('respond_transfer', {
      'transfer_id': transferId,
      'accept': accept,
    });
  }

  void _handleEvent(Map<String, dynamic> event) {
    final type = event['type'];
    final payload = event['payload'];
    if (payload is! Map<String, dynamic>) return;

    switch (type) {
      case 'transfer_incoming':
        final req = IncomingTransferRequest.fromJson(payload);
        if (req.transferId.isNotEmpty) {
          _incomingQueue.add(req);
          notifyListeners();
        }
        break;
      case 'transfer_progress':
        final id = (payload['transfer_id'] ?? '') as String;
        if (id.isEmpty) return;
        final statusStr = (payload['status'] ?? '') as String;
        final bytesDone = (payload['bytes_done'] as num?)?.toInt() ?? 0;
        final totalBytes = (payload['total_bytes'] as num?)?.toInt() ?? 0;
        final fileCount = (payload['file_count'] as num?)?.toInt() ?? 1;
        final isWaiting = statusStr == 'waiting_accept';

        final (bps, eta) = isWaiting
            ? (0.0, null)
            : _updateSpeedAndEta(id, bytesDone, totalBytes);

        _transfers[id] = TransferItem(
          transferId: id,
          direction: (payload['direction'] ?? 'send') as String,
          peerName: (payload['peer_name'] ?? 'Peer') as String,
          fileName: (payload['file_name'] ?? 'file') as String,
          bytesDone: bytesDone,
          totalBytes: totalBytes,
          fileCount: fileCount,
          bytesPerSec: bps,
          etaSeconds: eta,
          status: isWaiting
              ? TransferStatus.waitingAccept
              : TransferStatus.transferring,
          sasEmojis: (payload['sas'] ?? '') as String,
        );
        notifyListeners();
        break;
      case 'transfer_complete':
        final id = (payload['transfer_id'] ?? '') as String;
        if (id.isEmpty) return;
        _speedSamples.remove(id);
        final total = (payload['total_bytes'] as num?)?.toInt() ?? 0;
        final existing = _transfers[id];
        _transfers[id] = (existing ??
                TransferItem(
                  transferId: id,
                  direction: (payload['direction'] ?? 'receive') as String,
                  peerName: (payload['peer_name'] ?? 'Peer') as String,
                  fileName: (payload['file_name'] ?? 'file') as String,
                  bytesDone: total,
                  totalBytes: total,
                  status: TransferStatus.complete,
                ))
            .copyWith(
          bytesDone: total,
          totalBytes: total,
          bytesPerSec: 0,
          clearEta: true,
          status: TransferStatus.complete,
          savedPath: payload['saved_path'] as String?,
        );
        notifyListeners();
        break;
      case 'transfer_error':
        final id = (payload['transfer_id'] ?? '') as String;
        if (id.isEmpty) return;
        _speedSamples.remove(id);
        final existing = _transfers[id];
        _transfers[id] = (existing ??
                TransferItem(
                  transferId: id,
                  direction: (payload['direction'] ?? 'send') as String,
                  peerName: (payload['peer_name'] ?? 'Peer') as String,
                  fileName: (payload['file_name'] ?? 'file') as String,
                  bytesDone: 0,
                  totalBytes: 0,
                  status: TransferStatus.error,
                ))
            .copyWith(
          bytesPerSec: 0,
          clearEta: true,
          status: TransferStatus.error,
          error: (payload['error'] ?? 'Transfer failed') as String,
        );
        notifyListeners();
        break;
      case 'text_received':
        final item = ReceivedTextItem(
          transferId: (payload['transfer_id'] ?? '') as String,
          peerName: (payload['peer_name'] ?? 'Peer') as String,
          text: (payload['text'] ?? '') as String,
          isMine: (payload['is_mine'] as bool?) ?? false,
        );
        _receivedTexts.insert(0, item);
        // Desktop & Android auto-copy text from "Mine" devices; iOS uses the Copy button.
        if (item.isMine && !Platform.isIOS) {
          Clipboard.setData(ClipboardData(text: item.text));
        }
        notifyListeners();
        break;
    }
  }

  /// Calculates smoothed speed (bytes/sec) and remaining ETA (seconds).
  (double, int?) _updateSpeedAndEta(String id, int bytesDone, int totalBytes) {
    final now = _clock();
    final sample = _speedSamples[id];
    if (sample == null) {
      _speedSamples[id] = _SpeedSample(time: now, bytes: bytesDone);
      return (0.0, null);
    }

    final dtMs = now.difference(sample.time).inMilliseconds;
    final deltaBytes = bytesDone - sample.bytes;
    if (dtMs >= 50 && deltaBytes > 0) {
      final instantBps = deltaBytes / (dtMs / 1000.0);
      // Blend 35% new reading + 65% previous reading for a steady readout.
      sample.smoothedBps = sample.smoothedBps <= 0
          ? instantBps
          : (0.35 * instantBps + 0.65 * sample.smoothedBps);
      sample.time = now;
      sample.bytes = bytesDone;
    }

    final bps = sample.smoothedBps;
    if (bps <= 0 || totalBytes <= bytesDone) {
      return (bps, totalBytes <= bytesDone && bps > 0 ? 0 : null);
    }
    final remaining = totalBytes - bytesDone;
    final eta = (remaining / bps).ceil();
    return (bps, eta);
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
}
