import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/main.dart';
import 'package:crosharing/ui/tabs/settings_tab.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) =>
      0;

  @override
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]) {
    if (method == 'get_local_ips') {
      return {
        'ok': true,
        'result': {
          'ips': ['192.168.1.50'],
        },
      };
    }
    if (method == 'get_pairing_qr') {
      return {
        'ok': true,
        'result': {
          'uri': 'crosharing://pair?ip=192.168.1.50&port=47771&fp=ABCDE-FGHIJ',
          'fingerprint': 'ABCDE-FGHIJ',
        },
      };
    }
    if (method == 'list_trusted') {
      return {
        'ok': true,
        'result': {'devices': <Map<String, dynamic>>[]},
      };
    }
    return {'ok': true};
  }

  @override
  void dispose() {
    _events.close();
  }
}

void main() {
  testWidgets('Adaptive shell renders desktop rail on wide screens and bottom bar on mobile', (
    tester,
  ) async {
    final fakeCore = _FakeCore();
    addTearDown(fakeCore.dispose);

    // 1. Desktop / wide layout (>= 720 px) -> NavigationRail sidebar.
    tester.view.physicalSize = const Size(1024, 768);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(() {
      tester.view.resetPhysicalSize();
      tester.view.resetDevicePixelRatio();
    });

    await tester.pumpWidget(CroSharingApp(coreClient: fakeCore));
    await tester.pumpAndSettle();

    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.byType(NavigationBar), findsNothing);
    expect(find.text('Local IP: 192.168.1.50'), findsOneWidget);
    expect(find.text('Nearby devices'), findsOneWidget);

    // Switch to Settings tab and verify fingerprint + theme controls appear.
    await tester.tap(find.text('Settings'));
    await tester.pumpAndSettle();
    expect(find.text('ABCDE-FGHIJ'), findsOneWidget);
    await tester.scrollUntilVisible(
      find.text('Dark'),
      200,
      scrollable: find
          .descendant(
            of: find.byType(SettingsTab),
            matching: find.byType(Scrollable),
          )
          .first,
    );
    expect(find.text('Dark'), findsOneWidget);

    // 2. Mobile / narrow layout (< 720 px) -> bottom NavigationBar.
    tester.view.physicalSize = const Size(390, 844);
    await tester.pumpAndSettle();

    expect(find.byType(NavigationBar), findsOneWidget);
    expect(find.byType(NavigationRail), findsNothing);
  });
}
