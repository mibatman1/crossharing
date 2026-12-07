import 'dart:async';

import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/internet/internet_repository.dart';
import 'package:flutter_test/flutter_test.dart';

class _FakeInternetCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  bool enabled = false;

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    switch (method) {
      case 'internet_status':
        return {
          'ok': true,
          'result': {'enabled': enabled, 'sessions': <dynamic>[]},
        };
      case 'set_internet_mode':
        enabled = params?['enabled'] == true;
        return {'ok': true, 'result': {'enabled': enabled}};
      case 'internet_send':
        if (!enabled) {
          return {'ok': false, 'error': 'internet mode is disabled'};
        }
        return {
          'ok': true,
          'result': {
            'session_id': 'wh-send1',
            'direction': 'send',
            'kind': 'file',
            'name': 'report.pdf',
            'code': '7-guitar-sunset',
            'state': 'waiting',
          },
        };
      case 'internet_receive':
        if (!enabled) {
          return {'ok': false, 'error': 'internet mode is disabled'};
        }
        return {
          'ok': true,
          'result': {
            'session_id': 'wh-recv1',
            'direction': 'receive',
            'code': params?['code'],
            'state': 'waiting',
          },
        };
      case 'internet_cancel':
        return {'ok': true, 'result': {'cancelled': true}};
      default:
        return {'ok': true};
    }
  }

  void emit(String type, Map<String, dynamic> payload) {
    _events.add({'type': type, 'payload': payload});
  }

  @override
  void dispose() => _events.close();
}

void main() {
  test('InternetRepository enforces opt-in and tracks wormhole events', () async {
    final core = _FakeInternetCore();
    final repo = InternetRepository(core);
    addTearDown(() {
      repo.dispose();
      core.dispose();
    });

    expect(repo.enabled, isFalse);
    final blocked = repo.send(paths: ['/tmp/report.pdf']);
    expect(blocked['ok'], isFalse);

    expect(repo.setEnabled(true), isTrue);
    expect(repo.enabled, isTrue);

    final sent = repo.send(paths: ['/tmp/report.pdf']);
    expect(sent['ok'], isTrue);
    expect(repo.sessions.length, 1);
    expect(repo.sessions.first.code, '7-guitar-sunset');

    core.emit('wormhole_progress', {
      'session_id': 'wh-send1',
      'direction': 'send',
      'kind': 'file',
      'name': 'report.pdf',
      'code': '7-guitar-sunset',
      'state': 'transferring',
      'bytes_done': 50,
      'total_bytes': 100,
    });
    await Future<void>.delayed(Duration.zero);
    expect(repo.sessions.first.state, 'transferring');
    expect(repo.sessions.first.progress, 0.5);

    final recv = repo.receive('9-alpha-beta');
    expect(recv['ok'], isTrue);
    core.emit('wormhole_text', {
      'session_id': 'wh-recv1',
      'code': '9-alpha-beta',
      'text': 'hello across networks',
    });
    await Future<void>.delayed(Duration.zero);
    final recvSession =
        repo.sessions.firstWhere((s) => s.sessionId == 'wh-recv1');
    expect(recvSession.state, 'done');
    expect(recvSession.text, 'hello across networks');

    repo.cancel('wh-send1');
    final cancelled =
        repo.sessions.firstWhere((s) => s.sessionId == 'wh-send1');
    expect(cancelled.state, 'cancelled');
  });
}
