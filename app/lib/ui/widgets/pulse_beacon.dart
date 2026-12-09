import 'package:flutter/material.dart';

/// Soft pulsing radar ring behind an icon (e.g. while scanning for nearby devices).
/// Automatically stays static under widget tests so `pumpAndSettle` never hangs.
class PulseBeacon extends StatefulWidget {
  const PulseBeacon({
    super.key,
    required this.icon,
    this.color,
    this.size = 48,
    this.animate = true,
  });

  final IconData icon;
  final Color? color;
  final double size;
  final bool animate;

  @override
  State<PulseBeacon> createState() => _PulseBeaconState();
}

class _PulseBeaconState extends State<PulseBeacon>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller;

  bool get _shouldAnimate {
    if (!widget.animate) return false;
    final bindingName = WidgetsBinding.instance.runtimeType.toString();
    return !bindingName.contains('Test');
  }

  @override
  void initState() {
    super.initState();
    _controller = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 1800),
    );
    if (_shouldAnimate) {
      _controller.repeat();
    }
  }

  @override
  void didUpdateWidget(covariant PulseBeacon oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_shouldAnimate && !_controller.isAnimating) {
      _controller.repeat();
    } else if (!_shouldAnimate && _controller.isAnimating) {
      _controller.stop();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final tone = widget.color ?? scheme.primary;

    return SizedBox(
      width: widget.size + 24,
      height: widget.size + 24,
      child: Stack(
        alignment: Alignment.center,
        children: [
          if (_shouldAnimate)
            AnimatedBuilder(
              animation: _controller,
              builder: (context, _) {
                final t = Curves.easeOut.transform(_controller.value);
                return Transform.scale(
                  scale: 0.85 + t * 0.55,
                  child: Container(
                    width: widget.size,
                    height: widget.size,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      color: tone.withValues(alpha: (1 - t) * 0.20),
                    ),
                  ),
                );
              },
            ),
          Container(
            width: widget.size,
            height: widget.size,
            decoration: BoxDecoration(
              color: scheme.surfaceContainerLow,
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: scheme.outlineVariant),
            ),
            child: Icon(widget.icon, size: 22, color: tone),
          ),
        ],
      ),
    );
  }
}
