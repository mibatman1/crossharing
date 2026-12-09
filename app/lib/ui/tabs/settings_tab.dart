import 'dart:io';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../discovery/discovery_repository.dart';
import '../../discovery/peer.dart';
import '../../internet/internet_repository.dart';
import '../../security/security_repository.dart';
import '../widgets/changelog_sheet.dart';
import '../widgets/section_header.dart';

/// Clean settings tab: device identity & fingerprint, save folder,
/// visibility preferences, and theme switcher (System / Light / Dark).
class SettingsTab extends StatelessWidget {
  const SettingsTab({
    super.key,
    required this.deviceName,
    required this.fingerprint,
    required this.saveDir,
    this.defaultSaveDir = '',
    required this.discovery,
    this.security,
    this.internet,
    this.trayActive = false,
    required this.themeMode,
    required this.onThemeModeChanged,
    this.onDeviceNameChanged,
    this.onSaveDirChanged,
    this.superSpeed = false,
    this.onSuperSpeedChanged,
  });

  final String deviceName;
  final String fingerprint;
  final String saveDir;
  final String defaultSaveDir;
  final DiscoveryRepository discovery;
  final SecurityRepository? security;
  final InternetRepository? internet;
  final bool trayActive;
  final ThemeMode themeMode;
  final ValueChanged<ThemeMode> onThemeModeChanged;
  final ValueChanged<String>? onDeviceNameChanged;
  final ValueChanged<String>? onSaveDirChanged;
  final bool superSpeed;
  final ValueChanged<bool>? onSuperSpeedChanged;

  Future<void> _editDeviceName(BuildContext context) async {
    final updated = await showDialog<String>(
      context: context,
      builder: (_) => _RenameDeviceDialog(initialName: deviceName),
    );
    if (updated != null && updated.isNotEmpty) {
      onDeviceNameChanged?.call(updated);
    }
  }

  Future<void> _pickSaveDir(BuildContext context) async {
    final picked = await FilePicker.getDirectoryPath(
      dialogTitle: 'Choose receive folder',
    );
    if (picked != null && picked.trim().isNotEmpty) {
      onSaveDirChanged?.call(picked.trim());
    }
  }

