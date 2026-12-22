import 'package:hiddify/core/localization/translations.dart';
import 'package:hiddify/core/router/dialog/dialog_notifier.dart';
import 'package:hiddify/core/utils/proxy_secret.dart';
import 'package:hiddify/features/settings/data/config_option_repository.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';

/// Edits the custom username of the local/LAN proxy (empty defaults to "hiddify" when a password is set).
Future<void> editProxyUsername(WidgetRef ref) async {
  final text = ref.read(translationsProvider).requireValue.pages.settings.inbound;
  final dialogs = ref.read(dialogNotifierProvider.notifier);
  final current = ref.read(ConfigOptions.lanSharingUsername);
  final typed = await dialogs.showSettingInput<String>(
    title: text.proxyUsername,
    initialValue: current,
    mapTo: (value) => value.trim(),
    validator: (_) => true,
    onReset: () => ref.read(ConfigOptions.lanSharingUsername.notifier).update(''),
  );
  if (typed == null || typed == current) return;
  await ref.read(ConfigOptions.lanSharingUsername.notifier).update(typed);
}

/// Edits the password of the local/LAN proxy: typed, generated, or removed (empty = no password).
Future<void> editProxySecret(WidgetRef ref) async {
  final text = ref.read(translationsProvider).requireValue.pages.settings.inbound;
  final dialogs = ref.read(dialogNotifierProvider.notifier);
  final secret = ref.read(ConfigOptions.lanSharingPassword);
  var generate = false;
  final typed = await dialogs.showSettingInput<String>(
    title: text.proxySecret,
    initialValue: secret,
    mapTo: (value) => value.trim(),
    // empty removes it; any custom length allowed
    validator: (_) => true,
    optionalAction: (text.generateSecret, () => generate = true),
    onReset: () => ref.read(ConfigOptions.lanSharingPassword.notifier).update(''),
  );
  final input = generate ? generateProxySecret() : typed;
  if (input == null || input == secret) return;
  // no secret: any app or device that reaches the port may use it
  if (input.isEmpty && !await dialogs.showConfirmation(title: text.removeSecret, message: text.removeSecretMsg)) {
    return;
  }
  await ref.read(ConfigOptions.lanSharingPassword.notifier).update(input);
}
