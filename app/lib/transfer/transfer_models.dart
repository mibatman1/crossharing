/// Current state of an active or finished file transfer.
enum TransferStatus {
  waitingAccept,
  transferring,
  complete,
  error,
}

/// Incoming file offer waiting for the user to tap Accept or Decline.
class IncomingTransferRequest {
  const IncomingTransferRequest({
    required this.transferId,
    required this.peerName,
    required this.fileName,
    required this.fileSize,
    required this.sasEmojis,
    this.fileCount = 1,
  });

  final String transferId;
  final String peerName;
  final String fileName;
  final int fileSize;
  final String sasEmojis;
  final int fileCount;

  factory IncomingTransferRequest.fromJson(Map<String, dynamic> json) {
    return IncomingTransferRequest(
      transferId: (json['transfer_id'] ?? '') as String,
      peerName: (json['peer_name'] ?? 'Unknown') as String,
      fileName: (json['file_name'] ?? 'file') as String,
      fileSize: (json['file_size'] as num?)?.toInt() ?? 0,
      sasEmojis: (json['sas'] ?? '') as String,
      fileCount: (json['file_count'] as num?)?.toInt() ?? 1,
    );
  }
}

/// Live progress and completion state for one transfer shown in the UI.
class TransferItem {
  const TransferItem({
    required this.transferId,
    required this.direction,
    required this.peerName,
    required this.fileName,
    required this.bytesDone,
    required this.totalBytes,
    required this.status,
    this.sasEmojis = '',
    this.savedPath,
    this.error,
  });

  final String transferId;
  final String direction; // "send" | "receive"
  final String peerName;
  final String fileName;
  final int bytesDone;
  final int totalBytes;
  final TransferStatus status;
  final String sasEmojis;
  final String? savedPath;
  final String? error;

  double get progress {
    if (totalBytes <= 0) return status == TransferStatus.complete ? 1.0 : 0.0;
    return (bytesDone / totalBytes).clamp(0.0, 1.0);
  }

  TransferItem copyWith({
    int? bytesDone,
    int? totalBytes,
    TransferStatus? status,
    String? sasEmojis,
    String? savedPath,
    String? error,
  }) {
    return TransferItem(
      transferId: transferId,
      direction: direction,
      peerName: peerName,
      fileName: fileName,
      bytesDone: bytesDone ?? this.bytesDone,
      totalBytes: totalBytes ?? this.totalBytes,
      status: status ?? this.status,
      sasEmojis: sasEmojis ?? this.sasEmojis,
      savedPath: savedPath ?? this.savedPath,
      error: error ?? this.error,
    );
  }
}

/// Incoming clipboard/text item received from another device.
class ReceivedTextItem {
  const ReceivedTextItem({
    required this.transferId,
    required this.peerName,
    required this.text,
    required this.isMine,
  });

  final String transferId;
  final String peerName;
  final String text;
  final bool isMine;

  bool get isUrl {
    final uri = Uri.tryParse(text.trim());
    return uri != null && (uri.scheme == 'http' || uri.scheme == 'https');
  }
}

/// Formats byte counts into a short human-readable string (e.g. "4.2 MB").
String formatBytes(int bytes) {
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
  if (bytes < 1024 * 1024 * 1024) {
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }
  return '${(bytes / (1024 * 1024 * 1024)).toStringAsFixed(2)} GB';
}
