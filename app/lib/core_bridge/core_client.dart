/// Abstract interface for talking to the CroSharing core (Dependency Inversion).
/// Keeping this separate from the FFI class lets UI and discovery code
/// run with a fake core in unit tests.
abstract class CoreClient {
  /// Stream of asynchronous JSON events sent from the core.
  Stream<Map<String, dynamic>> get events;

  /// Starts or restarts the core. Returns 0 when everything is OK.
  int init({String dataDir = '', String saveDir = '', String deviceName = ''});

  /// Sends a command to the core and waits for its immediate JSON reply.
  Map<String, dynamic> call(String method, [Map<String, dynamic>? params]);

  /// Cleans up resources when the app closes.
  void dispose();
}
