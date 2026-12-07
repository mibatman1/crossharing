import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/webshare/browser_share_repository.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  final List<String> calls = [];

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    calls.add(method);
    if (method == 'start_browser_share') {
      return {
        'ok': true,
        'result': {
          'active': true,
          'url': 'http://192.168.1.10:47772/s/abc123/',
          'mode': params?['mode'] ?? 'download',
          'port': 47772,
          'has_pin': (params?['pin'] ?? '') != '',
        },
      };
    }
    return {'ok': true};
  }

  @override
  void dispose() => _events.close();
}

void main() {
  test('BrowserShareRepository starts and stops local HTTP share', () {
    final core = _FakeCore();
    final repo = BrowserShareRepository(core);
    addTearDown(() {
      repo.dispose();
      core.dispose();
    });

    expect(repo.status.active, isFalse);

    final resp = repo.start(
      mode: 'download',
      paths: ['/tmp/a.txt'],
      pin: '1234',
    );
    expect(resp['ok'], isTrue);
    expect(repo.status.active, isTrue);
    expect(repo.status.hasPin, isTrue);
    expect(repo.status.url, contains('/s/'));

    repo.stop();
    expect(repo.status.active, isFalse);
    expect(core.calls.last, 'stop_browser_share');
  });
}
