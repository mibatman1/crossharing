import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:crosharing/platform/share_in_service.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('ShareInService receives and consumes shared file paths', () async {
    const channel = MethodChannel('com.crosharing/share_in');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async {
      if (call.method == 'getInitialSharedFiles') {
        return ['/tmp/photo.jpg', '/tmp/doc.pdf'];
      }
      return null;
    });
    addTearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(channel, null);
    });

    final service = ShareInService();
    addTearDown(service.dispose);

    await service.checkInitial();
    expect(service.pendingPaths, ['/tmp/photo.jpg', '/tmp/doc.pdf']);

    final consumed = service.consumePending();
    expect(consumed, ['/tmp/photo.jpg', '/tmp/doc.pdf']);
    expect(service.pendingPaths, isEmpty);
  });
}
