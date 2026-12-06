import 'dart:async';
import 'dart:convert';
import 'dart:ffi';
import 'dart:io';

typedef _CsInitNative = Int32 Function(Pointer<Uint8> configJson);
typedef _CsInitDart = int Function(Pointer<Uint8> configJson);

typedef _CsEventCbNative = Void Function(Pointer<Uint8> eventJson);
typedef _CsSetEventCbNative =
    Void Function(Pointer<NativeFunction<_CsEventCbNative>> cb);
typedef _CsSetEventCbDart =
    void Function(Pointer<NativeFunction<_CsEventCbNative>> cb);

typedef _CsCallNative = Pointer<Uint8> Function(Pointer<Uint8> requestJson);
typedef _CsCallDart = Pointer<Uint8> Function(Pointer<Uint8> requestJson);

typedef _CsFreeNative = Void Function(Pointer<Uint8> ptr);
typedef _CsFreeDart = void Function(Pointer<Uint8> ptr);

typedef _CsShutdownNative = Void Function();
typedef _CsShutdownDart = void Function();

typedef _MallocNative = Pointer<Uint8> Function(Size size);
typedef _MallocDart = Pointer<Uint8> Function(int size);
typedef _FreeNative = Void Function(Pointer<Uint8> ptr);
typedef _FreeDart = void Function(Pointer<Uint8> ptr);

/// Bridge to the native CroSharing core (Go today, Rust later) via crosharing.h.
class CroSharingBridge {
  CroSharingBridge({DynamicLibrary? library})
    : _lib = library ?? _openDefaultLibrary() {
    _csInit = _lib.lookupFunction<_CsInitNative, _CsInitDart>('cs_init');
    _csSetEventCb = _lib
        .lookupFunction<_CsSetEventCbNative, _CsSetEventCbDart>(
          'cs_set_event_callback',
        );
    _csCall = _lib.lookupFunction<_CsCallNative, _CsCallDart>('cs_call');
    _csFree = _lib.lookupFunction<_CsFreeNative, _CsFreeDart>('cs_free');
    _csShutdown = _lib.lookupFunction<_CsShutdownNative, _CsShutdownDart>(
      'cs_shutdown',
    );

    final libc = Platform.isWindows
        ? DynamicLibrary.open('msvcrt.dll')
        : DynamicLibrary.process();
    _malloc = libc.lookupFunction<_MallocNative, _MallocDart>('malloc');
    _free = libc.lookupFunction<_FreeNative, _FreeDart>('free');

    _nativeCallable = NativeCallable<_CsEventCbNative>.listener(
      _onNativeEvent,
    );
    _csSetEventCb(_nativeCallable!.nativeFunction);
  }

  final DynamicLibrary _lib;
  late final _CsInitDart _csInit;
  late final _CsSetEventCbDart _csSetEventCb;
  late final _CsCallDart _csCall;
  late final _CsFreeDart _csFree;
  late final _CsShutdownDart _csShutdown;
  late final _MallocDart _malloc;
  late final _FreeDart _free;

  NativeCallable<_CsEventCbNative>? _nativeCallable;
  final StreamController<Map<String, dynamic>> _events =
      StreamController<Map<String, dynamic>>.broadcast();

  Stream<Map<String, dynamic>> get events => _events.stream;

  Pointer<Uint8> _toCString(String s) {
    final bytes = utf8.encode(s);
    final ptr = _malloc(bytes.length + 1);
    final view = ptr.asTypedList(bytes.length + 1);
    view.setAll(0, bytes);
    view[bytes.length] = 0;
    return ptr;
  }

  String _fromCString(Pointer<Uint8> ptr) {
    var len = 0;
    while (ptr[len] != 0) {
      len++;
    }
    return utf8.decode(ptr.asTypedList(len));
  }

  void _onNativeEvent(Pointer<Uint8> ptr) {
    if (ptr == nullptr) return;
    try {
      final raw = _fromCString(ptr);
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) {
        _events.add(decoded);
      }
    } finally {
      _csFree(ptr);
    }
  }

  /// Initializes (or re-initializes) the core idempotently.
  int init({String dataDir = '', String deviceName = ''}) {
    final payload = jsonEncode({
      'data_dir': dataDir,
      'device_name': deviceName,
    });
    final ptr = _toCString(payload);
    try {
      return _csInit(ptr);
    } finally {
      _free(ptr);
    }
  }

  /// Calls a synchronous method on the core and returns the decoded JSON response.
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    final payload = jsonEncode({
      'method': method,
      if (params != null) 'params': params,
    });
    final reqPtr = _toCString(payload);
    Pointer<Uint8> respPtr = nullptr;
    try {
      respPtr = _csCall(reqPtr);
      if (respPtr == nullptr) {
        return {'ok': false, 'error': 'null response from core'};
      }
      final decoded = jsonDecode(_fromCString(respPtr));
      if (decoded is Map<String, dynamic>) {
        return decoded;
      }
      return {'ok': false, 'error': 'unexpected response shape'};
    } finally {
      _free(reqPtr);
      if (respPtr != nullptr) {
        _csFree(respPtr);
      }
    }
  }

  void dispose() {
    _csSetEventCb(nullptr);
    _nativeCallable?.close();
    _nativeCallable = null;
    _csShutdown();
    _events.close();
  }

  static DynamicLibrary _openDefaultLibrary() {
    if (Platform.isIOS) {
      return DynamicLibrary.process();
    }
    if (Platform.isMacOS) {
      for (final candidate in [
        'libcrosharing.dylib',
        '../core/build/libcrosharing.dylib',
        'core/build/libcrosharing.dylib',
      ]) {
        try {
          return DynamicLibrary.open(candidate);
        } catch (_) {}
      }
      return DynamicLibrary.process();
    }
    if (Platform.isWindows) {
      return DynamicLibrary.open('crosharing.dll');
    }
    return DynamicLibrary.open('libcrosharing.so');
  }
}
