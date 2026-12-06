import 'peer.dart';

/// Strategy interface for finding nearby devices.
/// Different methods (Bonjour/mDNS, Go UDP multicast, manual IP) each
/// implement this interface so the UI doesn't care where a peer came from.
abstract class DiscoveryProvider {
  /// Stream of peers found or updated by this provider.
  Stream<Peer> get onPeerFound;

  /// Stream of device IDs that disappeared or timed out.
  Stream<String> get onPeerLost;

  /// Starts looking for nearby devices.
  Future<void> start();

  /// Stops looking for nearby devices.
  Future<void> stop();

  /// Releases any resources held by this provider.
  void dispose();
}
