/// Controls who can see this device on the local network.
enum VisibilityMode {
  everyone('everyone', 'Everyone nearby'),
  trusted('trusted', 'Only trusted'),
  hidden('hidden', 'Hidden');

  const VisibilityMode(this.wireValue, this.label);

  /// String sent to the Go core.
  final String wireValue;

  /// Short human-friendly label shown in the UI.
  final String label;
}

/// Immutable representation of another CroSharing device on the network.
class Peer {
  const Peer({
    required this.deviceId,
    required this.name,
    required this.type,
    required this.ip,
    required this.port,
    required this.source,
    this.isTrusted = false,
  });

  final String deviceId;
  final String name;
  final String type; // e.g. "laptop", "phone", "tablet", "desktop"
  final String ip;
  final int port;
  final String source; // "mdns", "multicast", "manual"
  final bool isTrusted;

  /// Builds a Peer from a JSON map sent by the Go core or Bonjour.
  factory Peer.fromJson(Map<String, dynamic> json) {
    return Peer(
      deviceId: (json['device_id'] ?? '') as String,
      name: (json['name'] ?? 'Unknown Device') as String,
      type: (json['type'] ?? 'unknown') as String,
      ip: (json['ip'] ?? '') as String,
      port: (json['port'] as num?)?.toInt() ?? 47771,
      source: (json['source'] ?? 'unknown') as String,
      isTrusted: (json['is_trusted'] as bool?) ?? false,
    );
  }
}
