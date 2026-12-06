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
  test('TransferRepository tracks incoming offer, progress, and completion', () async {
    final core = _FakeCore();
    final repo = TransferRepository(core);
    addTearDown(() {
      repo.dispose();
      core.dispose();
    });

    core.emit('transfer_incoming', {
      'transfer_id': 't1',
      'peer_name': 'MacBook',
      'file_name': 'hello.txt',
      'file_size': 1024,
      'sas': '🦊 🍎 🚀 💎',
    });
    await Future<void>.delayed(Duration.zero);

    expect(repo.nextIncoming?.transferId, 't1');
    expect(repo.nextIncoming?.sasEmojis, '🦊 🍎 🚀 💎');

    repo.respond(transferId: 't1', accept: true);
    expect(repo.nextIncoming, isNull);
    expect(core.calls.last['method'], 'respond_transfer');

    core.emit('transfer_progress', {
      'transfer_id': 't1',
      'direction': 'receive',
      'peer_name': 'MacBook',
      'file_name': 'hello.txt',
      'bytes_done': 512,
      'total_bytes': 1024,
      'status': 'receiving',
      'sas': '🦊 🍎 🚀 💎',
    });
    await Future<void>.delayed(Duration.zero);
    expect(repo.transfers.single.progress, 0.5);

    core.emit('transfer_complete', {
      'transfer_id': 't1',
      'direction': 'receive',
      'peer_name': 'MacBook',
      'file_name': 'hello.txt',
      'total_bytes': 1024,
      'saved_path': '/tmp/hello.txt',
    });
    await Future<void>.delayed(Duration.zero);
    expect(repo.transfers.single.status, TransferStatus.complete);
    expect(repo.transfers.single.savedPath, '/tmp/hello.txt');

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
