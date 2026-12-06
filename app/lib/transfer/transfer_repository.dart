import 'dart:async';
import 'dart:collection';

import 'package:flutter/foundation.dart';

import '../core_bridge/core_client.dart';
import '../discovery/peer.dart';
import 'transfer_models.dart';

/// Manages sending files, responding to incoming offers, and tracking
/// live transfer progress from the Go core (Observer + Facade).
class TransferRepository extends ChangeNotifier {
  TransferRepository(this._core) {
    _sub = _core.events.listen(_handleEvent);
  }

  final CoreClient _core;
  late final StreamSubscription<Map<String, dynamic>> _sub;

  final Map<String, TransferItem> _transfers = {};
  final Queue<IncomingTransferRequest> _incomingQueue = Queue();

  List<TransferItem> get transfers => _transfers.values.toList().reversed.toList();
  IncomingTransferRequest? get nextIncoming =>
      _incomingQueue.isEmpty ? null : _incomingQueue.first;

  /// Starts sending a single file to the selected peer.
  Map<String, dynamic> sendFile({
    required Peer peer,
    required String filePath,
  }) {
    return _core.call('send_file', {
      'ip': peer.ip,
      'port': peer.port,
      'file_path': filePath,
    });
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
        _transfers[id] = TransferItem(
          transferId: id,
          direction: (payload['direction'] ?? 'send') as String,
          peerName: (payload['peer_name'] ?? 'Peer') as String,
          fileName: (payload['file_name'] ?? 'file') as String,
          bytesDone: (payload['bytes_done'] as num?)?.toInt() ?? 0,
          totalBytes: (payload['total_bytes'] as num?)?.toInt() ?? 0,
          status: statusStr == 'waiting_accept'
              ? TransferStatus.waitingAccept
              : TransferStatus.transferring,
          sasEmojis: (payload['sas'] ?? '') as String,
        );
        notifyListeners();
        break;
      case 'transfer_complete':
        final id = (payload['transfer_id'] ?? '') as String;
        if (id.isEmpty) return;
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
          status: TransferStatus.complete,
          savedPath: payload['saved_path'] as String?,
        );
        notifyListeners();
        break;
      case 'transfer_error':
        final id = (payload['transfer_id'] ?? '') as String;
        if (id.isEmpty) return;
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
          status: TransferStatus.error,
          error: (payload['error'] ?? 'Transfer failed') as String,
        );
        notifyListeners();
        break;
    }
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
}
