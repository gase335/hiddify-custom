import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_hooks/flutter_hooks.dart';
import 'package:gap/gap.dart';
import 'package:hiddify/core/localization/translations.dart';
import 'package:hiddify/core/notification/in_app_notification_controller.dart';
import 'package:hiddify/core/router/dialog/dialog_notifier.dart';
import 'package:hiddify/core/utils/proxy_secret.dart';
import 'package:hiddify/features/common/qr_code_dialog.dart';
import 'package:hiddify/features/settings/data/config_option_repository.dart';
import 'package:hiddify/features/settings/widget/preference_tile.dart';
import 'package:hiddify/hiddifycore/hiddify_core_service_provider.dart';
import 'package:hiddify/utils/utils.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

typedef _LanCandidate = ({String ip, String label});

Future<List<_LanCandidate>> _discoverLanIps(WidgetRef ref) async {
  final results = <_LanCandidate>[];
  final seen = <String>{};

  try {
    final coreRes = await ref.read(hiddifyCoreServiceProvider).getLANIP().run();
    coreRes.match((_) {}, (r) {
      final ip = r.ip.trim();
      final parsed = InternetAddress.tryParse(ip);
      if (parsed != null && !parsed.isLoopback && seen.add(ip)) {
        results.add((ip: ip, label: 'LAN'));
      }
    });
  } catch (_) {}

  try {
    final interfaces = await NetworkInterface.list(
      includeLoopback: false,
      includeLinkLocal: false,
      type: InternetAddressType.IPv4,
    );
    for (final iface in interfaces) {
      final lower = iface.name.toLowerCase();
      if (lower.contains('tun') ||
          lower.contains('tap') ||
          lower.contains('wintun') ||
          lower.contains('utun') ||
          lower.contains('vethernet') ||
          lower.contains('wsl')) {
        continue;
      }
      for (final addr in iface.addresses) {
        if (!addr.isLoopback && !addr.isLinkLocal && seen.add(addr.address)) {
          results.add((ip: addr.address, label: iface.name));
        }
      }
    }
  } catch (_) {}

  return results;
}

class SocksServerSection extends HookConsumerWidget {
  const SocksServerSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = ref.watch(translationsProvider).requireValue;
    final text = t.pages.settings.inbound.socksServer;
    final theme = Theme.of(context);

    final enabled = ref.watch(ConfigOptions.socksServerEnabled);
    final listenIp = ref.watch(ConfigOptions.socksServerListen);
    final allowLan = ref.watch(ConfigOptions.socksServerAllowLan);
    final port = ref.watch(ConfigOptions.socksServerPort);
    final username = ref.watch(ConfigOptions.socksServerUsername);
    final password = ref.watch(ConfigOptions.socksServerPassword);
    final mixedPort = ref.watch(ConfigOptions.mixedPort);
    final lanPort = ref.watch(ConfigOptions.lanSharingPort);

    final passwordRevealed = useState(false);
    final lanFuture = useMemoized(() => _discoverLanIps(ref), const []);
    final lanSnapshot = useFuture(lanFuture);
    final lanIps = lanSnapshot.data ?? const <_LanCandidate>[];
    final primaryLanIp = lanIps.isNotEmpty ? lanIps.first.ip : null;

    final effectiveBindIp = (allowLan && (listenIp.isEmpty || listenIp == '127.0.0.1' || listenIp == '::1'))
        ? '0.0.0.0'
        : (listenIp.isEmpty ? '127.0.0.1' : listenIp);
    final connectHost = effectiveBindIp == '0.0.0.0' ? (primaryLanIp ?? '127.0.0.1') : effectiveBindIp;
    final hasAuth = username.trim().isNotEmpty || password.trim().isNotEmpty;
    final userInfo = hasAuth
        ? '${Uri.encodeComponent(username.trim())}:${Uri.encodeComponent(password.trim())}@'
        : '';
    final socksUri = 'socks5://$userInfo$connectHost:$port';

    bool validateSocksPort(String input) {
      if (!isPort(input)) return false;
      final parsed = int.tryParse(input);
      return parsed != null && parsed != mixedPort && parsed != lanPort;
    }

