import 'package:flutter/foundation.dart';
import 'package:local_auth/local_auth.dart';

import '../core_bridge/core_client.dart';

/// Abstraction over OS biometric / passcode prompts (Dependency Inversion),
/// so unit tests can mock Face ID / Touch ID / Windows Hello without hardware.
abstract class BiometricAuthenticator {
  Future<bool> isSupported();
  Future<bool> authenticate(String reason);
}

/// Real implementation backed by the `local_auth` plugin.
class LocalAuthBiometricAuthenticator implements BiometricAuthenticator {
  LocalAuthBiometricAuthenticator() : _auth = LocalAuthentication();

  final LocalAuthentication _auth;

  @override
  Future<bool> isSupported() async {
    try {
      return await _auth
          .isDeviceSupported()
          .timeout(const Duration(milliseconds: 500), onTimeout: () => false);
    } catch (_) {
      return false;
    }
  }

  @override
  Future<bool> authenticate(String reason) async {
    try {
      return await _auth.authenticate(localizedReason: reason);
    } catch (_) {
      return false;
    }
  }
}

/// Manages the optional biometric app lock and persists it in SQLite settings.
class SecurityRepository extends ChangeNotifier {
  SecurityRepository(
    this._core, {
    BiometricAuthenticator? authenticator,
  }) : _auth = authenticator ?? LocalAuthBiometricAuthenticator();

  static const _settingKey = 'biometric_lock';

  final CoreClient _core;
  final BiometricAuthenticator _auth;

  bool _enabled = false;
  bool _locked = false;
  bool _supported = false;

  bool get enabled => _enabled;
  bool get locked => _locked;
  bool get supported => _supported;

  /// Loads saved lock state from SQLite and checks device biometric support.
  Future<void> load() async {
    _supported = await _auth.isSupported();
    final resp = _core.call('get_setting', {'key': _settingKey});
    if (resp['ok'] == true && resp['result'] is Map) {
      final val = (resp['result'] as Map)['value'];
      _enabled = val == 'true';
      _locked = _enabled;
    }
    notifyListeners();
  }

  /// Toggles biometric lock after verifying the user's identity.
  Future<bool> setEnabled(bool enable) async {
    final ok = await _auth.authenticate(
      enable
          ? 'Verify your identity to lock CroSharing'
          : 'Verify your identity to disable app lock',
    );
    if (!ok) return false;

    _core.call('set_setting', {
      'key': _settingKey,
      'value': enable ? 'true' : 'false',
    });
    _enabled = enable;
    _locked = false;
    notifyListeners();
    return true;
  }

  /// Prompts the user to unlock the app when locked.
  Future<bool> unlock() async {
    if (!_locked) return true;
    final ok = await _auth.authenticate('Unlock CroSharing');
    if (ok) {
      _locked = false;
      notifyListeners();
    }
    return ok;
  }

  /// Re-locks the app when it returns from background (if enabled).
  void lockIfEnabled() {
    if (_enabled && !_locked) {
      _locked = true;
      notifyListeners();
    }
  }
}
