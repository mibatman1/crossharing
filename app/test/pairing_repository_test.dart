import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/pairing/pairing_repository.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  final List<Map<String, dynamic>> trusted = [];

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    switch (method) {
      case 'get_pairing_qr':
        return {
          'ok': true,
          'result': {
            'uri': 'crosharing://pair?ip=192.168.1.5&port=47771&fp=ABCDE-FGHIJ',
            'fingerprint': 'ABCDE-FGHIJ',
          },
        };
      case 'start_code_pairing':
        return {
          'ok': true,
          'result': {'code': '482910'},
        };
      case 'pair_with_code':
        trusted.add({
          'device_id': 'p1',
          'name': 'iPhone',
          'type': 'phone',
          'fingerprint': 'ZZZZZ-YYYYY',
          'is_mine': params?['is_mine'] ?? false,
        });
        return {'ok': true};
      case 'list_trusted':
        return {
          'ok': true,
          'result': {'devices': trusted},
        };
      default:
        return {'ok': true};
    }
  }

  @override
  void dispose() => _events.close();
}

void main() {
  test('PairingRepository loads QR, generates code, and updates trusted list', () {
    final core = _FakeCore();
    final repo = PairingRepository(core);
    addTearDown(() {
      repo.dispose();
      core.dispose();
    });

    repo.load();
    expect(repo.fingerprint, 'ABCDE-FGHIJ');
    expect(repo.qrUri, contains('crosharing://pair'));

    expect(repo.startCodePairing(), '482910');

    final resp = repo.pairWithCode(
      ip: '192.168.1.20',
      port: 47771,
      code: '482910',
      isMine: true,
    );
    expect(resp['ok'], isTrue);
    expect(repo.trusted.length, 1);
    expect(repo.trusted.single.isMine, isTrue);
  });
}