    Future<void> pickListenIp() async {
      final freshLanIps = await _discoverLanIps(ref);
      if (!context.mounted) return;
      final customController = TextEditingController(text: listenIp.isEmpty ? '127.0.0.1' : listenIp);
      String? errorText;

      final selected = await showDialog<String>(
        context: context,
        builder: (dialogContext) => StatefulBuilder(
          builder: (context, setState) {
            void submitCustom() {
              final raw = customController.text.trim();
              if (InternetAddress.tryParse(raw) == null) {
                setState(() => errorText = text.invalidIp);
                return;
              }
              Navigator.of(dialogContext).pop(raw);
            }

            return AlertDialog(
              title: Text(text.listenIpTitle),
              content: SizedBox(
                width: 400,
                child: SingleChildScrollView(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _IpChoiceTile(
                        ip: '127.0.0.1',
                        subtitle: text.localhostLabel,
                        selected: listenIp == '127.0.0.1' && !allowLan,
                        icon: Icons.computer_rounded,
                        onTap: () => Navigator.of(dialogContext).pop('127.0.0.1'),
                      ),
                      _IpChoiceTile(
                        ip: '0.0.0.0',
                        subtitle: text.allLanLabel,
                        selected: effectiveBindIp == '0.0.0.0',
                        icon: Icons.lan_rounded,
                        onTap: () => Navigator.of(dialogContext).pop('0.0.0.0'),
                      ),
                      for (final item in freshLanIps)
                        _IpChoiceTile(
                          ip: item.ip,
                          subtitle: '${text.lanIpLabel} (${item.label})',
                          selected: listenIp == item.ip,
                          icon: Icons.wifi_rounded,
                          onTap: () => Navigator.of(dialogContext).pop(item.ip),
                        ),
                      const Divider(height: 20),
                      TextField(
                        controller: customController,
                        textDirection: TextDirection.ltr,
                        decoration: InputDecoration(
                          labelText: text.customIpLabel,
                          hintText: text.customIpHint,
                          errorText: errorText,
                          border: const OutlineInputBorder(),
                        ),
                        onSubmitted: (_) => submitCustom(),
                      ),
                    ],
                  ),
                ),
              ),
              actions: [
                TextButton(
                  onPressed: () => Navigator.of(dialogContext).pop(),
                  child: Text(MaterialLocalizations.of(context).cancelButtonLabel),
                ),
                FilledButton(
                  onPressed: submitCustom,
                  child: Text(MaterialLocalizations.of(context).saveButtonLabel),
                ),
              ],
            );
          },
        ),
      );

      customController.dispose();
      if (selected == null) return;
      await ref.read(ConfigOptions.socksServerListen.notifier).update(selected);
      if (selected == '127.0.0.1' || selected == '::1') {
        await ref.read(ConfigOptions.socksServerAllowLan.notifier).update(false);
      } else {
        await ref.read(ConfigOptions.socksServerAllowLan.notifier).update(true);
      }
    }

    Future<void> editUsername() async {
      final dialogs = ref.read(dialogNotifierProvider.notifier);
      final typed = await dialogs.showSettingInput<String>(
        title: text.username,
        initialValue: username,
        mapTo: (v) => v.trim(),
        validator: (_) => true,
        onReset: () {
          ref.read(ConfigOptions.socksServerUsername.notifier).update('');
        },
      );
      if (typed == null || typed == username) return;
      await ref.read(ConfigOptions.socksServerUsername.notifier).update(typed);
    }

    Future<void> editPassword() async {
      final dialogs = ref.read(dialogNotifierProvider.notifier);
      var generate = false;
      final typed = await dialogs.showSettingInput<String>(
        title: text.password,
        initialValue: password,
        mapTo: (v) => v.trim(),
        validator: (_) => true,
        optionalAction: (t.pages.settings.inbound.generateSecret, () => generate = true),
        onReset: () {
          ref.read(ConfigOptions.socksServerPassword.notifier).update('');
        },
      );
      final next = generate ? generateProxySecret() : typed;
      if (next == null || next == password) return;
      await ref.read(ConfigOptions.socksServerPassword.notifier).update(next);
    }

    Future<void> toggleAllowLan(bool value) async {
      await ref.read(ConfigOptions.socksServerAllowLan.notifier).update(value);
      if (value && (listenIp.isEmpty || listenIp == '127.0.0.1' || listenIp == '::1')) {
        await ref.read(ConfigOptions.socksServerListen.notifier).update('0.0.0.0');
      } else if (!value && listenIp == '0.0.0.0') {
        await ref.read(ConfigOptions.socksServerListen.notifier).update('127.0.0.1');
      }
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsetsDirectional.fromSTEB(16, 20, 16, 4),
          child: Text(
            text.group,
            style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
          ),
        ),
        SwitchListTile.adaptive(
          title: Text(text.enable),
          subtitle: Text(text.enableHint),
          secondary: const Icon(Icons.dns_rounded),
          value: enabled,
          onChanged: ref.read(ConfigOptions.socksServerEnabled.notifier).update,
        ),
        if (enabled) ...[
          ListTile(
            leading: const Icon(Icons.settings_ethernet_rounded),
            title: Text(text.listenIp),
            subtitle: Text(
              effectiveBindIp == '0.0.0.0'
                  ? '0.0.0.0 · ${text.allLanLabel}${primaryLanIp != null ? ' ($primaryLanIp)' : ''}'
                  : effectiveBindIp == '127.0.0.1'
                  ? '127.0.0.1 · ${text.localhostLabel}'
                  : effectiveBindIp,
            ),
            trailing: const Icon(Icons.edit_outlined),
            onTap: pickListenIp,
          ),
          SwitchListTile.adaptive(
            title: Text(text.allowLan),
            subtitle: Text(
              primaryLanIp != null ? '${text.allowLanHint} ($primaryLanIp:$port)' : text.allowLanHint,
            ),
            secondary: const Icon(Icons.devices_rounded),
            value: allowLan || (effectiveBindIp != '127.0.0.1' && effectiveBindIp != '::1'),
            onChanged: toggleAllowLan,
          ),
          ValuePreferenceWidget(
            value: port,
            preferences: ref.watch(ConfigOptions.socksServerPort.notifier),
            title: text.port,
            icon: Icons.numbers_rounded,
            inputToValue: int.tryParse,
            digitsOnly: true,
            validateInput: validateSocksPort,
          ),
          ListTile(
            leading: const Icon(Icons.person_outline_rounded),
            title: Text(text.username),
            subtitle: Text(username.isEmpty ? text.noAuth : username),
            trailing: username.isEmpty
                ? null
                : IconButton(
                    icon: const Icon(Icons.clear_rounded, size: 18),
                    tooltip: text.clearAuth,
                    onPressed: () => ref.read(ConfigOptions.socksServerUsername.notifier).update(''),
                  ),
            onTap: editUsername,
          ),
          ListTile(
            leading: Icon(password.isEmpty ? Icons.lock_open_rounded : Icons.key_rounded),
            title: Text(text.password),
            subtitle: password.isEmpty
                ? Text(text.noAuth)
                : passwordRevealed.value
                ? ProxySecretText(password, style: theme.textTheme.bodyMedium)
                : const Text('••••••••'),
            trailing: password.isEmpty
                ? null
                : Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      IconButton(
                        tooltip: passwordRevealed.value ? t.dialogs.qrCode.hidePassword : t.dialogs.qrCode.showPassword,
                        icon: Icon(
                          passwordRevealed.value ? Icons.visibility_off_outlined : Icons.visibility_outlined,
                          size: 20,
                        ),
                        onPressed: () => passwordRevealed.value = !passwordRevealed.value,
                      ),
                      IconButton(
                        icon: const Icon(Icons.clear_rounded, size: 18),
                        tooltip: text.clearAuth,
                        onPressed: () => ref.read(ConfigOptions.socksServerPassword.notifier).update(''),
                      ),
                    ],
                  ),
            onTap: editPassword,
          ),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
            child: Card.filled(
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Icon(Icons.link_rounded, size: 18, color: theme.colorScheme.primary),
                        const Gap(8),
                        Expanded(
                          child: Text(
                            text.addressCard,
                            style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
                          ),
                        ),
                        TextButton.icon(
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: socksUri));
                            ref.read(inAppNotificationControllerProvider).showSuccessToast(text.copied);
                          },
                          icon: const Icon(Icons.copy_rounded, size: 16),
                          label: Text(text.copied == 'Скопировано' ? 'Копировать' : 'Copy'),
                        ),
                      ],
                    ),
                    const Gap(4),
                    SelectableText(
                      socksUri,
                      textDirection: TextDirection.ltr,
                      style: theme.textTheme.bodyMedium?.copyWith(fontFamily: 'monospace'),
                    ),
                    if (effectiveBindIp == '0.0.0.0' && primaryLanIp != null) ...[
                      const Gap(4),
                      Text(
                        '${text.lanConnectHint}: $primaryLanIp:$port',
                        style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ],
      ],
    );
  }
}

class _IpChoiceTile extends StatelessWidget {
  const _IpChoiceTile({
    required this.ip,
    required this.subtitle,
    required this.selected,
    required this.icon,
    required this.onTap,
  });

  final String ip;
  final String subtitle;
  final bool selected;
  final IconData icon;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return ListTile(
      dense: true,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
      selected: selected,
      selectedTileColor: theme.colorScheme.primaryContainer.withValues(alpha: 0.45),
      leading: Icon(icon),
      title: Text(ip, textDirection: TextDirection.ltr),
      subtitle: Text(subtitle),
      trailing: selected ? Icon(Icons.check_rounded, color: theme.colorScheme.primary) : null,
      onTap: onTap,
    );
  }
}
