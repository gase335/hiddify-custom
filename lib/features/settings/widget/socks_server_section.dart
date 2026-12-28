import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_hooks/flutter_hooks.dart';
import 'package:gap/gap.dart';
import 'package:hiddify/core/localization/translations.dart';
import 'package:hiddify/core/notification/in_app_notification_controller.dart';
import 'package:hiddify/core/utils/preferences_utils.dart';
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

class SocksServerSection extends ConsumerWidget {
  const SocksServerSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = ref.watch(translationsProvider).requireValue;
    final s = t.pages.settings.inbound.socksServer;
    final otherPort = ref.watch(ConfigOptions.httpServerPort);
    return _CustomProxyServerSection(
      scheme: 'socks5',
      icon: Icons.dns_rounded,
      enabledPref: ConfigOptions.socksServerEnabled,
      listenPref: ConfigOptions.socksServerListen,
      allowLanPref: ConfigOptions.socksServerAllowLan,
      portPref: ConfigOptions.socksServerPort,
      usernamePref: ConfigOptions.socksServerUsername,
      passwordPref: ConfigOptions.socksServerPassword,
      reservedPort: otherPort,
      strings: _ProxyServerStrings(
        group: s.group,
        enable: s.enable,
        enableHint: s.enableHint,
        listenIp: s.listenIp,
        listenIpTitle: s.listenIpTitle,
        localhostLabel: s.localhostLabel,
        allLanLabel: s.allLanLabel,
        lanIpLabel: s.lanIpLabel,
        customIpLabel: s.customIpLabel,
        customIpHint: s.customIpHint,
        invalidIp: s.invalidIp,
        allowLan: s.allowLan,
        allowLanHint: s.allowLanHint,
        port: s.port,
        username: s.username,
        password: s.password,
        noAuth: s.noAuth,
        clearAuth: s.clearAuth,
        addressCard: s.addressCard,
        lanConnectHint: s.lanConnectHint,
        copied: s.copied,
      ),
    );
  }
}

class HttpServerSection extends ConsumerWidget {
  const HttpServerSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = ref.watch(translationsProvider).requireValue;
    final h = t.pages.settings.inbound.httpServer;
    final s = t.pages.settings.inbound.socksServer;
    final otherPort = ref.watch(ConfigOptions.socksServerPort);
    return _CustomProxyServerSection(
      scheme: 'http',
      icon: Icons.http_rounded,
      enabledPref: ConfigOptions.httpServerEnabled,
      listenPref: ConfigOptions.httpServerListen,
      allowLanPref: ConfigOptions.httpServerAllowLan,
      portPref: ConfigOptions.httpServerPort,
      usernamePref: ConfigOptions.httpServerUsername,
      passwordPref: ConfigOptions.httpServerPassword,
      reservedPort: otherPort,
      strings: _ProxyServerStrings(
        group: h.group,
        enable: h.enable,
        enableHint: h.enableHint,
        listenIp: s.listenIp,
        listenIpTitle: h.listenIpTitle,
        localhostLabel: s.localhostLabel,
        allLanLabel: s.allLanLabel,
        lanIpLabel: s.lanIpLabel,
        customIpLabel: s.customIpLabel,
        customIpHint: s.customIpHint,
        invalidIp: s.invalidIp,
        allowLan: s.allowLan,
        allowLanHint: s.allowLanHint,
        port: h.port,
        username: s.username,
        password: s.password,
        noAuth: s.noAuth,
        clearAuth: s.clearAuth,
        addressCard: h.addressCard,
        lanConnectHint: s.lanConnectHint,
        copied: s.copied,
      ),
    );
  }
}

class _ProxyServerStrings {
  const _ProxyServerStrings({
    required this.group,
    required this.enable,
    required this.enableHint,
    required this.listenIp,
    required this.listenIpTitle,
    required this.localhostLabel,
    required this.allLanLabel,
    required this.lanIpLabel,
    required this.customIpLabel,
    required this.customIpHint,
    required this.invalidIp,
    required this.allowLan,
    required this.allowLanHint,
    required this.port,
    required this.username,
    required this.password,
    required this.noAuth,
    required this.clearAuth,
    required this.addressCard,
    required this.lanConnectHint,
    required this.copied,
  });

  final String group;
  final String enable;
  final String enableHint;
  final String listenIp;
  final String listenIpTitle;
  final String localhostLabel;
  final String allLanLabel;
  final String lanIpLabel;
  final String customIpLabel;
  final String customIpHint;
  final String invalidIp;
  final String allowLan;
  final String allowLanHint;
  final String port;
  final String username;
  final String password;
  final String noAuth;
  final String clearAuth;
  final String addressCard;
  final String lanConnectHint;
  final String copied;
}

