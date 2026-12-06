import 'dart:async';

import 'package:flutter/material.dart';

import 'core_bridge/crosharing_bridge.dart';

void main() {
  runApp(const CroSharingApp());
}

class CroSharingApp extends StatelessWidget {
  const CroSharingApp({super.key, this.bridge});

  final CroSharingBridge? bridge;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'CroSharing',
      theme: ThemeData(
        colorScheme: ColorScheme.fromSeed(seedColor: Colors.indigo),
        useMaterial3: true,
      ),
      darkTheme: ThemeData(
        colorScheme: ColorScheme.fromSeed(
          seedColor: Colors.indigo,
          brightness: Brightness.dark,
        ),
        useMaterial3: true,
      ),
      home: BridgeCheckScreen(bridge: bridge),
    );
  }
}

class BridgeCheckScreen extends StatefulWidget {
  const BridgeCheckScreen({super.key, this.bridge});

  final CroSharingBridge? bridge;

  @override
  State<BridgeCheckScreen> createState() => _BridgeCheckScreenState();
}

class _BridgeCheckScreenState extends State<BridgeCheckScreen> {
  CroSharingBridge? _bridge;
  StreamSubscription<Map<String, dynamic>>? _sub;
  String _status = 'Initializing core...';
  String _versionInfo = '';
  final List<String> _events = [];

  @override
  void initState() {
    super.initState();
    _initCore();
  }

  void _initCore() {
    try {
      final b = widget.bridge ?? CroSharingBridge();
      _bridge = b;
      _sub = b.events.listen((event) {
        if (!mounted) return;
        setState(() {
          _events.insert(0, event.toString());
        });
      });

      final rc = b.init(deviceName: 'CroSharing F0');
      final ver = b.call('version');
      final ping = b.call('ping');

      setState(() {
        _status = rc == 0 ? 'Core connected (rc=0)' : 'Init failed (rc=$rc)';
        _versionInfo = 'version: $ver\nping: $ping';
      });
    } catch (e) {
      setState(() {
        _status = 'Core not loaded: $e';
      });
    }
  }

  @override
  void dispose() {
    _sub?.cancel();
    if (widget.bridge == null) {
      _bridge?.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('CroSharing — F0 Bridge Check')),
      body: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(_status, style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 8),
            if (_versionInfo.isNotEmpty)
              SelectableText(
                _versionInfo,
                style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
              ),
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _bridge == null
                  ? null
                  : () {
                      _bridge!.call('emit_test_event', {
                        'ts': DateTime.now().toIso8601String(),
                      });
                    },
              child: const Text('Emit test event from Go'),
            ),
            const SizedBox(height: 16),
            Text('Events from Go:', style: Theme.of(context).textTheme.titleSmall),
            const SizedBox(height: 8),
            Expanded(
              child: ListView.builder(
                itemCount: _events.length,
                itemBuilder: (context, index) => Text(
                  _events[index],
                  style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
