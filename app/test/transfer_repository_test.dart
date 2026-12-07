import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/transfer/transfer_models.dart';
import 'package:crosharing/transfer/transfer_repository.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  final List<Map<String, dynamic>> calls = [];

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    calls.add({'method': method, 'params': params});
    return {'ok': true};
  }

  void emit(String type, Map<String, dynamic> payload) {
    _events.add({'type': type, 'payload': payload});
  }

  @override
  void dispose() => _events.close();
}

void main() {
  test('TransferRepository tracks incoming offer, live MB/s speed, ETA, and completion', () async {
    final core = _FakeCore();
    var fakeNow = DateTime.utc(2026, 12, 7, 12, 0, 0);
    final repo = TransferRepository(core, clock: () => fakeNow);
    addTearDown(() {
      repo.dispose();
      core.dispose();
    });

    core.emit('transfer_incoming', {
      'transfer_id': 't1',
      'peer_name': 'MacBook',
      'file_name': 'movie.mp4',
      'file_size': 100 * 1024 * 1024,
      'sas': '🦊 🍎 🚀 💎',
    });
    await Future<void>.delayed(Duration.zero);

    expect(repo.nextIncoming?.transferId, 't1');
    expect(repo.nextIncoming?.sasEmojis, '🦊 🍎 🚀 💎');

    repo.respond(transferId: 't1', accept: true);
    expect(repo.nextIncoming, isNull);
    expect(core.calls.last['method'], 'respond_transfer');

    // First sample at t=0s: 0 MB transferred out of 100 MB.
    const mb = 1024 * 1024;
    core.emit('transfer_progress', {
      'transfer_id': 't1',
      'direction': 'receive',
      'peer_name': 'MacBook',
      'file_name': 'movie.mp4',
      'bytes_done': 0,
      'total_bytes': 100 * mb,
      'status': 'receiving',
      'sas': '🦊 🍎 🚀 💎',
    });
    await Future<void>.delayed(Duration.zero);

    // Second sample at t=1s: 25 MB transferred -> 25.0 MB/s, 75 MB left -> 3s ETA!
    fakeNow = fakeNow.add(const Duration(seconds: 1));
    core.emit('transfer_progress', {
      'transfer_id': 't1',
      'direction': 'receive',
      'peer_name': 'MacBook',
      'file_name': 'movie.mp4',
      'bytes_done': 25 * mb,
      'total_bytes': 100 * mb,
      'status': 'receiving',
      'sas': '🦊 🍎 🚀 💎',
    });
    await Future<void>.delayed(Duration.zero);

    final active = repo.transfers.single;
    expect(active.progress, 0.25);
    expect(formatSpeed(active.bytesPerSec), '25.0 MB/s');
    expect(active.etaSeconds, 3);
    expect(formatEta(active.etaSeconds), '3s left');
    expect(repo.activeCount, 1);

    core.emit('transfer_complete', {
      'transfer_id': 't1',
      'direction': 'receive',
      'peer_name': 'MacBook',
      'file_name': 'movie.mp4',
      'total_bytes': 100 * mb,
      'saved_path': '/tmp/movie.mp4',
    });
    await Future<void>.delayed(Duration.zero);
    expect(repo.transfers.single.status, TransferStatus.complete);
    expect(repo.transfers.single.etaSeconds, isNull);
    expect(repo.activeCount, 0);

    repo.cancel('t1');
    expect(core.calls.last['method'], 'cancel_transfer');

    core.emit('text_received', {
      'transfer_id': 'txt1',
      'peer_name': 'iPhone',
      'text': 'https://crosharing.dev',
      'is_mine': false,
    });
    await Future<void>.delayed(Duration.zero);
    expect(repo.receivedTexts.length, 1);
    expect(repo.receivedTexts.single.isUrl, isTrue);
  });
}
