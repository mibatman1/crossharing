import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/core_bridge/core_client.dart';
import 'package:crosharing/main.dart';

class _FakeCore implements CoreClient {
  final _events = StreamController<Map<String, dynamic>>.broadcast();

  @override
  Stream<Map<String, dynamic>> get events => _events.stream;

  @override
  int init({String dataDir = '', String saveDir = '', String deviceName = ''}) => 0;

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
    return {'ok': true};
  }

  @override
  void dispose() {
    _events.close();
  }
}

void main() {
  testWidgets('Home screen renders local IP and discovered peers', (tester) async {
    final fakeCore = _FakeCore();
    addTearDown(fakeCore.dispose);

    await tester.pumpWidget(CroSharingApp(coreClient: fakeCore));
    await tester.pump();

    expect(find.text('CroSharing'), findsOneWidget);
    expect(find.text('Local IP: 192.168.1.50'), findsOneWidget);
    expect(find.text('Nearby devices (0)'), findsOneWidget);
  });
}