class _CustomProxyServerSection extends HookConsumerWidget {
  const _CustomProxyServerSection({
    required this.scheme,
    required this.icon,
    required this.enabledPref,
    required this.listenPref,
    required this.allowLanPref,
    required this.portPref,
    required this.usernamePref,
    required this.passwordPref,
    required this.reservedPort,
    required this.strings,
  });

  final String scheme;
  final IconData icon;
  final StateNotifierProvider<PreferencesNotifier<bool, bool>, bool> enabledPref;
  final StateNotifierProvider<PreferencesNotifier<String, String>, String> listenPref;
  final StateNotifierProvider<PreferencesNotifier<bool, bool>, bool> allowLanPref;
  final StateNotifierProvider<PreferencesNotifier<int, int>, int> portPref;
  final StateNotifierProvider<PreferencesNotifier<String, String>, String> usernamePref;
  final StateNotifierProvider<PreferencesNotifier<String, String>, String> passwordPref;
  final int reservedPort;
  final _ProxyServerStrings strings;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = ref.watch(translationsProvider).requireValue;
    final theme = Theme.of(context);

    final enabled = ref.watch(enabledPref);
    final listenIp = ref.watch(listenPref);
    final allowLan = ref.watch(allowLanPref);
    final port = ref.watch(portPref);
    final username = ref.watch(usernamePref);
    final password = ref.watch(passwordPref);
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
    final proxyUri = '$scheme://$userInfo$connectHost:$port';

