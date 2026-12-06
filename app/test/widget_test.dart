import 'package:flutter_test/flutter_test.dart';

import 'package:crosharing/main.dart';

void main() {
  testWidgets('F0 bridge check screen renders', (WidgetTester tester) async {
    await tester.pumpWidget(const CroSharingApp());
    expect(find.text('CroSharing — F0 Bridge Check'), findsOneWidget);
  });
}
