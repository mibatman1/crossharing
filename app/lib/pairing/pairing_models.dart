/// Represents a device that has been paired and has its key fingerprint pinned.
class TrustedDevice {
  const TrustedDevice({
    required this.deviceId,
    required this.name,
    required this.type,
    required this.fingerprint,
    required this.isMine,
    this.lastIp = '',
  });

  final String deviceId;
  final String name;
  final String type;
  final String fingerprint;
  final bool isMine;
  final String lastIp;

  factory TrustedDevice.fromJson(Map<String, dynamic> json) {
    return TrustedDevice(
      deviceId: (json['device_id'] ?? '') as String,
      name: (json['name'] ?? 'Device') as String,
      type: (json['type'] ?? 'unknown') as String,
      fingerprint: (json['fingerprint'] ?? '') as String,
      isMine: (json['is_mine'] as bool?) ?? false,
      lastIp: (json['last_ip'] ?? '') as String,
    );
  }
}