    bool validatePort(String input) {
      if (!isPort(input)) return false;
      final parsed = int.tryParse(input);
      return parsed != null && parsed != mixedPort && parsed != lanPort && parsed != reservedPort;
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
                setState(() => errorText = strings.invalidIp);
                return;
              }
              Navigator.of(dialogContext).pop(raw);
            }

            return AlertDialog(
              title: Text(strings.listenIpTitle),
              content: SizedBox(
                width: 400,
                child: SingleChildScrollView(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      _IpChoiceTile(
                        ip: '127.0.0.1',
                        subtitle: strings.localhostLabel,
                        selected: listenIp == '127.0.0.1' && !allowLan,
                        icon: Icons.computer_rounded,
                        onTap: () => Navigator.of(dialogContext).pop('127.0.0.1'),
                      ),
                      _IpChoiceTile(
                        ip: '0.0.0.0',
                        subtitle: strings.allLanLabel,
                        selected: effectiveBindIp == '0.0.0.0',
                        icon: Icons.lan_rounded,
                        onTap: () => Navigator.of(dialogContext).pop('0.0.0.0'),
                      ),
                      for (final item in freshLanIps)
                        _IpChoiceTile(
                          ip: item.ip,
                          subtitle: '${strings.lanIpLabel} (${item.label})',
                          selected: listenIp == item.ip,
                          icon: Icons.wifi_rounded,
                          onTap: () => Navigator.of(dialogContext).pop(item.ip),
                        ),
                      const Divider(height: 20),
                      TextField(
                        controller: customController,
                        textDirection: TextDirection.ltr,
                        autocorrect: false,
                        enableSuggestions: false,
                        decoration: InputDecoration(
                          labelText: strings.customIpLabel,
                          hintText: strings.customIpHint,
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
      await ref.read(listenPref.notifier).update(selected);
      if (selected == '127.0.0.1' || selected == '::1') {
        await ref.read(allowLanPref.notifier).update(false);
      } else {
        await ref.read(allowLanPref.notifier).update(true);
      }
    }

    Future<String?> showCredentialDialog({
      required String title,
      required String initialValue,
      bool allowGenerate = false,
      bool mono = false,
    }) async {
      final controller = TextEditingController(text: initialValue);
      final result = await showDialog<String>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          title: Text(title),
          content: SizedBox(
            width: 360,
            child: TextField(
              controller: controller,
              autofocus: true,
              textDirection: TextDirection.ltr,
              autocorrect: false,
              enableSuggestions: false,
              style: mono ? ProxySecretText.styleOf(theme.textTheme.bodyLarge) : null,
              decoration: InputDecoration(
                hintText: strings.noAuth,
                border: const OutlineInputBorder(),
              ),
              onSubmitted: (_) => Navigator.of(dialogContext).pop(controller.text.trim()),
            ),
          ),
          actions: [
            if (allowGenerate)
              TextButton(
                onPressed: () => Navigator.of(dialogContext).pop(generateProxySecret()),
                child: Text(t.pages.settings.inbound.generateSecret),
              ),
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(''),
              child: Text(t.common.reset),
            ),
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: Text(MaterialLocalizations.of(dialogContext).cancelButtonLabel),
            ),
            FilledButton(
              onPressed: () => Navigator.of(dialogContext).pop(controller.text.trim()),
              child: Text(MaterialLocalizations.of(dialogContext).saveButtonLabel),
            ),
          ],
        ),
      );
      controller.dispose();
      return result;
    }

    Future<void> editUsername() async {
      final next = await showCredentialDialog(
        title: strings.username,
        initialValue: username,
      );
      if (next == null || next == username) return;
      await ref.read(usernamePref.notifier).update(next);
    }

    Future<void> editPassword() async {
      final next = await showCredentialDialog(
        title: strings.password,
        initialValue: password,
        allowGenerate: true,
        mono: true,
      );
      if (next == null || next == password) return;
      await ref.read(passwordPref.notifier).update(next);
    }

    Future<void> toggleAllowLan(bool value) async {
      await ref.read(allowLanPref.notifier).update(value);
      if (value && (listenIp.isEmpty || listenIp == '127.0.0.1' || listenIp == '::1')) {
        await ref.read(listenPref.notifier).update('0.0.0.0');
      } else if (!value && listenIp == '0.0.0.0') {
        await ref.read(listenPref.notifier).update('127.0.0.1');
      }
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsetsDirectional.fromSTEB(16, 20, 16, 4),
          child: Text(
            strings.group,
            style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
          ),
        ),
        SwitchListTile.adaptive(
          title: Text(strings.enable),
          subtitle: Text(strings.enableHint),
          secondary: Icon(icon),
          value: enabled,
          onChanged: ref.read(enabledPref.notifier).update,
        ),
        if (enabled) ...[
          ListTile(
            leading: const Icon(Icons.settings_ethernet_rounded),
            title: Text(strings.listenIp),
            subtitle: Text(
              effectiveBindIp == '0.0.0.0'
                  ? '0.0.0.0 · ${strings.allLanLabel}${primaryLanIp != null ? ' ($primaryLanIp)' : ''}'
                  : effectiveBindIp == '127.0.0.1'
                  ? '127.0.0.1 · ${strings.localhostLabel}'
                  : effectiveBindIp,
            ),
            trailing: const Icon(Icons.edit_outlined),
            onTap: pickListenIp,
          ),
          SwitchListTile.adaptive(
            title: Text(strings.allowLan),
            subtitle: Text(
              primaryLanIp != null ? '${strings.allowLanHint} ($primaryLanIp:$port)' : strings.allowLanHint,
            ),
            secondary: const Icon(Icons.devices_rounded),
            value: allowLan || (effectiveBindIp != '127.0.0.1' && effectiveBindIp != '::1'),
            onChanged: toggleAllowLan,
          ),
          ValuePreferenceWidget(
            value: port,
            preferences: ref.watch(portPref.notifier),
            title: strings.port,
            icon: Icons.numbers_rounded,
            inputToValue: int.tryParse,
            digitsOnly: true,
            validateInput: validatePort,
          ),
          ListTile(
            leading: const Icon(Icons.person_outline_rounded),
            title: Text(strings.username),
            subtitle: Text(username.isEmpty ? strings.noAuth : username),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (username.isNotEmpty)
                  IconButton(
                    icon: const Icon(Icons.clear_rounded, size: 18),
                    tooltip: strings.clearAuth,
                    onPressed: () => ref.read(usernamePref.notifier).update(''),
                  ),
                const Icon(Icons.edit_outlined),
              ],
            ),
            onTap: editUsername,
          ),
          ListTile(
            leading: Icon(password.isEmpty ? Icons.lock_open_rounded : Icons.key_rounded),
            title: Text(strings.password),
            subtitle: password.isEmpty
                ? Text(strings.noAuth)
                : passwordRevealed.value
                ? ProxySecretText(password, style: theme.textTheme.bodyMedium)
                : const Text('••••••••'),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (password.isNotEmpty) ...[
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
                    tooltip: strings.clearAuth,
                    onPressed: () => ref.read(passwordPref.notifier).update(''),
                  ),
                ],
                const Icon(Icons.edit_outlined),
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
                            strings.addressCard,
                            style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
                          ),
                        ),
                        TextButton.icon(
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: proxyUri));
                            ref.read(inAppNotificationControllerProvider).showSuccessToast(strings.copied);
                          },
                          icon: const Icon(Icons.copy_rounded, size: 16),
                          label: Text(strings.copied == 'Скопировано' ? 'Копировать' : 'Copy'),
                        ),
                      ],
                    ),
                    const Gap(4),
                    SelectableText(
                      proxyUri,
                      textDirection: TextDirection.ltr,
                      style: theme.textTheme.bodyMedium?.copyWith(fontFamily: 'monospace'),
                    ),
                    if (effectiveBindIp == '0.0.0.0' && primaryLanIp != null) ...[
                      const Gap(4),
                      Text(
                        '${strings.lanConnectHint}: $primaryLanIp:$port',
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
