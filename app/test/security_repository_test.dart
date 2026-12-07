import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/security/security_repository.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();
  final Map<String, String> settings = {};

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    if (method == 'set_setting') {
      settings[params!['key'] as String] = params['value'] as String;
      return {'ok': true};
    }
    if (method == 'get_setting') {
      return {
        'ok': true,
        'result': {'value': settings[params!['key']] ?? ''},
      };
    }
    return {'ok': true};
  }

  @override
  void dispose() => _events.close();
}

class _FakeAuth implements BiometricAuthenticator {
  bool nextResult = true;

  @override
  Future<bool> isSupported() async => true;

  @override
  Future<bool> authenticate(String reason) async => nextResult;
}

void main() {
  test('SecurityRepository enables, locks, and unlocks with biometrics', () async {
    final core = _FakeCore();
    final auth = _FakeAuth();
    final repo = SecurityRepository(core, authenticator: auth);
    addTearDown(core.dispose);

    await repo.load();
    expect(repo.supported, isTrue);
    expect(repo.enabled, isFalse);

    // Failed auth does not enable lock.
    auth.nextResult = false;
    expect(await repo.setEnabled(true), isFalse);
    expect(repo.enabled, isFalse);

    // Successful auth enables and persists lock.
    auth.nextResult = true;
    expect(await repo.setEnabled(true), isTrue);
    expect(repo.enabled, isTrue);
    expect(core.settings['biometric_lock'], 'true');

    // Simulates app relaunch -> starts locked.
    final repo2 = SecurityRepository(core, authenticator: auth);
    await repo2.load();
    expect(repo2.enabled, isTrue);
    expect(repo2.locked, isTrue);

    expect(await repo2.unlock(), isTrue);
    expect(repo2.locked, isFalse);
  });
}