  @override
  Widget build(BuildContext context) {
    final ips = discovery.localIps.isEmpty
        ? 'No LAN IP detected'
        : discovery.localIps.join(', ');

    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        const SectionHeader(title: 'This device'),
        const SizedBox(height: 10),
        Card(
          child: Column(
            children: [
              _SettingRow(
                icon: Icons.badge_outlined,
                title: 'Device name',
                subtitle: deviceName,
                trailing: onDeviceNameChanged == null
                    ? null
                    : IconButton(
                        tooltip: 'Rename device',
                        icon: const Icon(Icons.edit_outlined, size: 18),
                        onPressed: () => _editDeviceName(context),
                      ),
              ),
              const Divider(),
              _SettingRow(
                icon: Icons.fingerprint_rounded,
                title: 'Identity fingerprint (Ed25519)',
                subtitle: fingerprint.isEmpty ? 'Generating...' : fingerprint,
                monospaceSubtitle: true,
                trailing: fingerprint.isEmpty
                    ? null
                    : IconButton(
                        tooltip: 'Copy fingerprint',
                        icon: const Icon(Icons.copy_rounded, size: 17),
                        onPressed: () {
                          Clipboard.setData(ClipboardData(text: fingerprint));
                          ScaffoldMessenger.of(context).showSnackBar(
                            const SnackBar(
                              content: Text('Fingerprint copied'),
                            ),
                          );
                        },
                      ),
              ),
              const Divider(),
              _SettingRow(
                icon: Icons.lan_outlined,
                title: 'Local network addresses',
                subtitle: ips,
                monospaceSubtitle: true,
                trailing: IconButton(
                  tooltip: 'Refresh IPs',
                  icon: const Icon(Icons.refresh_rounded, size: 17),
                  onPressed: discovery.refreshLocalIps,
                ),
              ),
              if (saveDir.isNotEmpty || onSaveDirChanged != null) ...[
                const Divider(),
                _SettingRow(
                  icon: Icons.folder_open_rounded,
                  title: 'Save folder',
                  subtitle: saveDir.isEmpty ? 'Default Downloads/CroSharing' : saveDir,
                  monospaceSubtitle: true,
                  trailing: onSaveDirChanged == null
                      ? null
                      : Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            if (defaultSaveDir.isNotEmpty &&
                                saveDir != defaultSaveDir)
                              IconButton(
                                tooltip: 'Reset to default folder',
                                icon: const Icon(Icons.restart_alt_rounded, size: 18),
                                onPressed: () =>
                                    onSaveDirChanged!(defaultSaveDir),
                              ),
                            IconButton(
                              tooltip: 'Choose receive folder',
                              icon: const Icon(Icons.drive_file_move_outlined, size: 18),
                              onPressed: () => _pickSaveDir(context),
                            ),
                          ],
                        ),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 24),
        const SectionHeader(title: 'Network & privacy'),
        const SizedBox(height: 10),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Discovery visibility',
                  style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 10),
                SizedBox(
                  width: double.infinity,
                  child: SegmentedButton<VisibilityMode>(
                    showSelectedIcon: false,
                    style: const ButtonStyle(
                      padding: WidgetStatePropertyAll(
                        EdgeInsets.symmetric(horizontal: 8),
                      ),
                    ),
                    segments: VisibilityMode.values
                        .map(
                          (m) => ButtonSegment(
                            value: m,
                            label: FittedBox(
                              fit: BoxFit.scaleDown,
                              child: Text(
                                m.label,
                                maxLines: 1,
                                softWrap: false,
                                style: const TextStyle(fontSize: 12),
                              ),
                            ),
                          ),
                        )
                        .toList(),
                    selected: {discovery.visibility},
                    onSelectionChanged: (s) {
                      if (s.isNotEmpty) discovery.setVisibility(s.first);
                    },
                  ),
                ),
              ],
            ),
          ),
        ),
        if (onSuperSpeedChanged != null) ...[
          const SizedBox(height: 12),
          Card(
            child: SwitchListTile(
              secondary: const Icon(Icons.bolt_rounded),
              title: const Text(
                'Super Speed Sharing (4× QUIC)',
                style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
              ),
              subtitle: const Text(
                'Use 4 parallel QUIC connections with 4 MiB block striping for large files (≥ 8 MiB)',
                style: TextStyle(fontSize: 12),
              ),
              value: superSpeed,
              onChanged: onSuperSpeedChanged,
            ),
          ),
        ],
        if (security != null) ...[
          const SizedBox(height: 12),
          Card(
            child: SwitchListTile(
              secondary: const Icon(Icons.fingerprint_rounded),
              title: const Text(
                'Biometric app lock',
                style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
              ),
              subtitle: Text(
                security!.supported
                    ? 'Require Face ID, Touch ID, Windows Hello, or passcode to open CroSharing'
                    : 'Not available on this device',
                style: const TextStyle(fontSize: 12),
              ),
              value: security!.enabled,
              onChanged: security!.supported
                  ? (v) async {
                      final ok = await security!.setEnabled(v);
                      if (!ok && context.mounted) {
                        ScaffoldMessenger.of(context).showSnackBar(
                          const SnackBar(
                            content: Text('Biometric authentication failed'),
                          ),
                        );
                      }
                    }
                  : null,
            ),
          ),
        ],
        if (internet != null) ...[
          const SizedBox(height: 12),
          ListenableBuilder(
            listenable: internet!,
            builder: (context, _) => Card(
              child: SwitchListTile(
                secondary: const Icon(Icons.public_rounded),
                title: const Text(
                  'Internet Mode (Magic Wormhole)',
                  style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
                ),
                subtitle: const Text(
                  'Opt-in encrypted transfers across separate networks via public Magic Wormhole relays',
                  style: TextStyle(fontSize: 12),
                ),
                value: internet!.enabled,
                onChanged: (v) => internet!.setEnabled(v),
              ),
            ),
          ),
        ],
        const SizedBox(height: 24),
        const SectionHeader(title: 'OS integrations & diagnostics'),
        const SizedBox(height: 10),
        Card(
          child: Column(
            children: [
              _SettingRow(
                icon: Icons.dock_rounded,
                title: Platform.isMacOS
                    ? 'Menu bar background mode'
                    : Platform.isWindows
                        ? 'System tray background mode'
                        : 'Share target',
                subtitle: Platform.isMacOS || Platform.isWindows || Platform.isLinux
                    ? (trayActive
                        ? 'Active — closing the window hides CroSharing to the tray'
                        : 'Inactive in this session')
                    : 'Share files into CroSharing from Photos, Files, or any app',
              ),
              const Divider(),
              _SettingRow(
                icon: Icons.wifi_find_rounded,
                title: 'Network troubleshooting',
                subtitle: Platform.isWindows
                    ? 'Make sure your Wi-Fi profile is set to Private so Windows Firewall allows UDP 47771 and TCP 47772.'
                    : Platform.isIOS
                        ? 'If nearby devices do not appear, check Settings → CroSharing → Local Network.'
                        : 'Bonjour/mDNS (_crosharing._udp) + UDP multicast active on local Wi-Fi.',
              ),
            ],
          ),
        ),
        const SizedBox(height: 24),
        const SectionHeader(title: 'Appearance'),
        const SizedBox(height: 10),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Theme',
                  style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 10),
                SizedBox(
                  width: double.infinity,
                  child: SegmentedButton<ThemeMode>(
                    showSelectedIcon: false,
                    style: const ButtonStyle(
                      padding: WidgetStatePropertyAll(
                        EdgeInsets.symmetric(horizontal: 8),
                      ),
                    ),
                    segments: const [
                      ButtonSegment(
                        value: ThemeMode.system,
                        icon: Icon(Icons.brightness_auto_rounded, size: 16),
                        label: Text(
                          'System',
                          maxLines: 1,
                          softWrap: false,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 11.5),
                        ),
                      ),
                      ButtonSegment(
                        value: ThemeMode.light,
                        icon: Icon(Icons.light_mode_outlined, size: 16),
                        label: Text(
                          'Light',
                          maxLines: 1,
                          softWrap: false,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 11.5),
                        ),
                      ),
                      ButtonSegment(
                        value: ThemeMode.dark,
                        icon: Icon(Icons.dark_mode_outlined, size: 16),
                        label: Text(
                          'Dark',
                          maxLines: 1,
                          softWrap: false,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 11.5),
                        ),
                      ),
                    ],
                    selected: {themeMode},
                    onSelectionChanged: (s) {
                      if (s.isNotEmpty) onThemeModeChanged(s.first);
                    },
                  ),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 24),
        const SectionHeader(title: 'About'),
        const SizedBox(height: 10),
        Card(
          clipBehavior: Clip.antiAlias,
          child: Column(
            children: [
              const _SettingRow(
                icon: Icons.info_outline_rounded,
                title: 'CroSharing v1.1.0-phase2',
                subtitle: 'Protocol crosharing/1  •  MIT License  •  Local-only E2EE',
              ),
              const Divider(),
              InkWell(
                onTap: () => showChangelogSheet(context),
                child: const _SettingRow(
                  icon: Icons.history_edu_rounded,
                  title: 'Changelog & release notes',
                  subtitle: 'View features and fixes by version',
                  trailing: Icon(Icons.chevron_right_rounded, size: 20),
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _SettingRow extends StatelessWidget {
  const _SettingRow({
    required this.icon,
    required this.title,
    required this.subtitle,
    this.monospaceSubtitle = false,
    this.trailing,
  });

  final IconData icon;
  final String title;
  final String subtitle;
  final bool monospaceSubtitle;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      child: Row(
        children: [
          Icon(icon, size: 20, color: scheme.onSurfaceVariant),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 2),
                SelectableText(
                  subtitle,
                  style: TextStyle(
                    fontSize: 12,
                    color: scheme.onSurfaceVariant,
                    fontFamily: monospaceSubtitle ? 'monospace' : null,
                  ),
                ),
              ],
            ),
          ),
          if (trailing != null) trailing!,
        ],
      ),
    );
  }
}

class _RenameDeviceDialog extends StatefulWidget {
  const _RenameDeviceDialog({required this.initialName});

  final String initialName;

  @override
  State<_RenameDeviceDialog> createState() => _RenameDeviceDialogState();
}

class _RenameDeviceDialogState extends State<_RenameDeviceDialog> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(text: widget.initialName);
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Rename this device'),
      content: SizedBox(
        width: 340,
        child: TextField(
          controller: _controller,
          autofocus: true,
          maxLength: 64,
          decoration: const InputDecoration(
            labelText: 'Device name',
            hintText: 'e.g. Shivam MacBook',
          ),
          onSubmitted: (v) => Navigator.of(context).pop(v.trim()),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(_controller.text.trim()),
          child: const Text('Save'),
        ),
      ],
    );
  }
}
