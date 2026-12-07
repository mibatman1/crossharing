import 'dart:async';
import 'dart:ffi';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/crosharing_bridge.dart';

void main() {
  test('Dart FFI <-> Go core roundtrip and async event callback', () async {
    if (!Platform.isMacOS) return;

    final dylibPath = '../core/build/libcrosharing.dylib';
    if (!File(dylibPath).existsSync()) {
      fail('Missing $dylibPath — run `cd core && go build -buildmode=c-shared -o build/libcrosharing.dylib ./cmd/libcrosharing`');
    }

    final bridge = CroSharingBridge(library: DynamicLibrary.open(dylibPath));
    addTearDown(bridge.dispose);

    final events = <Map<String, dynamic>>[];
    final gotTestEvent = Completer<void>();
    final sub = bridge.events.listen((ev) {
      events.add(ev);
      if (ev['type'] == 'test_event' && !gotTestEvent.isCompleted) {
        gotTestEvent.complete();
      }
    });
    addTearDown(sub.cancel);

    expect(bridge.init(deviceName: 'FFI Test Mac'), 0);

    final ver = bridge.call('version');
    expect(ver['ok'], isTrue);
    expect(ver['result']['version'], '0.8.0-f7');

    final ips = bridge.call('get_local_ips');
    expect(ips['ok'], isTrue);
    expect(ips['result']['ips'], isA<List>());

    final ping = bridge.call('ping');
    expect(ping['ok'], isTrue);
    expect(ping['result']['pong'], isTrue);
    expect(ping['result']['device_name'], 'FFI Test Mac');

    final emit = bridge.call('emit_test_event', {'hello': 'dart'});
    expect(emit['ok'], isTrue);

    await gotTestEvent.future.timeout(const Duration(seconds: 2));
    expect(events.any((e) => e['type'] == 'core_ready'), isTrue);
    expect(
      events.any(
        (e) =>
            e['type'] == 'test_event' &&
            (e['payload'] as Map)['hello'] == 'dart',
      ),
      isTrue,
    );
  });
}
